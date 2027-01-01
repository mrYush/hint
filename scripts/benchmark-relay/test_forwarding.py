"""Loopback integration tests for the Go relay and the diagnostic controller."""

import concurrent.futures
import contextlib
import http.client
import json
import os
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import threading
import time
from types import SimpleNamespace
import unittest
from unittest.mock import patch

from fixture import DONE, FIRST, STOP, USAGE, headers, provider, start_relay
from forwarding import Exchange
from hub import HubSession, outcome, summary, usage_counts


class ForwardingTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        tmp = tempfile.TemporaryDirectory()
        cls.addClassCleanup(tmp.cleanup)
        cls.binary = Path(tmp.name, "relay")
        subprocess.run(["go", "build", "-o", cls.binary, "."],
                       cwd=Path(__file__).parent, check=True)

    def setUp(self):
        stack = self.enterContext(contextlib.ExitStack())
        self.folder = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        self.pool = stack.enter_context(concurrent.futures.ThreadPoolExecutor())
        self.relay, self.address = stack.enter_context(start_relay(self.binary))
        self.db = sqlite3.connect(":memory:", check_same_thread=False)
        self.addCleanup(self.db.close)
        self.db.execute("create table usage(id integer primary key, status, tokens, detail)")
        ledger = SimpleNamespace(
            db=self.db, lock=threading.Lock(), stop=threading.Event(), CONTEXT=256000,
            R=SimpleNamespace(MODEL="fixture", now=time.time), FP="fp",
            P={"chat_template_kwargs": {}}, key_for=lambda row: "fixture-only",
            reserve=lambda trial: self.db.execute("insert into usage default values").lastrowid,
            balance=lambda: {"held": 0}, usage_total=lambda u: u["total_tokens"])
        self.session = HubSession(ledger, {"trial": "offline", "replay": True}, self.folder,
                                  lambda host, timeout: http.client.HTTPConnection(*self.upstream, timeout=4))

    def begin(self, serve, messages=None):
        self.upstream = self.enterContext(provider(serve))
        client = http.client.HTTPConnection(self.address, timeout=4)
        self.addCleanup(client.close)
        req = dict(messages=messages or [], tools=[{"type": "function"}], stream=True)
        client.request("POST", "/v1/chat/completions", json.dumps(req),
                       {"Authorization": "Bearer trial-local"})
        self.assertEqual(json.loads(self.relay.stdout.readline()), req)
        future = self.pool.submit(self.session.stream, req, time.monotonic() + 6, self.relay)
        return client, future

    def records(self):
        return [json.loads(row[0]) for row in self.db.execute("select detail from usage order by id")]

    def test_incremental_delivery_and_replay(self):
        release = threading.Event()
        delta = b'data: {"model":"fixture","system_fingerprint":"fp","choices":[{"delta":{"reasoning":"private","tool_calls":[{"index":0,"id":"call-private"}]}}]}\n\n'

        def serve(handler):
            headers(handler)
            handler.wfile.write(FIRST)
            release.wait(3)
            handler.wfile.write(delta + STOP + USAGE + DONE)

        client, future = self.begin(serve)
        with client.getresponse() as response:
            self.assertEqual(response.status, 200)
            self.assertIsNone(response.getheader("Set-Cookie"))
            self.assertEqual(response.getheader("Retry-After"), "1")
            self.assertEqual(response.read(len(FIRST)), FIRST)
            self.assertFalse(future.done())
            release.set()
            self.assertEqual(response.read(), delta + STOP + USAGE + DONE)
        future.result(5)
        client, future = self.begin(serve, [{"role": "assistant", "reasoning_content": "private", "tool_calls": [{"id": "call-private"}]}])
        client.getresponse().read()
        future.result(5)
        records = self.records()
        self.assertEqual(summary(records)["opportunities"], 1)
        self.assertEqual(summary(records)["mismatches"], 0)
        self.assertNotIn("private", str(records))
        self.assertNotIn("fixture-only", str(records))

    def test_retry_after_flushed_tool_response(self):
        # A flush does not prove that the client accepted the first answer.
        for enabled in (False, True):
            with self.subTest(replay=enabled):
                self.session.row["replay"] = enabled
                self.session = HubSession(self.session.ledger, self.session.row, self.folder,
                                          self.session.connect)
                first = [{"role": "user", "content": "run"}]

                def send(messages, name):
                    def serve(handler):
                        headers(handler)
                        delta = dict(reasoning_content="marker-" + name,
                                     tool_calls=[dict(index=0, id=name)])
                        event = dict(model="fixture", system_fingerprint="fp",
                                     choices=[dict(delta=delta, finish_reason="tool_calls")])
                        handler.wfile.write(b"data: " + json.dumps(event).encode() + b"\n\n" + USAGE + DONE)

                    client, future = self.begin(serve, messages)
                    client.getresponse().read()
                    future.result(5)

                send(first, "discarded")
                send(first, "accepted")
                assistant = dict(role="assistant", tool_calls=[dict(id="accepted")])
                if enabled:
                    assistant["reasoning"] = "marker-accepted"
                send(first + [assistant, dict(role="tool", tool_call_id="accepted", content="ok")], "next")
                records = self.records()[-3:]
                self.assertEqual([r["retry"] for r in records], [False, True, False])
                self.assertTrue(all(r["match"] for r in records))
                self.assertEqual(records[-1]["available"], 1)
                self.assertEqual(summary(records)["total_tokens"], 45)
                self.assertNotIn("marker-", str(records))
                self.assertNotIn("accepted", (self.folder / "requests.jsonl").read_text())

    def test_disconnect_then_retry_and_incomplete_usage(self):
        release = threading.Event()

        def hang(handler):
            headers(handler)
            handler.wfile.write(USAGE + b'data: {"choices":[{"delta":{"reasoning":"lost","tool_calls":[{"id":"discarded"}]}}]}\n\n')
            release.wait(4)

        client, future = self.begin(hang)
        response = client.getresponse()
        self.assertEqual(response.read(len(USAGE)), USAGE)
        response.close()
        client.close()
        future.result(2)
        release.set()
        self.assertEqual(self.records()[0]["trace"]["termination"], "disconnect")

        def retry(handler):
            headers(handler)
            handler.wfile.write(b'data: {"model":"fixture","system_fingerprint":"fp"}\n\n'
                                + STOP + USAGE + USAGE + DONE)

        client, future = self.begin(retry)
        client.getresponse().read()
        future.result(5)

        def missing(handler):
            headers(handler)
            handler.wfile.write(FIRST + STOP + DONE)

        client, future = self.begin(missing)
        client.getresponse().read()
        future.result(5)
        stats = summary(self.records())
        self.assertEqual([r[0] for r in self.db.execute("select tokens from usage order by id")], [15, 15, None])
        self.assertEqual((stats["requests"], stats["receipts"], stats["total_tokens"]), (3, 2, 30))
        self.assertEqual(stats["transport_failures"], 2)
        self.assertEqual(stats["disconnects"], 1)
        self.assertEqual(stats["logical_requests"], 1)
        self.assertTrue(self.records()[1]["retry"])
        self.assertTrue(self.records()[1]["match"])
        self.assertNotIn("lost", str(self.records()))

    def test_done_before_http_close(self):
        release = threading.Event()
        body = (b'data: {"model":"fixture","system_fingerprint":"fp"}\n\n'
                + FIRST + STOP + USAGE + DONE)

        def delayed_eof(handler):
            headers(handler)
            handler.wfile.write(body[:-1])
            time.sleep(0.05)
            handler.wfile.write(body[-1:])
            release.wait(5)

        try:
            client, future = self.begin(delayed_eof)
            with client.getresponse() as response:
                self.assertEqual(response.read(len(body)), body)
            client.close()
            future.result(2)
            record, = self.records()
            self.assertEqual(record["status"], "complete")
            self.assertEqual(record["trace"]["termination"], "complete")
            self.assertEqual(summary([record])["transport_failures"], 0)
            self.assertEqual(record["total"], 15)
            self.assertFalse(self.session.replay.turns)
        finally:
            release.set()

    def test_usage_errors_survive_client_close_after_done(self):
        partial = b'data: {"usage":{"prompt_tokens":12}}\n\n'
        send = Exchange.send

        def wait_for_close(exchange, kind, **fields):
            # Keep HTTP open until the relay observes the client closing at DONE.
            if kind == "end" and close_at_done:
                self.assertTrue(exchange.cancelled.wait(2))
            send(exchange, kind, **fields)

        for usage, reason in ((b"", "missing_usage"), (USAGE + partial, "incomplete_usage")):
            body = FIRST + STOP + usage + DONE

            def serve(handler):
                headers(handler)
                handler.wfile.write(body)

            for close_at_done in (False, True):
                with self.subTest(reason=reason, close_at_done=close_at_done), \
                        patch.object(Exchange, "send", wait_for_close):
                    client, future = self.begin(serve)
                    with client.getresponse() as response:
                        received = response.read(len(body)) if close_at_done else response.read()
                        self.assertEqual(received, body)
                    client.close()
                    future.result(4)
                    record = self.records()[-1]
                    self.assertEqual(record["trace"]["termination"], reason)
                    self.assertEqual(record["status"], "StreamFailure")
                    self.assertEqual(summary([record])["receipts"], 0)
                    tokens, = self.db.execute("select tokens from usage where id=?", (record["id"],)).fetchone()
                    self.assertIsNone(tokens)

    def test_over_budget_preserves_breakdown(self):
        # Synthetic components reproduce the recorded total, not the lost receipt.
        usage = dict(prompt_tokens=255000, completion_tokens=3341, total_tokens=258341,
                     prompt_tokens_details=dict(cached_tokens=200000),
                     completion_tokens_details=dict(reasoning_tokens=3000))

        self.check_over_budget(usage)

    def test_over_budget_with_only_cache_components_for_input(self):
        self.check_over_budget(dict(prompt_cache_hit_tokens=200000, prompt_cache_miss_tokens=55000,
                                    completion_tokens=3341, total_tokens=258341,
                                    completion_tokens_details=dict(reasoning_tokens=3000)))

    def check_over_budget(self, usage):
        def serve(handler):
            headers(handler)
            handler.wfile.write(FIRST + STOP + b"data: " + json.dumps({"usage": usage}).encode()
                                + b"\n\n" + DONE)

        client, future = self.begin(serve)
        with client.getresponse() as response:
            with contextlib.suppress(http.client.IncompleteRead):
                response.read()
        future.result(5)
        self.assertTrue(self.session.ledger.stop.is_set())
        record, = self.records()
        self.assertEqual(record["trace"]["termination"], "over_budget")
        self.assertEqual(record["status"], "StreamFailure")
        self.assertEqual([record[k] for k in ("input", "output", "cached_input", "reasoning")],
                         [255000, 3341, 200000, 3000])
        self.assertEqual(json.loads((self.folder / "requests.jsonl").read_text()), record)
        self.assertEqual(self.db.execute("select tokens from usage").fetchall(), [(258341,)])
        stats = summary([record])
        self.assertEqual(stats["total_tokens"], 258341)
        self.assertEqual(stats["input"], 255000)

    def test_usage_detail_shapes(self):
        counts = usage_counts(dict(prompt_cache_hit_tokens=0, completion_tokens_details="bad",
                                   prompt_tokens_details={"cached_tokens": "private"}))
        self.assertEqual(counts, dict(input=None, output=None, cached_input=0, reasoning=None))

        for hits, misses, expected in (("100", "0", 100), (0, 3, 3), (0, 0, 0),
                                       (None, 3, None), (3, -1, None), (True, 1, None)):
            usage = dict(prompt_cache_hit_tokens=hits, prompt_cache_miss_tokens=misses)
            self.assertEqual(usage_counts(usage)["input"], expected)
            self.assertEqual(usage_counts(dict(usage, prompt_tokens=42))["input"], 42)

    def test_usage_snapshot_order(self):
        partial = b'data: {"usage":{"prompt_tokens":12}}\n\n'
        for snapshots, expected in ((partial + USAGE, 15), (USAGE + partial, None),
                                    (USAGE + partial + USAGE, 15)):
            with self.subTest(snapshots=snapshots):
                body = (b'data: {"model":"fixture","system_fingerprint":"fp"}\n\n'
                        + STOP + snapshots + DONE)

                def serve(handler):
                    headers(handler)
                    handler.wfile.write(body)

                client, future = self.begin(serve)
                with client.getresponse() as response:
                    self.assertEqual(response.read(), body)
                future.result(5)
                record = self.records()[-1]
                self.assertEqual(record["trace"]["termination"],
                                 "complete" if expected else "incomplete_usage")
                tokens, = self.db.execute("select tokens from usage where id=?", (record["id"],)).fetchone()
                self.assertEqual(tokens, expected)
                self.assertEqual(summary([record])["receipts"], int(expected is not None))

    def test_stalled_relay_deadline(self):
        def serve(handler):
            headers(handler)
            handler.wfile.write(b":" + b"x" * 64000 + b"\n")

        with provider(serve) as upstream, contextlib.ExitStack() as stack:
            read_fd, write_fd = os.pipe()
            reader = stack.enter_context(os.fdopen(read_fd, "rb"))
            writer = stack.enter_context(os.fdopen(write_fd, "wb"))
            # Fill the pipe before the controller attempts even the headers.
            os.set_blocking(write_fd, False)
            with self.assertRaises(BlockingIOError):
                while True:
                    os.write(write_fd, b"x" * 4096)
            os.set_blocking(write_fd, True)
            relay = SimpleNamespace(stdin=writer, stdout=self.relay.stdout)
            exchange = Exchange(relay, time.monotonic() + 0.4)
            trace = {}
            future = self.pool.submit(exchange.forward, http.client.HTTPConnection(*upstream),
                                      "/", b"{}", "fixture-only", trace, lambda usage: None)
            try:
                self.assertTrue(concurrent.futures.wait([future], timeout=2).done)
                self.assertIsInstance(future.exception(), RuntimeError)
                self.assertEqual(trace["termination"], "deadline")
            finally:
                reader.close()

    def test_missing_acknowledgement_respects_deadline(self):
        def serve(handler):
            headers(handler)
            handler.wfile.write(FIRST + STOP + USAGE + DONE)

        with provider(serve) as upstream, contextlib.ExitStack() as stack:
            read_fd, write_fd = os.pipe()
            stack.enter_context(os.fdopen(read_fd, "rb"))
            writer = stack.enter_context(os.fdopen(write_fd, "wb"))
            relay = SimpleNamespace(stdin=writer, stdout=self.relay.stdout)
            self.upstream = upstream
            future = self.pool.submit(self.session.stream, {"messages": []}, time.monotonic() + 1.5, relay)
            self.assertTrue(concurrent.futures.wait([future], timeout=4).done)
            self.assertIsInstance(future.exception(), RuntimeError)
            record, = self.records()
            self.assertEqual(record["trace"]["termination"], "deadline")
            stats = summary([record])
            self.assertEqual((stats["receipts"], stats["total_tokens"]), (1, 15))
            result = outcome({}, dict(solved=True, reward=1), stats, "RuntimeError", "RuntimeError")
            self.assertIs(result["timed_out"], True)
            self.assertIsNone(result["client_exit"])
            self.assertEqual((result["status"], result["reward"]), ("technical", 1))
            self.assertTrue(os.get_blocking(relay.stdout.fileno()))

    def test_partial_usage_is_unresolved(self):
        def partial(handler):
            headers(handler)
            handler.wfile.write(b'data: {"usage":{"prompt_tokens":12}}\n\n' + DONE)

        client, future = self.begin(partial)
        self.assertTrue(client.getresponse().read().endswith(DONE))
        future.result(5)
        record, = self.records()
        self.assertEqual(record["trace"]["termination"], "incomplete_usage")
        self.assertEqual(summary([record])["receipts"], 0)
        self.assertIsNone(self.db.execute("select tokens from usage").fetchone()[0])

    def test_status_and_credential_filter(self):
        def error(handler):
            headers(handler, 429)
            handler.wfile.write(b'{"error":{"code":"limited"}}')

        client, future = self.begin(error)
        with client.getresponse() as response:
            self.assertEqual(response.status, 429)
            self.assertEqual(response.getheader("Retry-After"), "1")
            self.assertIsNone(response.getheader("Set-Cookie"))
            self.assertEqual(response.read(), b'{"error":{"code":"limited"}}')
        future.result(5)
        self.assertTrue(self.session.ledger.stop.is_set())

        def echo(handler):
            headers(handler)
            handler.wfile.write(b"safe fixture-")
            time.sleep(0.05)
            handler.wfile.write(b"only")

        client, future = self.begin(echo)
        with self.assertRaises(http.client.IncompleteRead) as caught:
            client.getresponse().read()
        future.result(5)
        self.assertNotIn(b"fixture-", caught.exception.partial)
        self.assertNotIn("fixture-only", str(self.records()))

    def test_truncated_body_preserves_receipt(self):
        def short(handler):
            handler.send_response(200)
            handler.send_header("Content-Length", str(len(USAGE) + 99))
            handler.end_headers()
            handler.wfile.write(USAGE)

        client, future = self.begin(short)
        with self.assertRaises(http.client.IncompleteRead):
            client.getresponse().read()
        future.result(5)
        record, = self.records()
        self.assertEqual(record["total"], 15)
        self.assertEqual(record["trace"]["termination"], "truncated_http")
