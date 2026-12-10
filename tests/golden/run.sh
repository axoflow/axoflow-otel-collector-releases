#!/bin/bash

# Golden-file test for the log pipeline: the collector reads a fixed input.log
# and a fixed journal, zeroes timestamps (see config.yaml), and writes OTLP JSON
# via the file exporter. Records are canonicalized with jq (batching-independent)
# and diffed against data/expected.jsonl.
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

cleanup() {
    status=$?
    if [ "$status" -ne 0 ]; then
        docker compose logs collector 2>/dev/null | tail -40 || true
    fi
    MY_UID="$(id -u)" MY_GID="$(id -g)" docker compose down -v >/dev/null 2>&1 || true
    rm -rf data/journal
    exit "$status"
}
trap cleanup EXIT

rm -f data/output.json

# The journal for the journald receiver is the test journal of the journalctl in the image
mkdir -p data/journal
for packed in ../../journalctl/testdata/journal/*.gz; do
    gunzip -c "$packed" > "data/journal/$(basename "${packed%.gz}")"
done

MY_UID="$(id -u)" MY_GID="$(id -g)" docker compose up -d

count_records() {
    # jq may emit a count and still exit non-zero on a partially-written
    # trailing line; take the last complete value and force it numeric
    local n
    n="$(jq -s '[.[].resourceLogs[].scopeLogs[].logRecords[]] | length' data/output.json 2>/dev/null | tail -n1 || true)"
    [[ "$n" =~ ^[0-9]+$ ]] || n=0
    echo "$n"
}

if [ "$RECORD" = "true" ]; then
    # nothing says how many records the inputs give: take what has come by now
    sleep 20
else
    EXPECTED_RECORDS="$(wc -l < data/expected.jsonl | tr -d ' ')"
    echo "Waiting for $EXPECTED_RECORDS log records ..."
    for _ in $(seq 1 30); do
        count="$(count_records)"
        [ "$count" -ge "$EXPECTED_RECORDS" ] && break
        sleep 2
    done
    if [ "${count:-0}" -lt "$EXPECTED_RECORDS" ]; then
        echo "Timed out: got ${count:-0}/$EXPECTED_RECORDS log records"
        exit 1
    fi
fi

# Canonical form: one sorted-key JSON log record per line, independent of batching.
# The journald receiver makes its body from a map, so the order of the fields changes from run to run.
# The order of the lines must not depend on the locale of the system that runs the test.
jq -cS '.resourceLogs[].scopeLogs[].logRecords[] | (.body.kvlistValue.values | arrays) |= sort_by(.key)' \
    data/output.json | LC_ALL=C sort > data/actual.jsonl

if [ "$RECORD" = "true" ]; then
    mv data/actual.jsonl data/expected.jsonl
    echo "Recorded $(wc -l < data/expected.jsonl | tr -d ' ') records to data/expected.jsonl"
    exit 0
fi

if diff -u data/expected.jsonl data/actual.jsonl; then
    echo "Golden test passed"
    rm -f data/actual.jsonl
else
    echo
    echo "Golden test FAILED: emitted log records differ from data/expected.jsonl"
    echo "If the change is intentional, refresh with: make golden-record"
    exit 1
fi
