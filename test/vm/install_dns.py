#!/usr/bin/env python3
"""Test-only DNS server for the install phase on dermaga-vm (M12 spike 3, owner answer 2026-12-13).

The installer checks the panel domain's DNS before it changes anything (INST-13), so the test
resolver must exist before the installer runs, when Podman (and so dermaga-test-dns from
setup_pebble.sh) is not installed yet. This answers A queries for the given names over UDP and
nothing else; AAAA gets an empty answer, other names NXDOMAIN. Run it as the cloud user, stop it
before `setup_pebble.sh up`, which takes the same port.

  python3 install_dns.py [--listen 127.0.0.1:8053] NAME=IPV4 [NAME=IPV4 ...]
  python3 install_dns.py --self-test
"""
import argparse
import ipaddress
import socket
import struct
import sys


def parse_question(msg):
    """Returns (id, flags, qname, qtype, end of question) of a DNS query."""
    qid, flags, qd = struct.unpack("!HHH", msg[:6])
    if qd != 1:
        raise ValueError("one question expected")
    i, labels = 12, []
    while msg[i]:
        n = msg[i]
        labels.append(msg[i + 1 : i + 1 + n].decode("ascii").lower())
        i += 1 + n
    qtype, _qclass = struct.unpack("!HH", msg[i + 1 : i + 5])
    return qid, flags, ".".join(labels), qtype, i + 5


def answer(msg, records):
    qid, flags, name, qtype, end = parse_question(msg)
    rd = flags & 0x0100
    question = msg[12:end]
    if name not in records:
        return struct.pack("!HHHHHH", qid, 0x8183 | rd, 1, 0, 0, 0) + question  # NXDOMAIN
    rrs = b""
    if qtype == 1:  # A
        rrs = b"\xc0\x0c" + struct.pack("!HHIH", 1, 1, 30, 4) + ipaddress.IPv4Address(records[name]).packed
    return struct.pack("!HHHHHH", qid, 0x8180 | rd, 1, 1 if rrs else 0, 0, 0) + question + rrs


def query(name, qtype=1, qid=0x1234):
    q = b"".join(bytes([len(p)]) + p.encode() for p in name.split(".")) + b"\x00"
    return struct.pack("!HHHHHH", qid, 0x0100, 1, 0, 0, 0) + q + struct.pack("!HH", qtype, 1)


def self_test():
    rec = {"panel.dermaga.test": "192.168.122.217"}
    a = answer(query("Panel.Dermaga.Test"), rec)
    assert a[:2] == b"\x12\x34" and struct.unpack("!H", a[6:8])[0] == 1, a
    assert a[-4:] == bytes([192, 168, 122, 217]), a
    aaaa = answer(query("panel.dermaga.test", 28), rec)
    assert struct.unpack("!H", aaaa[6:8])[0] == 0 and aaaa[3] & 0x0F == 0, aaaa
    nx = answer(query("other.dermaga.test"), rec)
    assert nx[3] & 0x0F == 3, nx
    print("self-test ok")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--listen", default="127.0.0.1:8053")
    ap.add_argument("--self-test", action="store_true")
    ap.add_argument("records", nargs="*")
    a = ap.parse_args()
    if a.self_test:
        return self_test()
    records = {}
    for r in a.records:
        name, ip = r.split("=", 1)
        records[name.lower().rstrip(".")] = str(ipaddress.IPv4Address(ip))
    host, port = a.listen.rsplit(":", 1)
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind((host, int(port)))
    print(f"answering {records} on {a.listen}", flush=True)
    while True:
        msg, peer = s.recvfrom(512)
        try:
            s.sendto(answer(msg, records), peer)
        except (ValueError, IndexError, struct.error) as e:
            print(f"ignored a query from {peer}: {e}", file=sys.stderr, flush=True)


if __name__ == "__main__":
    main()
