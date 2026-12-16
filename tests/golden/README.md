# Golden file test

End-to-end regression test for the log pipeline: the collector container reads
`data/input.log` via the filelog receiver and a journal via the journald
receiver, zeroes timestamps (transform processor, see `config.yaml`), and writes
OTLP JSON with the file exporter. `run.sh` canonicalizes the emitted log records
with `jq` (sorted keys, one record per line — independent of batching) and diffs
them against `data/expected.jsonl`.

The journal is the test journal of the image's own `journalctl`
(`journalctl/testdata/journal`), which the journald receiver runs. Without that
program in the image the receiver does not start, and the test fails.

The receiver builds the command line of `journalctl` from its settings, and the
`journalctl` of the image knows only the arguments of the settings that it
supports. So `config.yaml` has a journald receiver for each of those settings,
and the test fails if one of them logs an error: that is what the receiver does
with what `journalctl` writes to its standard error. A new version of the
receiver that calls `journalctl` in another way fails here.

`run.sh` then starts the collector a second time. Every receiver reads its
input again, except the journald receiver with a `storage`: it continues after
its cursor, so none of its records may come twice.

Upstream's `cmd/golden` utility is not used: it only implements the OTLP
metrics service, and this distribution's pipeline is logs.

## Run

```shell
make golden-test IMG=ghcr.io/axoflow/axoflow-otel-collector/axoflow-otel-collector:<version>
```

## Refresh the expected output

Only needed if the output shape of a receiver or the test journal changes
intentionally:

```shell
make golden-record IMG=ghcr.io/axoflow/axoflow-otel-collector/axoflow-otel-collector:<version>
```

Commit the updated `data/expected.jsonl` and review the diff.
