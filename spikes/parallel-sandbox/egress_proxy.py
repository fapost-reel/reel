#!/usr/bin/env python3
"""A CONNECT proxy that lets one node reach only the listed hosts, on port 443.

Seatbelt can restrict the network to a local port but not to a host name, so the host list lives here.
The proxy runs outside the sandbox, one per node, and its log is evidence the node cannot write.
"""

import argparse
import select
import socket
import threading

IDLE_SECONDS = 300
HEADER_LIMIT = 16384


def dial(host, port):
    return socket.create_connection((host, port), 20)


def listen():
    server = socket.socket()
    server.bind(("127.0.0.1", 0))
    server.listen(64)
    return server


def pump(a, b):
    while True:
        ready, _, _ = select.select([a, b], [], [], IDLE_SECONDS)
        if not ready:
            return
        for source in ready:
            data = source.recv(65536)
            if not data:
                return
            (b if source is a else a).sendall(data)


def handle(client, allowed, record, connect):
    with client:
        try:
            head = b""
            while b"\r\n\r\n" not in head:
                data = client.recv(4096)
                if not data or len(head) > HEADER_LIMIT:
                    return
                head += data
            method, target, _ = head.split(b"\r\n")[0].decode("ascii").split(" ", 2)
            host, _, port = target.rpartition(":")
            # Exact names only: a suffix match would let a lookalike domain through.
            listed = method == "CONNECT" and port == "443" and host in allowed
            record(("allow " if listed else "deny ") + method + " " + target)
            if not listed:
                client.sendall(b"HTTP/1.1 403 Forbidden\r\n\r\n")
                return
            with connect(host, 443) as upstream:
                client.sendall(b"HTTP/1.1 200 Connection established\r\n\r\n")
                pump(client, upstream)
        except (OSError, ValueError) as error:
            record("error " + type(error).__name__)


def serve(server, allowed, log_path, connect=dial):
    lock = threading.Lock()

    def record(line):
        with lock, open(log_path, "a", encoding="utf-8") as log:
            log.write(line + "\n")

    while True:
        try:
            client, _ = server.accept()
        except OSError:
            return
        threading.Thread(target=handle, args=(client, allowed, record, connect), daemon=True).start()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--log", required=True)
    parser.add_argument("--allow", action="append", default=[], help="a host name; repeat for more")
    arguments = parser.parse_args()
    server = listen()
    print(server.getsockname()[1], flush=True)
    serve(server, set(arguments.allow), arguments.log)


if __name__ == "__main__":
    main()
