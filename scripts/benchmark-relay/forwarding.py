"""One serialized, cancellable exchange over a benchmark relay's stdio pipes."""

import base64
import contextlib
import http.client
import json
import os
import selectors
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
        self.stop_watch = threading.Event()
        self.pipe_failed = False

    def send(self, kind, **fields):
        packet = json.dumps(dict(kind=kind, **fields)).encode() + b"\n"
        # A partial frame cannot be followed by an abort or another request.
        # Fail the trial if the SSH pipe stops draining.
        fd = self.relay.stdin.fileno()
        blocking = os.get_blocking(fd)
        os.set_blocking(fd, False)
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(fd, selectors.EVENT_WRITE)
                limit = min(self.deadline, time.monotonic() + 15)
                pending = memoryview(packet)
                while pending:
                    remaining = limit - time.monotonic()
                    if remaining <= 0 or not selector.select(remaining):
                        raise TimeoutError("Relay write deadline")
                    try:
                        pending = pending[os.write(fd, pending):]
                    except BlockingIOError:
                        continue
        except OSError as exc:
            self.pipe_failed = True
            raise RuntimeError("Relay write failed") from exc
        finally:
            os.set_blocking(fd, blocking)

    def cancel(self):
        self.cancelled.set()
        if self.sock is not None:
            with contextlib.suppress(OSError):
                self.sock.shutdown(socket.SHUT_RDWR)

    def watch(self):
        # Read through the launcher's buffered reader, which may already
        # contain a cancellation immediately following the request.
        stream = self.relay.stdout
        fd = stream.fileno()
        blocking = os.get_blocking(fd)
        os.set_blocking(fd, False)
        try:
            with selectors.DefaultSelector() as selector:
                selector.register(fd, selectors.EVENT_READ)
                line = b""
                while not self.stop_watch.is_set():
                    part = stream.readline(1024)
                    if not part:
                        if selector.select(0.05) and not stream.peek(1):
                            break
                        continue
                    line += part
                    if len(line) > 1024:
                        break
                    if not line.endswith(b"\n"):
                        continue
                    if line.startswith(b"{"):
                        self.timings = json.loads(line)
                        return
                    self.cancel()
                    if line != b'"cancel"\n':
                        break
                    line = b""
        finally:
            os.set_blocking(fd, blocking)
            if self.timings is None:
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
            self.finish(terminal, watcher, trace)

    def finish(self, terminal, watcher, trace):
        try:
            if not self.pipe_failed:
                self.send(terminal)
                watcher.join(timeout=max(0, min(20, self.deadline - time.monotonic())))
        finally:
            self.stop_watch.set()
            watcher.join(timeout=0.2)
            if time.monotonic() >= self.deadline:
                trace["termination"] = "deadline"
            elif self.pipe_failed:
                trace["termination"] = "relay_write_failed"
            elif self.timings is None:
                trace["termination"] = "relay_ack_failed"
        if self.pipe_failed:
            # Preserve the write exception. The caller must discard this pipe.
            return
        if self.timings is None or watcher.is_alive():
            raise RuntimeError("Lost relay acknowledgement")
        trace["downstream_headers_ms"] = self.timings.get("headers")
        trace["downstream_first_byte_ms"] = self.timings.get("chunk")
        # A client may close at [DONE] even when the usage receipt is invalid.
        # Preserve the stream outcome only after confirming full delivery.
        delivered = (trace.get("body_complete") and trace.get("done_seen") and
                     self.timings.get("flushed_bytes") == trace.get("body_bytes"))
        if trace.get("termination") == "deadline" or (self.cancelled.is_set() and not delivered):
            if trace.get("termination") != "deadline":
                trace["termination"] = "disconnect"
            raise ConnectionAbortedError
