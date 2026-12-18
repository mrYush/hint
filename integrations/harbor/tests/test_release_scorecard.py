"""Run the offline WP2R.2 benchmark controls with the benchmark integration checks."""

import subprocess
import sys
import unittest
from pathlib import Path


class ReleaseScorecardTests(unittest.TestCase):
    """Exercise the standalone release evaluator in its documented environment."""

    def test_offline_controls(self) -> None:
        """Run fixture, artifact and comparison controls without model access."""
        suite = (
            Path(__file__).resolve().parents[3]
            / "docs"
            / "benchmarks"
            / "v05-acceptance"
        )
        subprocess.run(
            [sys.executable, "-m", "unittest", "-v", "test_scorecard"],
            cwd=suite,
            check=True,
        )
