#!/bin/bash

# Golden-file test for the log pipeline: the collector reads a fixed input.log
# and a fixed journal, zeroes timestamps (see config.yaml), and writes OTLP JSON
# via the file exporter. Records are canonicalized with jq (batching-independent)
# and diffed against data/expected.jsonl.
#
# Then the collector is started a second time: the journald receiver that keeps
# its cursor must deliver nothing twice.
#
# Usage: IMG=<collector image> ./run.sh [--record]
#   --record  re-record data/expected.jsonl instead of comparing

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

if ! command -v jq &> /dev/null; then
    echo "This script requires 'jq'. Please install and try again."
    exit 1
fi
if [ -z "${IMG:-}" ]; then
    echo "IMG must be set to the collector image under test"
    exit 1
fi

RECORD=false
[ "${1:-}" = "--record" ] && RECORD=true

MY_UID="$(id -u)"
MY_GID="$(id -g)"
export MY_UID MY_GID

cleanup() {
    status=$?
    if [ "$status" -ne 0 ]; then
        docker compose logs collector 2>/dev/null | tail -40 || true
    fi
    docker compose down -v >/dev/null 2>&1 || true
    rm -rf data/journal data/storage
    rm -f data/expected-second-start.jsonl
    exit "$status"
}
trap cleanup EXIT

rm -f data/output.json
# a run that was killed leaves its cursor behind
rm -rf data/storage

# The journal for the journald receiver is the test journal of the journalctl in the image
mkdir -p data/journal data/storage
for packed in ../../journalctl/testdata/journal/*.gz; do
    gunzip -c "$packed" > "data/journal/$(basename "${packed%.gz}")"
done

count_records() {
    # jq may emit a count and still exit non-zero on a partially-written
    # trailing line; take the last complete value and force it numeric
    local n
    n="$(jq -s '[.[].resourceLogs[].scopeLogs[].logRecords[]] | length' data/output.json 2>/dev/null | tail -n1 || true)"
    [[ "$n" =~ ^[0-9]+$ ]] || n=0
    echo "$n"
}

# wait_for_records <expected file>
wait_for_records() {
    local expected count=0
    expected="$(wc -l < "$1" | tr -d ' ')"
    echo "Waiting for $expected log records ..."
    for _ in $(seq 1 30); do
        count="$(count_records)"
        [ "$count" -ge "$expected" ] && return
        sleep 2
    done
    echo "Timed out: got $count/$expected log records"
    exit 1
}

# Canonical form: one sorted-key JSON log record per line, independent of batching.
# The journald receiver makes its body from a map, so the order of the fields changes from run to run.
# The order of the lines must not depend on the locale of the system that runs the test.
canonical_records() {
    jq -cS '.resourceLogs[].scopeLogs[].logRecords[] | (.body.kvlistValue.values | arrays) |= sort_by(.key)' \
        data/output.json | LC_ALL=C sort
}

# compare_with <expected file>
compare_with() {
    canonical_records > data/actual.jsonl
    if ! diff -u "$1" data/actual.jsonl; then
        echo
        echo "Golden test FAILED: emitted log records differ from $1"
        echo "If the change is intentional, refresh with: make golden-record"
        exit 1
    fi
    rm -f data/actual.jsonl
}

# The receiver logs what journalctl writes to its standard error, and that journalctl ended.
# This is how it shows that the receiver passes an argument which the journalctl of the image does not know.
no_journald_errors() {
    local logs
    logs="$(docker compose logs --no-log-prefix collector 2>&1)"
    # a line of another level shows that the search below can find a line at all
    if ! grep -q $'\tinfo\t' <<< "$logs"; then
        echo "Golden test FAILED: the log of the collector has no line with a level"
        exit 1
    fi
    if grep -E $'\t(error|warn)\t.*journal' <<< "$logs"; then
        echo
        echo "Golden test FAILED: the journald receiver logged an error"
        exit 1
    fi
}

docker compose up -d

if [ "$RECORD" = "true" ]; then
    # nothing says how many records the inputs give: take what has come by now
    sleep 20
    canonical_records > data/actual.jsonl
    mv data/actual.jsonl data/expected.jsonl
    echo "Recorded $(wc -l < data/expected.jsonl | tr -d ' ') records to data/expected.jsonl"
    exit 0
fi

wait_for_records data/expected.jsonl
compare_with data/expected.jsonl
no_journald_errors

# At the second start every receiver reads its input again, except the one that has its cursor
jq -c 'select(any(.attributes[]?; .key == "receiver" and .value.stringValue == "stored") | not)' \
    data/expected.jsonl > data/expected-second-start.jsonl
docker compose stop collector
rm -f data/output.json
docker compose start collector

wait_for_records data/expected-second-start.jsonl
# what the receiver with the cursor delivers twice would come in this time
sleep 5
compare_with data/expected-second-start.jsonl
no_journald_errors

echo "Golden test passed"
