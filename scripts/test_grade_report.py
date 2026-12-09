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
            repo = s / "repo"
            subprocess.run(["git", "init", "-q", str(repo)], check=True)
            hook = repo / ".git/commandem-hook"
            hook.mkdir(parents=True)
            row = lambda start, secs, ex, hookname="pre-push": f"{start}\t-\t{secs}\t{hookname}\t-\t{ex}\t/w\n"
            (hook / "hook-timing.log").write_text(
                row("2026-12-08T10:00:00Z", 0, 0) + row("2026-12-08T11:00:00Z", 600, 0)
                + row("2026-12-08T12:00:00Z", 1200, 0) + row("2026-12-08T13:00:00Z", 900, 1)
                + row("2026-12-08T14:00:00Z", 50, 0, "swift-test-menubar") + row("2026-11-01T10:00:00Z", 9999, 0))
            out = subprocess.run([sys.executable, str(SCRIPT), "--support", tmp, "--repo", str(repo), "--week", "2026-W50", "--save"],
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
            # Successful pre-push rows of the week only: 0, 600, 1200 s.
            self.assertEqual(r["push"]["pushes"], 3)
            self.assertEqual(r["push"]["median_minutes"], 10.0)
            self.assertEqual(r["push"]["pushes_that_ran_checks"], 2)
            self.assertEqual(r["push"]["median_minutes_when_checks_ran"], 15.0)

    def test_missing_sources_say_so(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = subprocess.run([sys.executable, str(SCRIPT), "--support", tmp, "--repo", tmp, "--week", "2026-W50"],
                                 capture_output=True, text=True)
            self.assertEqual(out.returncode, 0, out.stderr)
            r = json.loads(out.stdout)["grade"]
            self.assertEqual(r["lookout"]["false_positive_rate"], "no resolved wakes")
            self.assertEqual(r["slots"]["queue_wait_p95_seconds"], "no runs")
            self.assertIn("no source", r["push"]["median_minutes"])



class WeeklySchedule(unittest.TestCase):
    """Opt-in weekly --save (Admiral 2026-12-09): --install writes a
    LaunchAgent and says where; --uninstall removes it. The test points the
    agents dir at a temp dir and disables launchctl."""

    def test_install_and_uninstall_are_explicit_and_disclosed(self):
        import os
        import plistlib
        with tempfile.TemporaryDirectory() as tmp:
            env = dict(os.environ, COMMANDEM_GRADE_LAUNCHAGENTS=tmp, COMMANDEM_GRADE_NO_LAUNCHCTL="1",
                       COMMANDEM_LABEL_PREFIX="test.prefix")
            out = subprocess.run([sys.executable, str(SCRIPT), "--install", "--support", tmp + "/s", "--repo", tmp],
                                 capture_output=True, text=True, env=env)
            self.assertEqual(out.returncode, 0, out.stderr)
            plist = Path(tmp) / "test.prefix.grade-weekly.plist"
            self.assertTrue(plist.exists())
            self.assertIn(str(plist), out.stdout, "install must say where the job lives")
            spec = plistlib.loads(plist.read_bytes())
            self.assertEqual(spec["Label"], "test.prefix.grade-weekly")
            self.assertIn("--save", spec["ProgramArguments"])
            self.assertEqual(spec["StartCalendarInterval"], {"Weekday": 1, "Hour": 6, "Minute": 0})
            out = subprocess.run([sys.executable, str(SCRIPT), "--uninstall"], capture_output=True, text=True, env=env)
            self.assertEqual(out.returncode, 0, out.stderr)
            self.assertFalse(plist.exists())
            # A plain report run never installs anything.
            subprocess.run([sys.executable, str(SCRIPT), "--support", tmp + "/s", "--repo", tmp],
                           capture_output=True, text=True, env=env)
            self.assertFalse(plist.exists())


if __name__ == "__main__":
    unittest.main()
