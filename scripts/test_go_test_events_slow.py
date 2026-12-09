#!/usr/bin/env python3
"""Roadmap 1305.49: the gate flags Go tests over the 5 s budget, keeps a
weekly list, and honors waiver notes. Flags never fail the gate."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parent / "git-hooks" / "go-test-events.py"


def events(*rows):
    return "".join(json.dumps(r) + "\n" for r in rows)


class SlowTestBudget(unittest.TestCase):
    def run_events(self, stream, waivers="", budget=None):
        with tempfile.TemporaryDirectory() as tmp:
            env = dict(os.environ)
            waiver = Path(tmp) / "waivers.txt"
            waiver.write_text(waivers)
            env["COMMANDEM_SLOW_TEST_WAIVERS"] = str(waiver)
            if budget is not None:
                env["COMMANDEM_SLOW_TEST_SECONDS"] = str(budget)
            proc = subprocess.run([sys.executable, str(SCRIPT), "parallel", tmp, "run1"],
                                  input=stream, capture_output=True, text=True, env=env)
            slow = Path(tmp) / "go-test-slow.jsonl"
            rows = [json.loads(l) for l in slow.read_text().splitlines()] if slow.exists() else []
            return proc, rows

    STREAM = events(
        {"Action": "pass", "Package": "p/a", "Test": "TestFast", "Elapsed": 0.4},
        {"Action": "pass", "Package": "p/a", "Test": "TestSlow", "Elapsed": 7.25},
        {"Action": "pass", "Package": "p/a", "Test": "TestSlow/sub", "Elapsed": 7.0},
        {"Action": "fail", "Package": "p/b", "Test": "TestWaived", "Elapsed": 9.0},
        {"Action": "pass", "Package": "p/a", "Elapsed": 8.0},
    )

    def test_flags_only_top_level_tests_over_budget(self):
        proc, rows = self.run_events(self.STREAM, waivers="p/b TestWaived # fixture spins a real server\n")
        self.assertEqual(proc.returncode, 0)
        self.assertIn("SLOW (over 5s budget): p/a TestSlow 7.2s", proc.stderr)
        self.assertNotIn("TestFast", proc.stderr)
        self.assertNotIn("TestSlow/sub", proc.stderr)
        self.assertIn("waived: p/b TestWaived 9.0s (fixture spins a real server)", proc.stderr)
        self.assertEqual([(r["test"], r["waived"]) for r in rows], [("TestSlow", False), ("TestWaived", True)])

    def test_budget_override_and_quiet_when_nothing_is_slow(self):
        proc, rows = self.run_events(self.STREAM, budget=60)
        self.assertNotIn("SLOW", proc.stderr)
        self.assertEqual(rows, [])


if __name__ == "__main__":
    unittest.main()
