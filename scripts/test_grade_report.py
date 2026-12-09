#!/usr/bin/env python3
"""Roadmap 1305.1: the weekly Raise-the-grade report computes each target
from support-dir records and says "no source" instead of guessing."""
import json
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

SCRIPT = Path(__file__).resolve().parent / "grade_report.py"


def jl(path, rows):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text("".join(json.dumps(r) + "\n" for r in rows))


class GradeReport(unittest.TestCase):
    def test_computes_targets_for_the_week(self):
        with tempfile.TemporaryDirectory() as tmp:
            s = Path(tmp)
            jl(s / "admiral/wakes.jsonl", [{"seq": 1, "at": "2026-12-08T10:00:00Z"},
                                           {"seq": 2, "at": "2026-12-09T10:00:00Z"},
                                           {"seq": 3, "at": "2026-11-20T10:00:00Z"}])
            jl(s / "admiral/wake_outcomes.jsonl", [{"seq": 1, "outcome": "acted"}, {"seq": 2, "outcome": "dismissed"}])
            jl(s / "slots/runs.jsonl", [{"finished_at": "2026-12-08T10:00:00Z", "wait_seconds": w} for w in range(1, 21)]
               + [{"finished_at": "2026-11-01T10:00:00Z", "wait_seconds": 9999}])
            (s / "slots/jobs").mkdir(parents=True)
            (s / "slots/jobs/a.json").write_text(json.dumps({"state": "gone", "ended_at": "2026-12-09T01:00:00Z", "stopped_by": "unknown", "launcher_alive": True}))
            (s / "slots/jobs/b.json").write_text(json.dumps({"state": "done", "ended_at": "2026-12-09T01:00:00Z"}))
            (s / "owner_step_answers.json").write_text(json.dumps({"schema_version": 1, "answers": {
                "x": {"answered": True, "answered_at": "2026-12-08T12:00:00Z"},
                "y": {"answered": True, "answered_at": "2026-12-09T12:00:00Z"},
                "z": {"anchor": "a"}}}))
            out = subprocess.run([sys.executable, str(SCRIPT), "--support", tmp, "--week", "2026-W50", "--save"],
                                 capture_output=True, text=True)
            self.assertEqual(out.returncode, 0, out.stderr)
            r = json.loads((s / "grade/2026-W50.json").read_text())
            self.assertEqual(r["lookout"]["wakes"], 2)
            self.assertEqual(r["lookout"]["false_positive_rate"], 0.5)
            self.assertEqual(r["slots"]["runs"], 20)
            self.assertEqual(r["slots"]["queue_wait_p95_seconds"], 19)
            self.assertEqual(r["slots"]["vanished_jobs"], 1)
            self.assertEqual(r["slots"]["vanished_launcher_alive"], 1)
            self.assertEqual(r["owner"]["decisions"], 2)
            self.assertEqual(r["owner"]["records_with_answered_at"], 2)
            self.assertEqual(r["owner"]["records_total"], 3)
            self.assertIn("no source", r["push"]["median_minutes"])

    def test_missing_sources_say_so(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = subprocess.run([sys.executable, str(SCRIPT), "--support", tmp, "--week", "2026-W50"],
                                 capture_output=True, text=True)
            self.assertEqual(out.returncode, 0, out.stderr)
            r = json.loads(out.stdout)["grade"]
            self.assertEqual(r["lookout"]["false_positive_rate"], "no resolved wakes")
            self.assertEqual(r["slots"]["queue_wait_p95_seconds"], "no runs")


if __name__ == "__main__":
    unittest.main()
