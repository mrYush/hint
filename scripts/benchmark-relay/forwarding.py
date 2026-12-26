"""One serialized, cancellable exchange over a benchmark relay's stdio pipes."""

import base64
import contextlib
import http.client
import json
import socket
import threading
import time

from stream_diag_v1 import consume, StreamFailure


class Exchange:
    """Only the controller opens the authenticated upstream connection."""

    def __init__(self, relay, deadline):
        self.relay = relay
        self.deadline = deadline
        self.cancelled = threading.Event()
        self.sock = None
        self.timings = None

    def send(self, kind, **fields):
        packet = json.dumps(dict(kind=kind, **fields)).encode() + b"\n"
        self.relay.stdin.write(packet)
        self.relay.stdin.flush()

    def cancel(self):
        self.cancelled.set()
        if self.sock is not None:
            with contextlib.suppress(OSError):
                self.sock.shutdown(socket.SHUT_RDWR)

    def watch(self):
        for line in iter(self.relay.stdout.readline, b""):
            if line.startswith(b"{"):
                self.timings = json.loads(line)
                return
            self.cancel()
            if line != b'"cancel"\n':
                return
        self.cancel()

    def chunk(self, data):
        if self.cancelled.is_set():
            raise ConnectionAbortedError
        self.send("chunk", body=base64.b64encode(data).decode())

    def forward(self, conn, path, body, key, trace, receipt):
        started = time.monotonic()
        terminal = "abort"
        watcher = threading.Thread(target=self.watch, daemon=True)
        timer = threading.Timer(max(0, self.deadline - started), self.cancel)
        watcher.start()
        timer.start()
        try:
            conn.connect()
            self.sock = conn.sock
            if self.cancelled.is_set():
                raise ConnectionAbortedError
            conn.request("POST", path, body, {
                "Authorization": "Bearer " + key, "Content-Type": "application/json",
            })
            with conn.getresponse() as response:
                trace["headers_ms"] = round(1000 * (time.monotonic() - started))
                headers = {}
                for name in ("Content-Type", "Retry-After", "Cache-Control"):
                    value = response.getheader(name)
                    if value and len(value) <= 512 and key not in value and value.isprintable():
                        headers[name] = value
                self.send("headers", status=response.status, headers=headers)
                try:
                    result = consume(response, trace, key, self.chunk, receipt)
                except StreamFailure:
                    # Preserve a complete HTTP error or missing receipt for the client.
                    if trace.get("body_complete") and not self.cancelled.is_set():
                        terminal = "end"
                    raise
                terminal = "end"
                return result
        except (OSError, http.client.HTTPException) as exc:
            trace.setdefault("termination", type(exc).__name__)
            raise
        finally:
            conn.close()
            timer.cancel()
            timer.join()
            self.send(terminal)
            watcher.join(timeout=20)
            if self.timings is None:
                raise RuntimeError("Lost relay acknowledgement")
            trace["downstream_headers_ms"] = self.timings.get("headers")
            trace["downstream_first_byte_ms"] = self.timings.get("chunk")
            if self.cancelled.is_set():
                trace["termination"] = "deadline" if time.monotonic() >= self.deadline else "disconnect"
                raise ConnectionAbortedError
