"""Loopback integration tests for the Go relay and the diagnostic controller."""

import concurrent.futures
import contextlib
import http.client
import json
from pathlib import Path
import sqlite3
import subprocess
import tempfile
import threading
import time
from types import SimpleNamespace
import unittest

from fixture import DONE, FIRST, STOP, USAGE, headers, provider, start_relay
from hub import HubSession, summary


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
        delta = b'data: {"model":"fixture","system_fingerprint":"fp","choices":[{"delta":{"reasoning":"private"}}]}\n\n'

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
        client, future = self.begin(serve, [{"role": "assistant", "reasoning_content": "private"}])
        client.getresponse().read()
        future.result(5)
        records = self.records()
        self.assertEqual(summary(records)["opportunities"], 1)
        self.assertEqual(summary(records)["mismatches"], 0)
        self.assertNotIn("private", str(records))
        self.assertNotIn("fixture-only", str(records))

    def test_disconnect_then_retry_and_incomplete_usage(self):
        release = threading.Event()

        def hang(handler):
            headers(handler)
            handler.wfile.write(USAGE)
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

    def test_partial_usage_is_unresolved(self):
        def partial(handler):
            headers(handler)
            handler.wfile.write(b'data: {"usage":{"prompt_tokens":12}}\n\n' + DONE)

        client, future = self.begin(partial)
        with self.assertRaises(http.client.IncompleteRead):
            client.getresponse().read()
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
