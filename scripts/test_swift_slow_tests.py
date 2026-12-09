#!/usr/bin/env python3
"""Roadmap 1305.49, Swift half: Swift tests over 10 s are flagged from a
test log, listed weekly, and waivable. Flags never fail anything."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parent / "swift-slow-tests.py"
LOG = """Test Case '-[CommandemMenuBarTests.FastTests testQuick]' passed (0.012 seconds).
Test Case '-[CommandemMenuBarTests.SlowTests testHeavy]' passed (12.500 seconds).
Test Case '-[CommandemMenuBarTests.SlowTests testBroken]' failed (11.000 seconds).
Test Case '-[CommandemMenuBarTests.WaivedTests testLive]' passed (30.250 seconds).
Test Suite 'All tests' passed at 2026-12-09 12:00:00.000.
"""


class SwiftSlowTests(unittest.TestCase):
    def run_script(self, budget=None):
        with tempfile.TemporaryDirectory() as tmp:
            log = Path(tmp) / "ordinary.log"
            log.write_text(LOG)
            waivers = Path(tmp) / "waivers.txt"
            waivers.write_text("CommandemMenuBarTests.WaivedTests testLive # drives a real window\n")
            env = dict(os.environ, COMMANDEM_SLOW_TEST_WAIVERS=str(waivers))
            if budget is not None:
                env["COMMANDEM_SLOW_SWIFT_TEST_SECONDS"] = str(budget)
            out = subprocess.run([sys.executable, str(SCRIPT), "--log-dir", tmp, str(log)],
                                 capture_output=True, text=True, env=env)
            listed = Path(tmp) / "swift-test-slow.jsonl"
            rows = [json.loads(l) for l in listed.read_text().splitlines()] if listed.exists() else []
            return out, rows

    def test_flags_tests_over_ten_seconds(self):
        out, rows = self.run_script()
        self.assertEqual(out.returncode, 0, out.stderr)
        self.assertIn("SLOW (over 10s budget): CommandemMenuBarTests.SlowTests testHeavy 12.5s", out.stderr)
        self.assertIn("SLOW (over 10s budget): CommandemMenuBarTests.SlowTests testBroken 11.0s", out.stderr)
        self.assertIn("waived: CommandemMenuBarTests.WaivedTests testLive 30.2s (drives a real window)", out.stderr)
        self.assertNotIn("testQuick", out.stderr)
        self.assertEqual(len(rows), 3)
        self.assertEqual(sum(1 for r in rows if r["waived"]), 1)

    def test_quiet_under_a_raised_budget(self):
        out, rows = self.run_script(budget=60)
        self.assertEqual(out.returncode, 0)
        self.assertNotIn("SLOW", out.stderr)
        self.assertEqual(rows, [])


if __name__ == "__main__":
    unittest.main()
