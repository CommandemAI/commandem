"""The fictional demo fleet seeds the state files the real status pipeline reads.

Run: python3 -I -m pytest -q scripts/test_demo_fleet.py
"""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest

import demo_fleet
import demo_fleet_art

ROOT = Path(__file__).resolve().parent


class DemoFleetTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        for key in [k for k in os.environ if k.startswith("GIT_")]:
            del os.environ[key]
        cls.base = Path(tempfile.mkdtemp(prefix="c7-fleet-test-", dir="/private/tmp"))
        cls.support, cls.home = cls.base / "support", cls.base / "home"
        cls.support.mkdir()
        cls.home.mkdir()
        cls.info = demo_fleet.seed(cls.base / "fleet", cls.support, cls.home)

    @classmethod
    def tearDownClass(cls):
        pid = cls.support / "demo_fleet_sleeper.pid"
        if pid.exists():
            try:
                os.kill(int(pid.read_text()), 15)
            except OSError:
                pass
        for p in cls.base.rglob("*"):
            try:
                p.chmod(0o700)
            except OSError:
                pass
        shutil.rmtree(cls.base, ignore_errors=True)

    def test_ten_projects_in_three_groups_each_with_an_icon(self):
        self.assertEqual(len(list((self.support / "projects").glob("*.toml"))), 10)
        self.assertEqual(len(list((self.support / "groups").glob("*.toml"))), 3)
        self.assertEqual(len(list((self.support / "icons").glob("*.png"))), 10)

    def test_failing_check_is_the_real_result(self):
        report = json.loads((self.support / "check_state.json").read_text())["reports"]["Lighthouse Metrics"]
        self.assertEqual(report["exit_code"], 1)
        self.assertFalse(all(r["ok"] for r in report["results"]))
        self.assertTrue(any(r["ok"] for r in report["results"]))  # the check can pass too

    def test_live_states_present(self):
        agents = json.loads((self.support / "agents.json").read_text())
        phases = sorted(r["phase"] for r in agents["runs"])
        self.assertEqual(phases.count("executing"), 5)
        self.assertEqual(phases.count("queued"), 1)
        self.assertTrue((self.support / "approvals" / "appr-h1.json").exists())

    def _cli(self, *args):
        env = {"PATH": os.defpath + ":/opt/homebrew/bin", "HOME": str(self.home), "COMMANDEM_HOME": str(self.support),
               "COMMANDEM_SUPPORT_DIR": str(self.support), "COMMANDEM_TEMP_ATTENTION": "1"}
        cli = shutil.which("commandem") or os.path.expanduser("~/go/bin/commandem")
        done = subprocess.run([cli, *args], env=env, capture_output=True, text=True)
        self.assertEqual(done.returncode, 0, done.stderr)
        return json.loads(done.stdout)

    def test_bridge_has_running_work_and_attention(self):
        agents = json.loads((self.support / "agents.json").read_text())
        self.assertGreaterEqual(sum(r["phase"] == "executing" for r in agents["runs"]), 2)
        kinds = {item.get("kind") for item in self._cli("inbox", "--next", "--json", "--no-prs").get("items", [])}
        self.assertGreaterEqual(len(kinds - {None}), 3, kinds)

    def test_bridge_has_one_open_squadron_with_mixed_members(self):
        squadrons = [q for q in self._cli("squadron", "ls", "--json", "--brief")["squadrons"] if not q.get("standing")]
        self.assertEqual(len(squadrons), 1, "the Bridge squadron section would be empty")
        members = squadrons[0]["members"]
        self.assertIn(len(members), (4, 5))
        statuses = {m["status"] for m in members}
        self.assertTrue({"running", "waiting_build_slot", "done"} <= statuses, statuses)

    def test_admirals_guard_is_one_open_standing_squadron(self):
        squadrons = self._cli("squadron", "ls", "--json", "--brief")["squadrons"]
        standing = [q for q in squadrons if q.get("standing")]
        self.assertEqual(len(standing), 1, "the Admiral's Guard is not seeded")
        members = standing[0]["members"]
        self.assertEqual(len(members), 5)
        self.assertEqual(sorted(m.get("duty") or "active" for m in members), ["active", "active", "parked", "standby", "standby"])
        by_agent = {}
        for m in members:
            by_agent.setdefault(m["agent"], []).append(m)
        self.assertEqual(set(by_agent), {"claude", "codex", "antigravity", "grok"})
        self.assertEqual(by_agent["antigravity"][0].get("duty"), "standby")
        self.assertEqual(by_agent["grok"][0].get("duty"), "standby")
        parked = [m for m in members if m.get("duty") == "parked"]
        self.assertTrue(parked[0].get("duty_reason"))
        claimed = [t for t in standing[0].get("planned_tasks", []) if t.get("claimed_by")]
        self.assertGreaterEqual(len(claimed), 2, standing[0].get("planned_tasks"))

    def test_admiral_reads_online_with_a_four_lane_transcript(self):
        status = self._cli("admiral", "status", "--json")["admiral"]
        self.assertEqual(status["state"], "watching", "the Admiral panel would read Offline")
        session = json.loads((self.support / "demo_fleet" / "admiral_session.json").read_text())
        lines = [json.loads(x) for x in Path(session["transcript"]).read_text().splitlines()]
        text = " ".join(
            c.get("text", "") for m in lines for c in (m["message"]["content"] if isinstance(m["message"]["content"], list)
                                                       else [{"text": m["message"]["content"]}]))
        for lane in ("Claude", "Codex", "Antigravity", "Grok"):
            self.assertIn(lane, text)
        self.assertNotIn("Gemini", text)
        self.assertNotIn("\u2014", text)
        self.assertGreaterEqual(len(lines), 4)

    def test_a_grok_lane_is_running(self):
        agents = json.loads((self.support / "agents.json").read_text())
        grok = [r for r in agents["runs"] if r["agent"] == "grok"]
        self.assertEqual(len(grok), 1)
        self.assertEqual(grok[0]["phase"], "executing")
        members = [m for q in self._cli("squadron", "ls", "--json", "--brief")["squadrons"] for m in q["members"]]
        self.assertIn("grok", {m["agent"] for m in members})

    def test_one_open_owner_decision_with_options(self):
        steps = self._cli("admiral", "steps", "--json")["admiral_steps"]
        rows = steps.get("steps") or steps.get("queue") or []
        self.assertEqual(len(rows), 1, steps)
        self.assertEqual(rows[0]["kind"], "decision")
        self.assertGreaterEqual(len(rows[0]["options"]), 2)

    def test_nothing_real_in_any_fixture(self):
        banned = (os.path.expanduser("~"), "@gmail", ".edu")
        for path in list(self.support.rglob("*.json")) + list(self.support.rglob("*.toml")):
            text = path.read_text(errors="ignore")
            for word in banned:
                self.assertNotIn(word.lower(), text.lower(), f"{word} in {path.name}")

    def test_art_is_deterministic(self):
        a = demo_fleet_art.render("indigo", "ring")
        self.assertEqual(a, demo_fleet_art.render("indigo", "ring"))
        self.assertNotEqual(a, demo_fleet_art.render("indigo", "diamond"))
        for name in demo_fleet_art.ICONS:
            self.assertTrue((ROOT / "fixtures/demo_fleet" / (name.replace(" ", "-").lower() + ".png")).exists())


if __name__ == "__main__":
    unittest.main()
