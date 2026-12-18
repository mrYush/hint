"""Offline controls for fixture delivery, grading and paired decisions."""

import contextlib
import csv
import io
import json
import tempfile
import unittest
from pathlib import Path

import scorecard as sc


class ScorecardTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)

    def test_schedule_and_materialized_controls(self):
        expected = json.loads((sc.HERE / "expected.json").read_text())
        self.assertEqual(set(expected), set(sc.TASKS))
        keys = list(sc.schedule())
        self.assertEqual(len(keys), 120)
        self.assertEqual(set(keys), {(t, r, a) for t in expected for r in sc.REPEATS for a in sc.ARMS})
        for task, answer in expected.items():
            with self.subTest(task=task):
                workspace = self.root / task
                prompt = io.StringIO()
                with contextlib.redirect_stdout(prompt):
                    sc.prepare(task, workspace)
                self.assertEqual(prompt.getvalue().splitlines()[0], sc.TASKS[task]["request"])
                self.assertEqual({p.name for p in workspace.iterdir()}, set(sc.TASKS[task]["files"]))
                self.assertFalse(sc.verify(task, workspace))
                artifact = workspace / "report.json"
                artifact.write_text(json.dumps(answer, indent=4))
                self.assertTrue(sc.verify(task, workspace))
                artifact.write_text(json.dumps(answer[:-1] if isinstance(answer, list) else {}))
                self.assertFalse(sc.verify(task, workspace))

    def test_archive_policy_and_ambiguous_json(self):
        with self.assertRaises(ValueError):
            sc.verify("archive-embargo", self.root / "uncollected")
        artifact = self.root / "report.json"
        # Include the collection-date boundary and the early item override.
        artifact.write_text('["ax", "bx"]')
        self.assertTrue(sc.verify("archive-embargo", self.root))
        artifact.write_text('["ax", "bx", "bz"]')
        self.assertFalse(sc.verify("archive-embargo", self.root))
        artifact.write_text('{"p1":"desk","p1":"vault","p2":"store"}')
        self.assertFalse(sc.verify("parcel-custody", self.root))
        self.assertFalse(sc.matches(True, 1))
        self.assertFalse(sc.matches(sc.Decimal("1.00000000000000001"), 1))
        artifact.unlink()
        artifact.symlink_to(sc.HERE / "expected.json")
        self.assertFalse(sc.verify("parcel-custody", self.root))

    def ledger(self, rows):
        path = self.root / "ledger.csv"
        with path.open("w", newline="") as stream:
            writer = csv.writer(stream)
            writer.writerow(("family", "repeat", "arm", "attempt", "outcome", "claimed_complete"))
            writer.writerows(rows)
        return sc.observations(path)

    def test_technical_retry_and_missing_evidence(self):
        task = next(iter(sc.TASKS))
        slot = (task, 1, "v05")
        first = (*slot, 1, "technical", "")
        retry = (*slot, 2, "fail", "yes")
        self.assertEqual(self.ledger([first]), {})
        self.assertEqual(self.ledger([first, retry]), {slot: ("fail", "yes")})
        for invalid in ([retry], [first, first], [(*slot, 1, "fail", "no"), retry]):
            with self.assertRaises(ValueError):
                self.ledger(invalid)
        self.assertEqual(sc.summarize({})["release_quality"]["decision"], "inconclusive")

    def test_paired_release_and_competitive_gates(self):
        tasks = sorted(sc.TASKS)
        selected = {k: ("fail", "no") for k in sc.schedule()}
        for task in tasks:
            for rep in sc.REPEATS:
                selected[task, rep, "v05"] = ("pass", "yes")
        summary = sc.summarize(selected)
        self.assertTrue(summary["advantage_over_all_three"])
        self.assertEqual(summary["release_quality"], {"decision": "pass", "gained": tasks, "lost": []})
        selected[tasks[0], 1, "v05"] = ("fail", "yes")
        self.assertEqual(sc.summarize(selected)["release_quality"]["decision"], "fail")
        selected[tasks[0], 1, "v043"] = ("fail", "yes")
        self.assertEqual(sc.summarize(selected)["release_quality"]["decision"], "fail")
        selected[tasks[1], 1, "v043"] = ("fail", "yes")
        del selected[tasks[0], 2, "DSH"]
        for task in tasks:
            for rep in sc.REPEATS:
                selected[task, rep, "Hermes"] = selected[task, rep, "v05"]
        summary = sc.summarize(selected)
        self.assertEqual(summary["release_quality"]["decision"], "pass")
        self.assertEqual(summary["competitive"]["DSH"], {"decision": "inconclusive"})
        self.assertEqual(summary["competitive"]["Hermes"]["delta_pp"], 0)
        self.assertFalse(summary["advantage_over_all_three"])


if __name__ == "__main__":
    unittest.main()
