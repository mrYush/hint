"""Offline controls for replay attribution and independent grading."""

import unittest

from hub import outcome, summary
from replay import Replay, digest, linkage


def turn(name, text="private"):
    return dict(role="assistant", tool_calls=[dict(id=name)], reasoning=text)


class ReplayTest(unittest.TestCase):
    def test_trace_categories(self):
        for enabled, observed, sent, category in (
            (True, "private", "", "missing"),
            (True, "private", "changed", "unequal"),
            (True, "", "private", "unexpected"),
            (False, "private", "private", "unexpected"),
            (True, "", "", None),
            (False, "private", "", None),
        ):
            with self.subTest(enabled=enabled, category=category):
                replay = Replay(enabled)
                replay.remember((), linkage([dict(id="a")]), digest(observed))
                _, check = replay.inspect(dict(messages=[turn("a", sent)]))
                self.assertEqual(check["match"], category is None)
                if category:
                    self.assertEqual(check[category], 1)
                self.assertNotIn("private", str(check))

    def test_compaction_unknown_and_reordered_history(self):
        replay = Replay(True)
        a, b = turn("a"), turn("b")
        for history, response in (([], a), ([a], b)):
            path, _ = replay.inspect(dict(messages=history))
            replay.remember(path, linkage(response["tool_calls"]), digest("private"))
        _, check = replay.inspect(dict(messages=[b]))
        self.assertTrue(check["compacted"])
        self.assertTrue(check["match"])
        for messages in ([b, a], [turn("other")], [dict(role="assistant")], [a, a]):
            _, check = replay.inspect(dict(messages=messages))
            self.assertIsNone(check["match"])
            self.assertGreater(check["unknown"], 0)
        replay.remember((), linkage(a["tool_calls"]), digest("different"))
        self.assertIsNone(replay.inspect(dict(messages=[a]))[1]["match"])

    def test_parallel_calls_and_retry(self):
        replay = Replay(True)
        message = turn("a")
        message["tool_calls"].append(dict(id="b"))
        replay.remember((), linkage(message["tool_calls"]), digest("private"))
        message["tool_calls"].reverse()
        message["reasoning"] = ""
        records = []
        for attempt in range(2):
            _, check = replay.inspect(dict(messages=[message]))
            self.assertEqual(check["retry"], bool(attempt))
            records.append(dict(check, status="complete", total=15, trace=dict(finish_reason="stop")))
        stats = summary(records)
        self.assertEqual((stats["missing_traces"], stats["mismatches"], stats["retries"]), (1, 1, 1))
        self.assertEqual(stats["total_tokens"], 30)

    def test_compaction_boundary_survives_growth_and_retries(self):
        replay = Replay(True)
        records = []
        for history, response in (("", "a"), ("a", "b"), ("b", "c"), ("bc", "d"),
                                  ("bcd", "e"), ("bcd", "f"), ("cd", "g")):
            path, check = replay.inspect(dict(messages=[turn(i) for i in history]))
            replay.remember(path, linkage(turn(response)["tool_calls"]), digest("private"))
            records.append(dict(check, status="complete", total=15, trace=dict(finish_reason="stop")))
        stats = summary(records[:-1])
        self.assertEqual((stats["compactions"], stats["compacted_requests"]), (1, 3))
        self.assertEqual((stats["reasoning_replay_requests"], stats["opportunities"]), (4, 4))
        self.assertEqual((stats["reasoning_replay_attempts"], stats["total_tokens"]), (5, 90))
        self.assertEqual(summary(records)["compactions"], 2)

    def test_unlinked_replay_and_transport_timeout(self):
        replay = Replay(True)
        _, check = replay.inspect(dict(messages=[turn("unknown")]))
        stats = summary([dict(check, status="interrupted", trace=dict(termination="timeout"))])
        self.assertEqual(stats["reasoning_replay_attempts"], 1)
        self.assertEqual((stats["reasoning_replay_requests"], stats["opportunities"]), (0, 0))
        self.assertIsNone(outcome({}, {}, stats, "", "")["timed_out"])

    def test_legacy_evidence(self):
        record = dict(status="complete", total=15, match=False, replayed=0,
                      trace=dict(finish_reason="stop"))
        stats = summary([record])
        self.assertEqual((stats["legacy_ambiguous"], stats["mismatches"]), (1, 0))

    def test_passing_workspace_after_client_error_or_timeout(self):
        # Both 026-a and 080-a had exit 143 and a passing verifier.
        for reason in ("client_error", "timeout"):
            for failures in (0, 1):
                result = outcome(dict(client_exit=143, reason=reason), dict(solved=True, reward=1),
                                 dict(requests=2, receipts=2, transport_failures=failures), reason, "")
                self.assertEqual(result["status"], "technical" if failures else "solved")
                self.assertEqual(result["client_exit"], 143)
                self.assertEqual(result["timed_out"], reason == "timeout")
                self.assertEqual(result["reward"], 1)
                self.assertTrue(result["verifier_solved"])
