"""Offline reproductions of the Hub dispatcher incident, with no paid launcher."""

from collections import Counter
import datetime
import json
from pathlib import Path
import sqlite3
import tempfile
import threading
import unittest
from unittest.mock import Mock

import arm_runtime
import dispatch_queue
import hub


class QueueTest(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.BASE = Path(tmp.name)
        (self.BASE / "evidence").mkdir()
        self.R = self.verify_offline = self
        self.stop = threading.Event()
        self.balance = Mock(return_value={"held": 0})
        self.call = Mock(return_value=b"")
        self.cleanup = Mock()
        self.session = Mock(side_effect=lambda row, folder: row["trial"])
        self.rows = [dict(trial=str(i), seq=i, task="fixture") for i in range(9)]
        self.setup_failures = set()
        self.starts = []
        self.requests = Counter()
        self.states = []
        self.published = {}
        self.release = threading.Event()
        self.release.set()
        self.barrier = None

    def now(self):
        return datetime.datetime.now(datetime.timezone.utc).isoformat()

    def write(self, path, value):
        path.write_text(json.dumps(value))
        if path.name == "status.json":
            self.states.append(value)
            if value["state"] == "draining":
                self.release.set()

    def read(self, path):
        return json.loads(path.read_text())

    def setup(self, row, container, folder, slot, streaming):
        self.starts.append(row["trial"])
        if row["trial"] in self.setup_failures:
            if self.barrier:
                self.barrier.wait(timeout=5)
            raise arm_runtime.RuntimeMismatch("missing fixture")

    def agent(self, row, slot, container, folder, invoke):
        self.requests[invoke] += 1
        if self.barrier:
            self.barrier.wait(timeout=5)
        if not self.release.wait(timeout=5) or self.stop.is_set():
            return dict(reason="paused")
        self.requests[invoke] += 1
        return dict(reason="complete")

    def verify(self, container, task, folder):
        return dict(solved=False, reward=0, seconds=1)

    def summary(self, trial):
        count = self.requests[trial]
        return dict(requests=count, receipts=count, total_tokens=count * 10,
                    transport_failures=0, mismatches=0, unknown_traces=0)

    def publish(self, result):
        previous = self.published.setdefault(result["trial"], result)
        self.assertEqual(previous, result)

    def dispatch(self, **kwargs):
        dispatch_queue.run(self, self, self.rows, self.publish, **kwargs)
        return self.states[-1]

    def test_drain_then_restart_and_replace_once(self):
        self.setup_failures = {"5", "6", "7"}
        self.barrier = threading.Barrier(8)
        self.release.clear()
        status = self.dispatch(threshold=3)
        self.assertFalse(self.stop.is_set())
        self.assertEqual(status["state"], "paused")
        self.assertEqual(status["pending"], 1)
        self.assertIn("3 consecutive", status["pause_reason"])
        self.assertTrue(status["recovery"])
        self.assertEqual(status["counts"], {"technical": 3, "unsolved": 5})
        self.assertEqual(self.cleanup.call_count, 8)
        self.assertCountEqual(self.starts, map(str, range(8)))
        self.assertEqual(self.requests, {str(i): 2 for i in range(5)})
        self.assertEqual(self.session.call_count, 5)
        draining = next(s for s in self.states if s["state"] == "draining")
        self.assertEqual(len(draining["active"]), 5)
        for i in range(5):
            result = self.published[str(i)]
            self.assertEqual(result["receipts"], 2)
            self.assertEqual(result["reward"], 0)
            self.assertLessEqual(result["started_at"], result["finished_at"])
        evidence = self.BASE / "evidence"
        saved = {p: p.read_bytes() for p in evidence.glob("*/*.json")}
        self.barrier = None
        self.rows.append(dict(self.rows[5], trial="5-r1", seq=10, retry_of="5"))
        self.assertEqual(self.dispatch(threshold=3)["state"], "finished")
        self.assertEqual(self.dispatch(threshold=3)["done"], 10)
        self.assertCountEqual(self.starts[8:], ["8", "5-r1"])
        self.assertEqual(self.published["5-r1"]["retry_of"], "5")
        for path, data in saved.items():
            self.assertEqual(path.read_bytes(), data)
        for parent in ("5", "0", "missing"):
            with self.subTest(parent=parent), self.assertRaises(ValueError):
                dispatch_queue.restore(self, self, self.rows + [dict(trial="extra", retry_of=parent)])

    def test_single_failed_setup_and_supervised_limit(self):
        self.setup_failures = {"0"}
        self.assertEqual(self.dispatch(threshold=1, limit=1)["state"], "paused")
        self.session.assert_not_called()
        self.assertFalse(self.requests)
        status = self.dispatch(threshold=1, limit=3)
        self.assertEqual(status["state"], "supervised_stop")
        self.assertEqual(status["queued"], 6)
        self.assertCountEqual(self.starts, ["0", "1", "2"])

    def test_external_containers_and_failure_streak_reset(self):
        self.call.return_value = b"".join(
            f"hint-{i}\n".encode() for i in range(7))
        self.setup_failures = {"0", "2", "3"}
        self.assertEqual(self.dispatch(threshold=3)["state"], "finished")
        self.assertEqual(max(len(s["active"]) for s in self.states), 1)
        self.assertEqual(self.session.call_count, 6)

    def test_emergency_file_or_ledger_stop_blocks_admission(self):
        for source in ("pause", "ledger"):
            with self.subTest(source=source):
                path = self.BASE / "pause"
                if source == "pause":
                    path.touch()
                else:
                    self.stop.set()
                self.assertEqual(self.dispatch(threshold=3)["state"], "paused")
                self.assertTrue(self.stop.is_set())
                self.assertFalse(self.starts)
                self.stop.clear()
                path.unlink(missing_ok=True)

    def test_unsafe_isolation_and_credentials_stop_before_inference(self):
        for i, source in enumerate(("isolation", "credentials")):
            with self.subTest(source=source):
                self.rows = [dict(trial=source, seq=i, task="fixture")]
                self.stop.clear()
                if source == "isolation":
                    def unsafe(row, container, folder, slot, streaming):
                        arm_runtime.checked_setup(dict(id="image", arm="dev"), "fixture",
                                                  "image", "/stage", folder,
                                                  lambda _: '{"runtime_mismatch":"unsafe","unsafe":true}')
                    self.setup = unsafe
                else:
                    self.setup = Mock()
                    self.session.side_effect = PermissionError
                self.assertEqual(self.dispatch(threshold=3)["pause_reason"], "Emergency stop")
                self.assertTrue(self.stop.is_set())
                self.assertFalse(self.requests)

    def test_isolation_stop_survives_evidence_write_failure(self):
        self.check_isolation_stop("setup-error.tmp")

    def test_isolation_stop_survives_evidence_rename_failure(self):
        self.check_isolation_stop("setup-error.json")

    def check_isolation_stop(self, blocked_path):
        # Leave one slot free so the next trial can only start after the first finishes.
        self.call.return_value = b"".join(f"hint-{i}\n".encode() for i in range(7))
        self.rows = self.rows[:2]
        setup = self.setup

        def unsafe(row, container, folder, slot, streaming):
            setup(row, container, folder, slot, streaming)
            if row["trial"] == "0":
                # A directory blocks either the initial write or the atomic rename.
                (folder / blocked_path).mkdir()
                arm_runtime.checked_setup(dict(id="image", arm="dev"), "fixture",
                                          "image", "/stage", folder,
                                          lambda _: '{"runtime_mismatch":"unsafe","unsafe":true}')

        self.setup = unsafe
        status = self.dispatch(threshold=3)
        self.assertTrue(self.stop.is_set())
        self.assertEqual(status["pause_reason"], "Emergency stop")
        self.assertEqual(status["pending"], 1)
        self.assertEqual(self.published["0"]["exception"], "setup_UnsafeIsolation")
        self.assertEqual(self.starts, ["0"])
        self.cleanup.assert_called_once()
        self.session.assert_not_called()
        self.assertFalse(self.requests)

    def test_emergency_during_drain_interrupts_active_turns(self):
        self.setup_failures = {"5", "6", "7"}
        self.barrier = threading.Barrier(8)
        self.release.clear()
        write = self.write

        def emergency(path, value):
            if value.get("state") == "draining":
                self.stop.set()
            write(path, value)

        self.write = emergency
        status = self.dispatch(threshold=3)
        self.assertEqual(status["pause_reason"], "Emergency stop")
        self.assertEqual(self.requests, {str(i): 1 for i in range(5)})
        self.assertEqual(self.cleanup.call_count, 8)
        self.assertEqual(status["pending"], 1)

    def test_supervised_replay_mismatch_pauses_even_with_grade(self):
        summary = self.summary
        self.summary = lambda trial: dict(summary(trial), mismatches=1)
        status = self.dispatch(threshold=1, limit=1)
        self.assertEqual(status["state"], "paused")
        self.assertIn("replay", status["pause_reason"])
        self.assertEqual(self.published["0"]["status"], "unsolved")
        self.assertFalse(self.stop.is_set())

    def test_missing_billed_evidence_blocks_entire_schedule(self):
        self.rows = self.rows[:2]
        self.dispatch(threshold=3)
        self.starts.clear()
        self.published.clear()
        folder = self.BASE / "evidence" / "1"
        folder.rename(self.BASE / "missing")
        with self.assertRaisesRegex(ValueError, "Missing evidence"):
            self.dispatch(threshold=3)
        self.assertFalse(self.starts)
        self.assertFalse(self.published)
        self.assertEqual(self.requests, {"0": 2, "1": 2})

    def test_inconsistent_usage_blocks_publication_and_restart(self):
        self.rows = self.rows[:1]
        self.dispatch(threshold=3)
        self.published.clear()
        path = self.BASE / "evidence" / "0" / "result.json"
        saved = self.read(path)
        for key in ("requests", "receipts", "total_tokens"):
            with self.subTest(key=key):
                self.write(path, dict(saved, **{key: saved[key] + 1}))
                with self.assertRaisesRegex(ValueError, "Reconcile evidence"):
                    self.dispatch(threshold=3)
        self.assertEqual(self.starts, ["0"])
        self.assertFalse(self.published)

    def test_pause_between_turns_blocks_reservation_without_controller_poll(self):
        self.lock = threading.RLock()
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.execute("create table usage(id integer primary key, trial, at, status)")
        self.CONTEXT = 100
        self.balance.return_value = {"remaining": 500}
        hub.reserve(self, "0")
        (self.BASE / "pause").touch()
        with self.assertRaisesRegex(StopIteration, "paused"):
            hub.reserve(self, "0")
        self.assertTrue(self.stop.is_set())
        (self.BASE / "pause").unlink()
        with self.assertRaises(StopIteration):
            hub.reserve(self, "1")
        self.stop.clear()
        self.balance.return_value = {"remaining": 99}
        with self.assertRaises(StopIteration):
            hub.reserve(self, "1")
        self.assertTrue(self.stop.is_set())
        self.assertEqual(self.db.execute("select trial from usage").fetchall(), [("0",)])

    def test_unreconciled_work_never_restarts(self):
        self.balance.return_value = {"held": 1}
        with self.assertRaises(RuntimeError):
            self.dispatch(threshold=3)
        self.balance.return_value = {"held": 0}
        (self.BASE / "evidence" / "0").mkdir()
        with self.assertRaises(FileNotFoundError):
            self.dispatch(threshold=3)
        self.assertFalse(self.starts)
