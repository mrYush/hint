"""Offline controls using the actual Hint binary and a loopback-only fake provider."""
import argparse
import concurrent.futures
import contextlib
import http.client
import http.server
import json
import os
from pathlib import Path
import selectors
import subprocess
import tempfile
import threading
import time

from forwarding import Exchange

FIRST = b'data: {"choices":[{"index":0,"delta":{"role":"assistant","content":"OFFLINE_COMPLETE"}}]}\n\n'
STOP = b'data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}\n\n'
USAGE = b'data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":3,"total_tokens":15}}\n\n'
DONE = b'data: [DONE]\n\n'


@contextlib.contextmanager
def start_relay(binary):
    with subprocess.Popen([binary, "-port", "0"], stdin=subprocess.PIPE, stdout=subprocess.PIPE) as relay:
        try:
            version, address = relay.stdout.readline().decode().split()
            assert version == "stream-v1" and address.startswith("127.0.0.1:")
            yield relay, address
        finally:
            relay.terminate()


@contextlib.contextmanager
def provider(serve):
    class Handler(http.server.BaseHTTPRequestHandler):
        def do_POST(self):
            self.rfile.read(int(self.headers["Content-Length"]))
            assert self.headers["Authorization"] == "Bearer fixture-only"
            serve(self)

        def log_message(self, *args):
            pass

    with http.server.ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server:
        thread = threading.Thread(target=server.serve_forever)
        thread.start()
        try:
            yield server.server_address
        finally:
            server.shutdown()
            thread.join()


def headers(handler, status=200):
    handler.send_response(status)
    handler.send_header("Content-Type", "text/event-stream")
    handler.send_header("Set-Cookie", "fixture-only")
    handler.send_header("Retry-After", "1")
    handler.end_headers()


def control(args, mode):
    requests = []

    def serve(handler):
        requests.append(time.monotonic())
        if mode == "late":
            time.sleep(70)
            return
        headers(handler)
        handler.wfile.write(FIRST)
        for _ in range(14 if mode != "quick" else 1):
            time.sleep(5 if mode != "quick" else 0.1)
            handler.wfile.write(b": alive\n\n")
        handler.wfile.write(STOP + USAGE + DONE)

    trace = {"mode": mode}
    receipts = []
    with tempfile.TemporaryDirectory() as home, start_relay(args.relay) as (relay, address), provider(serve) as upstream:
        env = dict(HOME=home, PATH=os.defpath, HINT_API_URL="http://" + address + "/v1",
                   HINT_API_KEY="trial-local", HINT_MODEL="fixture")
        config = Path(home, ".config/hint/config.yaml")
        config.parent.mkdir(parents=True)
        config.write_text("default_provider: fixture\nproviders:\n  - name: fixture\n    kind: openai\n")
        start = time.monotonic()
        with subprocess.Popen([args.hint, "--output", "json", "-p", "Reply OFFLINE_COMPLETE"],
                              env=env, cwd=home, stdout=subprocess.PIPE, stderr=subprocess.PIPE) as client:
            try:
                with selectors.DefaultSelector() as selector:
                    selector.register(relay.stdout, selectors.EVENT_READ)
                    assert selector.select(10), "Hint sent no request"
                request = relay.stdout.readline()
                assert json.loads(request)["stream"]
                conn = http.client.HTTPConnection(*upstream, timeout=95)
                if mode == "buffered":
                    conn.request("POST", "/", request, {"Authorization": "Bearer fixture-only"})
                    with conn.getresponse() as response:
                        trace["headers_ms"] = round((time.monotonic()-start)*1000)
                        first = response.read1()
                        trace["first_byte_ms"] = round((time.monotonic()-start)*1000)
                        raw = first + response.read()
                        assert USAGE in raw
                        receipts.append(15)
                    conn.close()
                    exchange = Exchange(relay, start + 100)
                    exchange.send("headers", status=200, headers={"Content-Type": "text/event-stream"})
                    exchange.chunk(raw)
                    exchange.send("end")
                    assert relay.stdout.readline() == b'"cancel"\n'
                    assert json.loads(relay.stdout.readline()) == {}
                    trace["downstream_first_byte_ms"] = None
                else:
                    try:
                        Exchange(relay, start + 100).forward(conn, "/", request, "fixture-only", trace, receipts.append)
                    except ConnectionAbortedError:
                        assert mode == "late"
                # Stop retries after measuring the first actual timeout.
                if mode in ("buffered", "late"):
                    relay.terminate()
                out, err = client.communicate(timeout=28)
            finally:
                if client.poll() is None:
                    client.kill()
        trace.update(seconds=round(time.monotonic()-start, 2), exit=client.returncode,
                     upstream_requests=len(requests), receipts=len(receipts))
        assert len(requests) == 1
        print(json.dumps(trace), flush=True)
        if mode in ("late", "buffered"):
            assert client.returncode != 0 and trace["seconds"] >= 59, (out, err)
        else:
            assert trace["downstream_first_byte_ms"] < 5000
            assert client.returncode == 0 and b"OFFLINE_COMPLETE" in out and len(receipts) == 1, (out, err)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("hint", type=Path)
    parser.add_argument("relay", type=Path)
    parser.add_argument("--full", action="store_true")
    args = parser.parse_args()
    args.hint = args.hint.resolve()
    with concurrent.futures.ThreadPoolExecutor() as pool:
        list(pool.map(lambda mode: control(args, mode), ["slow", "late", "buffered"] if args.full else ["quick"]))
