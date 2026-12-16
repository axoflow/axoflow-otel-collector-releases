# journalctl

The [journald receiver](https://github.com/open-telemetry/opentelemetry-collector-contrib/tree/main/receiver/journaldreceiver)
runs a program named `journalctl` and reads its JSON output. The container image is built from
scratch, so it has no systemd and no `journalctl`.

This program takes its place. It is `/usr/bin/journalctl` in the image. It reads the journal
files itself and prints what `journalctl --output=json` prints.

## Use

Mount the journal of the host into the container, read-only, and point the receiver at it:

```yaml
extensions:
  file_storage:
    directory: /var/lib/otelcol

receivers:
  journald:
    directory: /var/log/journal
    storage: file_storage
```

With a storage extension the receiver keeps the cursor of the last entry, and continues after
it when the collector starts again.

The container has to be allowed to read the journal files:

- they belong to the group `systemd-journal` of the host, so run the container with that
  group id as a supplementary group, or as root;
- on a host with SELinux the container needs a type that may read log files, for example
  `container_logreader_t`. That type may read a journal on disk, under `/var/log/journal`,
  but not one that journald keeps in memory, under `/run/log/journal`.

If the program cannot read the journal, it says so on its standard error, and the receiver
logs that as an error. It leaves out a file that needs a feature of the journal format which
it does not know, as a newer systemd may write, and names the file there. A directory or a
file that it may not read it tries again once a minute, not at every look: each try can be a
denial in the audit log of the host.

## Settings of the receiver

| Setting | |
|---|---|
| `directory` | Yes. Without it the program reads `/var/log/journal` and `/run/log/journal`. |
| `start_at` | Yes. |
| `units`, `identifiers`, `priority` | Yes, with the rules of journalctl. A pattern of unit names is refused. |
| `all` | Yes. As with journalctl, a field of 4096 bytes or more is `null` without it. |
| `merge` | Yes. The program reads the journal of every machine in the directory with or without it. |
| `files`, `namespace`, `grep`, `dmesg`, `matches` | No. The program ends with an error, which the receiver logs. |

## Differences from journalctl

- Without a directory it reads the journal of every machine under `/var/log/journal` and
  `/run/log/journal`, not only the journal of this machine.
- An entry has no `__MONOTONIC_TIMESTAMP`, and its `__CURSOR` is shorter. A cursor that the
  real journalctl made works too.
- Entries of two journals that do not share their sequence numbers come in the order of their
  time. journalctl orders them by boot.
- After a cursor it also prints an entry of the same journal with a sequence number that is not
  higher but a later time: after a power cut journald gives out again the numbers of the entries
  that did not reach the disk. journalctl leaves such an entry out. If the entry of the cursor got
  its time from a clock that was behind, as on a machine without a clock chip before its time is
  synced, older entries with a later time come again.
- After a cursor that it cannot read it starts at the end of the journal. journalctl fails.

## Tests

`go test ./...` in this directory. The test journal in `testdata` was written by the real
journald and by systemd-journal-remote, and the expected output is what the real journalctl
printed from it. `testdata/make-fixture.sh` makes both.

With `LIVE_JOURNAL` set to a copy of the journal of a system, one more test compares the
program with the `journalctl` of that system. CI runs it on the journal of its runner: a
journal as a whole system writes it, and the systemd of the runner's image. A systemd that is
newer than that one is not covered by any test.

The test of the image in `tests/golden` runs the journald receiver on the same journal with
each setting that the table above has a Yes for, so it shows when a new version of the
receiver calls `journalctl` in a way that this program does not know.
