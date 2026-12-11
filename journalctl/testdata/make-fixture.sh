#!/bin/bash
# Makes testdata/journal and testdata/golden. Run it as root on a machine with systemd 254 or newer and
# systemd-journal-remote, with gen-native.py beside it. The result is in /tmp/fixture-out.
#
# journal/ holds two journals in one directory:
#   - one that the real journald wrote, into a journal namespace of its own: services of root and of a
#     user (so a system and a user file that share their sequence numbers), entries of the native
#     protocol, and one rotation in the middle;
#   - remote.journal, written by systemd-journal-remote: it has sequence numbers of its own, and fields
#     that only the journal sets (_PID, _UID) with chosen values.
# golden/ holds what journalctl prints from that directory.
# It needs podman for the last part, a file of an older systemd.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
ns=fixture
dir=/var/log/journal/$(cat /etc/machine-id).$ns
out=/tmp/fixture-out

stop() { systemctl stop systemd-journald@$ns.service systemd-journald@$ns.socket systemd-journald-varlink@$ns.socket 2>/dev/null || true; }
run() { systemd-run --quiet --wait --collect -p LogNamespace=$ns "$@"; sleep 2; }
part() {
  run --unit=fixture-a.service sh -c "echo '$1: service a works'; echo '<3>$1: service a has an error'; echo '<7>$1: service a debug'"
  run --unit=fixture-b.service sh -c "echo '$1: service b works'; echo '<4>$1: service b warns'"
  run --unit=fixture-user.service -p User=1000 sh -c "echo '$1: the service of a user works'; echo '<3>$1: the service of a user has an error'"
  run --unit=fixture-native.service python3 -I "$here/gen-native.py" "$1"
  run --unit=fixture-native-user.service -p User=1000 python3 -I "$here/gen-native.py" "$1 user"
}

# The entries of remote.journal, in the journal export format.
n=0
remote() {
  n=$((n + 1))
  printf '%s\n' "__REALTIME_TIMESTAMP=$(($(date +%s%6N) + n))" "__MONOTONIC_TIMESTAMP=$((1000 + n))" \
    "_BOOT_ID=00000000000000000000000000000001" "_HOSTNAME=remote" "$@" ""
}
remote_entries() {
  remote _PID=1 _UID=0 UNIT=fixture-a.service SYSLOG_IDENTIFIER=systemd PRIORITY=6 "MESSAGE=Started fixture-a.service."
  remote _PID=4242 _UID=1000 UNIT=fixture-a.service SYSLOG_IDENTIFIER=forger PRIORITY=6 "MESSAGE=a process of a user that names the unit"
  remote _PID=77 _UID=0 OBJECT_SYSTEMD_UNIT=fixture-a.service SYSLOG_IDENTIFIER=daemon PRIORITY=5 "MESSAGE=a daemon of root about the unit"
  remote _PID=4243 _UID=1000 OBJECT_SYSTEMD_UNIT=fixture-a.service SYSLOG_IDENTIFIER=forger PRIORITY=5 "MESSAGE=a process of a user about the unit"
  remote _PID=78 _UID=991 MESSAGE_ID=fc2e22bc6ee647b6b90729ab34a250b1 COREDUMP_UNIT=fixture-a.service SYSLOG_IDENTIFIER=systemd-coredump PRIORITY=2 "MESSAGE=Process 4244 (sh) of user 0 dumped core."
  remote _PID=79 _UID=0 _SYSTEMD_UNIT=fixture-c.service _SYSTEMD_SLICE=fixture.slice SYSLOG_IDENTIFIER=sh PRIORITY=6 "MESSAGE=a service in a slice"
}

stop
rm -rf "$dir" "$out"
mkdir -p "$out/journal" "$out/golden" "$out/dir"

part "before the rotation"
journalctl --namespace=$ns --sync
journalctl --namespace=$ns --rotate
sleep 1
remote_entries | /usr/lib/systemd/systemd-journal-remote --output="$out/dir/remote.journal" --split-mode=none --compress=yes -
sleep 1
part "after the rotation"
journalctl --namespace=$ns --sync
sleep 1
stop
sleep 1

cp "$dir"/* "$out/dir/"
for file in "$out"/dir/*; do gzip -9 -c "$file" > "$out/journal/$(basename "$file").gz"; done

golden() {
  name=$1
  shift
  journalctl --directory="$out/dir" --output=json --no-pager "$@" > "$out/golden/$name.jsonl"
  echo "golden $name: $(wc -l < "$out/golden/$name.jsonl") entries"
}
golden everything
golden whole-values --all
golden priority-err --priority err
golden unit-a --unit fixture-a.service
golden two-units --unit fixture-a.service --unit fixture-user.service
golden identifier-native --identifier native
golden unit-and-priority --unit fixture-b.service --priority warning
golden slice --unit fixture.slice

journalctl --directory="$out/dir" --header | grep -E "^File path|^State|Head sequential|Tail sequential|Entry objects"

# journal-systemd-252/ holds a file in the format of systemd before 254, whose header is shorter. The
# systemd-journal-remote of AlmaLinux 9 writes it.
old=$out/journal-systemd-252
mkdir -p "$old"
for n in 1 2 3 4 5; do
  printf '%s\n' "__REALTIME_TIMESTAMP=$((1700000000000000 + n))" "__MONOTONIC_TIMESTAMP=$((1000 + n))" \
    "_BOOT_ID=00000000000000000000000000000002" "_HOSTNAME=old" "MESSAGE=entry $n of an older systemd" "PRIORITY=6" "SYSLOG_IDENTIFIER=old" ""
done > "$old/entries.export"
podman run --rm -v "$old:/out:Z" docker.io/library/almalinux:9 sh -c \
  'dnf install -y -q systemd-journal-remote && /usr/lib/systemd/systemd-journal-remote --output=/out/remote.journal --split-mode=none - < /out/entries.export'
journalctl --file="$old/remote.journal" --output=json --no-pager > "$out/golden/systemd-252.jsonl"
gzip -9 "$old/remote.journal"
rm "$old/entries.export"

tar -C "$out" -czf /tmp/fixture-out.tgz journal journal-systemd-252 golden
