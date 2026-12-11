"""Entries that only the native protocol can make: a repeated field, values that are not text, several lines."""
import socket
import struct
import sys

part = sys.argv[1]


def field(key, value):
    if isinstance(value, str):
        value = value.encode()
    if b"\n" in value or not value.isascii():
        return key.encode() + b"\n" + struct.pack("<Q", len(value)) + value + b"\n"
    return key.encode() + b"=" + value + b"\n"


def send(message, priority="6", **more):
    entry = field("MESSAGE", message) + field("SYSLOG_IDENTIFIER", "native")
    if priority:
        entry += field("PRIORITY", priority)
    for key, values in more.items():
        for value in values:
            entry += field(key, value)
    sock.send(entry)


sock = socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM)
sock.connect("/run/systemd/journal/socket")
send(f"{part}: a field that is twice in the entry", COLOUR=["red", "green"])
send(f"{part}: a value that is not text", priority="4", BYTES=[bytes([0, 1, 2, 254, 255])])
send(f"{part}: first line\nsecond line", priority="5")
send(f"{part}: \x1b[31mred on a terminal\x1b[0m")
send(f"{part}: " + "long text " * 500)
send(f"{part}: an entry without a priority", priority=None)
