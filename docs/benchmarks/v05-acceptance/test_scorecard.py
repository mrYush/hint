"""Offline controls for fixture delivery, grading and paired decisions."""

import contextlib
import csv
import hashlib
import io
import json
import math
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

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
                artifact = workspace / "report.json"
                self.assertFalse(sc.grade_artifact(task, artifact))
                artifact.write_text(json.dumps(answer, indent=4))
                self.assertTrue(sc.grade_artifact(task, artifact))
                artifact.write_text(json.dumps(answer[:-1] if isinstance(answer, list) else {}))
                self.assertFalse(sc.grade_artifact(task, artifact))

    def test_balanced_passes(self):
        slots = list(sc.schedule())
        first = [(t, a) for t, rep, a in slots if rep == 1]
        second = [(t, a) for t, rep, a in slots if rep == 2]
        self.assertEqual(second, first[::-1])

    def cli(self, *args):
        return subprocess.run([sys.executable, sc.__file__, *args], text=True, capture_output=True)

    def test_collection_required_before_grading(self):
        task = "archive-embargo"
        prepared = self.root / "input"
        self.assertEqual(self.cli("prepare", task, prepared).returncode, 0)
        for directory in (prepared, self.root):
            result = self.cli("verify", task, directory)
            self.assertEqual((result.returncode, result.stdout.strip()), (2, "technical"))
        def interrupted_copy(args, check):
            (Path(args[-1]) / "report.json").write_text('["ax","bx"]')
            raise subprocess.CalledProcessError(1, args)

        with patch.object(sc.subprocess, "check_output", return_value="exited abc"):
            with patch.object(sc.subprocess, "run", side_effect=interrupted_copy):
                with self.assertRaises(subprocess.CalledProcessError):
                    sc.collect(task, self.root, "runner:/work/.")
            self.assertEqual(list(self.root.iterdir()), [prepared])
            with patch.object(sc.subprocess, "run") as copy:
                sc.collect(task, self.root, "runner:/work/.")
                self.assertIn("abc:/work/.", copy.call_args.args[0])
        result = self.cli("verify", task, self.root)
        self.assertEqual((result.returncode, result.stdout.strip()), (0, "fail"))
        self.assertEqual(self.cli("verify", "cue-stack", self.root).returncode, 2)
        with self.assertRaises(FileExistsError):
            sc.collect(task, self.root, "runner:/work/.")

    def test_archive_policy_and_ambiguous_json(self):
        artifact = self.root / "report.json"
        # Include the collection-date boundary and the early item override.
        artifact.write_text('["ax", "bx"]')
        self.assertTrue(sc.grade_artifact("archive-embargo", artifact))
        artifact.write_text('["ax", "bx", "bz"]')
        self.assertFalse(sc.grade_artifact("archive-embargo", artifact))
        artifact.write_text('{"p1":"desk","p1":"vault","p2":"store"}')
        self.assertFalse(sc.grade_artifact("parcel-custody", artifact))
        self.assertFalse(sc.matches(True, 1))
        self.assertFalse(sc.matches(sc.Decimal("1.00000000000000001"), 1))
        artifact.unlink()
        artifact.symlink_to(sc.HERE / "expected.json")
        self.assertFalse(sc.grade_artifact("parcel-custody", artifact))

    def ledger(self, rows):
        path = self.root / "ledger.csv"
        with path.open("w", newline="") as stream:
            writer = csv.writer(stream)
            writer.writerow(("series_id", "family", "repeat", "arm", "attempt", "outcome", "claimed_complete"))
            writer.writerows(("test-series", *r) for r in rows)
        return sc.observations(path, "test-series")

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

    def test_summary_binds_rows_to_the_frozen_record(self):
        record = {"run_name": "control-1", "evaluation_commit": "a" * 40,
                  "candidate_commit": "b" * 40, "image_digest": "sha256:" + "1" * 64,
                  "provider_endpoint": "mock", "provider_deployment": "A",
                  "effective_settings": {"temperature": 0}, "limits": {"calls": 32},
                  "prices": {"per_call": 0},
                  "schedule_sha256": hashlib.sha256(self.cli("schedule").stdout.encode()).hexdigest(),
                  "harness_sha256": dict.fromkeys(sc.ARMS, "2" * 64),
                  "adapter_sha256": dict.fromkeys(sc.ARMS, "3" * 64)}
        path, ledger = self.root / "run.json", self.root / "ledger.csv"
        path.write_text(json.dumps(record))
        first = self.cli("series-id", path).stdout.strip()
        self.assertEqual(first, hashlib.sha256(path.read_bytes()).hexdigest())
        ledger.write_text("series_id,family,repeat,arm,attempt,outcome,claimed_complete\n"
                          f"{first},cue-stack,1,v05,1,pass,yes\n")
        self.assertEqual(json.loads(self.cli("summarize", path, ledger).stdout)["series_id"], first)
        record["provider_deployment"] = "B"
        path.write_text(json.dumps(record))
        second = sc.series_id(path)
        self.assertNotEqual(first, second)
        with ledger.open("a") as out:
            out.write(f"{second},cue-stack,1,v043,1,fail,no\n")
        result = self.cli("summarize", path, ledger)
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("series mismatch", result.stderr)
        self.assertEqual(result.stdout, "")
        record["schedule_sha256"] = "0" * 64
        path.write_text(json.dumps(record))
        with self.assertRaisesRegex(ValueError, "schedule digest"):
            sc.series_id(path)
        del record["candidate_commit"]
        path.write_text(json.dumps(record))
        with self.assertRaisesRegex(ValueError, "candidate_commit"):
            sc.series_id(path)

    def test_small_sample_decision_and_coverage(self):
        outcomes = {(t, r, a): ("pass" if a == "v05" and r == 1 else "fail", "no")
                    for t, r, a in sc.schedule()}
        summary = sc.summarize(outcomes)
        comparison = summary["competitive"]["DSH"]
        self.assertEqual(comparison["delta_pp"], 50)
        self.assertLess(comparison["adjusted_interval_pp"][0], 5)
        self.assertEqual(comparison["decision"], "inconclusive")
        self.assertFalse(summary["advantage_over_all_three"])
        # Enumerate every binomial count at the five-point null in two populations.
        for gain, probability in ((50, 0.7), (100, 0.525)):
            misses = [0.0, 0.0]
            for k in range(11):
                mass = math.comb(10, k) * probability**k * (1 - probability)**(10 - k)
                low, high = sc.paired_interval([gain] * k + [-100] * (10 - k))
                if low > 5:
                    misses[0] += mass
                if high < 5:
                    misses[1] += mass
            self.assertLessEqual(max(misses), 0.05 / 6)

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
