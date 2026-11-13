"""Focused, offline checks for the owned Harbor workspace generator."""
import argparse
import datetime as dt
import importlib.util
import json
import os
from pathlib import Path
import shutil
import shlex
import subprocess
import sys
import tempfile
import tomllib
import unittest


SPEC = importlib.util.spec_from_file_location("demo_workspace", Path(__file__).with_name("demo_workspace.py"))
demo = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(demo)


class DemoWorkspaceTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.temp = tempfile.TemporaryDirectory()
        cls.base = Path(cls.temp.name).resolve()
        cls.root = cls.base / "first"
        cls.day = dt.date(2026, 11, 10)
        cls.marker = demo.seed_workspace(cls.root, cls.day, environment={})

    @classmethod
    def tearDownClass(cls):
        cls.temp.cleanup()

    def git(self, repo, *args):
        env = {"PATH": os.defpath, "HOME": str(self.base), "GIT_CONFIG_NOSYSTEM": "1",
               "GIT_CONFIG_GLOBAL": os.devnull, "GIT_CONFIG_SYSTEM": os.devnull,
               "GIT_OPTIONAL_LOCKS": "0", "LC_ALL": "C"}
        return subprocess.run([shutil.which("git", path=os.defpath), *args], cwd=repo, env=env,
                              check=True, capture_output=True, text=True, timeout=15).stdout.strip()

    def test_sidebar_history_is_short_varied_and_describes_the_fixture(self):
        subjects = {}
        for record in self.marker["projects"]:
            repo = self.root / "projects" / record["slug"]
            subject = self.git(repo, "log", "-1", "--format=%s")
            subjects[record["slug"]] = subject
            self.assertLessEqual(len(subject), 20, "Leave room for the sidebar's age and committed prefix")
            self.assertTrue(subject.isascii())
        self.assertEqual(subjects, {
            "harbor-desk": "test: overdue loans", "harbor-api": "test: capacity",
            "harbor-pocket": "test: pending notes", "harbor-guide": "test: checklist",
            "harbor-ops": "test: expiry"})
        self.assertEqual(len(set(subjects.values())), 5)

    def test_schema_references_and_week_are_canonical(self):
        root = self.root
        marker = json.loads((root / ".commandem-demo-workspace.json").read_text())
        self.assertEqual(marker["schema_version"], 1)
        self.assertEqual(marker["purpose"], "seeded-demo-workspace")
        self.assertEqual(marker["date"], "2026-11-10")
        self.assertEqual(marker["counts"], {"projects": 5, "campaigns": 5, "missions": 20,
                                           "tasks": 60, "commits": 15, "dirty_repositories": 1,
                                           "week_commitments": 3})
        registrations = list((root / "state/projects").glob("*.toml"))
        self.assertEqual(len(registrations), 5)
        missions, ids, dependencies = {}, [], []
        for registration in registrations:
            reg = tomllib.loads(registration.read_text())
            project = Path(reg["working_dir"])
            self.assertEqual(registration.read_text(),
                             f'name = {json.dumps(reg["name"])}\nworking_dir = {json.dumps(str(project))}\nforge = "none"\n')
            self.assertEqual(project.parent, root / "projects")
            manifest = tomllib.loads((project / "commandem.toml").read_text())
            self.assertNotIn("working_dir", manifest)
            self.assertEqual(manifest["name"], reg["name"])
            self.assertEqual(manifest["forge"], "none")
            self.assertNotIn("agent", manifest)
            self.assertNotIn("check_command", manifest)
            self.assertNotIn("process_pattern", manifest)
            self.assertEqual(len(manifest["campaign"]), 1)
            campaign = manifest["campaign"][0]
            self.assertEqual(campaign["theater"], "Harbor public launch")
            ids.append(campaign["id"])
            self.assertEqual([m["status"] for m in manifest["mission"]], ["done", "now", "next", "later"])
            for mission in manifest["mission"]:
                self.assertEqual(mission["campaign"], campaign["title"])
                self.assertEqual(len(mission["task"]), 3)
                ids.append(mission["id"])
                missions[reg["name"] + "@" + mission["id"]] = mission
                dependencies.extend(mission.get("depends_on", []))
                for task in mission["task"]:
                    ids.append(task["id"])
                    self.assertIn(task.get("state", ""), ["", "ask", "skip"])
        self.assertEqual(len(ids), len(set(ids)))
        for identity in ids:
            self.assertRegex(identity, r"^[cmt]-[0-9a-f]{8}$")
        self.assertGreaterEqual(len(dependencies), 4)
        self.assertTrue(all(ref in missions for ref in dependencies))
        group = tomllib.loads((root / "state/groups/harbor.toml").read_text())
        self.assertEqual(set(group["members"]), {ref.split("@")[0] for ref in missions})
        self.assertNotIn("roadmap_source", group)
        week = json.loads((root / "state/weeks/2026-W46.json").read_text())
        self.assertEqual(week["schema_version"], 1)
        self.assertEqual(week["week"], "2026-W46")
        self.assertEqual(len(week["committed"]), 3)
        for item in week["committed"]:
            self.assertEqual(item["title"], missions[item["ref"]]["title"])
            self.assertEqual(item["project"], item["ref"].split("@")[0])

    def test_git_history_is_private_local_and_dirty_once(self):
        dirty = []
        for repo in (self.root / "projects").iterdir():
            self.assertEqual(self.git(repo, "rev-list", "--count", "HEAD"), "3")
            self.assertEqual(self.git(repo, "remote"), "")
            authors = self.git(repo, "log", "--format=%an <%ae>|%cn <%ce>").splitlines()
            self.assertEqual(authors, ["Commandem Demo <demo@users.noreply.github.com>|Commandem Demo <demo@users.noreply.github.com>"] * 3)
            dates = self.git(repo, "log", "--format=%aI|%cI").splitlines()
            for line in dates:
                for value in line.split("|"):
                    parsed = dt.datetime.fromisoformat(value)
                    self.assertEqual(parsed.date(), self.day)
                    self.assertEqual(parsed.utcoffset(), dt.timedelta(0))
            status = self.git(repo, "status", "--porcelain")
            if status:
                dirty.append((repo.name, status))
        self.assertEqual(dirty, [("harbor-desk", "M harbor.py")])

    def test_reproducibility_including_commits(self):
        second = self.base / "second"
        hostile = self.base / "untrusted-home"
        hostile.mkdir()
        hooks = hostile / "hooks"
        hooks.mkdir()
        template = hostile / "template"
        template.mkdir()
        (template / "INHERITED_TEMPLATE").write_text("must not be copied")
        canary = hostile / "hook-fired"
        hook = hooks / "pre-commit"
        hook.write_text("#!/bin/sh\n: > " + shlex.quote(str(canary)) + "\nexit 1\n")
        hook.chmod(0o700)
        (hostile / ".gitconfig").write_text(
            '[core]\n hooksPath = ' + json.dumps(str(hooks)) + '\n[init]\n templateDir = ' + json.dumps(str(template)) + '\n')
        demo.seed_workspace(second, self.day, environment={"HOME": str(hostile), "XDG_CONFIG_HOME": str(hostile)})
        self.assertFalse(canary.exists())
        for repo in (self.root / "projects").iterdir():
            other = second / "projects" / repo.name
            self.assertFalse((other / ".git/INHERITED_TEMPLATE").exists())
            self.assertEqual(self.git(repo, "log", "--format=%H"), self.git(other, "log", "--format=%H"))
            for name in ["commandem.toml", "harbor.py", "checks.py", "README.md"]:
                self.assertEqual((repo / name).read_bytes(), (other / name).read_bytes())
        self.assertEqual((self.root / ".commandem-demo-workspace.json").read_bytes(),
                         (second / ".commandem-demo-workspace.json").read_bytes())

    def test_actual_generated_stdlib_checks(self):
        for repo in (self.root / "projects").iterdir():
            completed = subprocess.run([sys.executable, "-I", str(repo / "checks.py")], cwd=repo,
                                       env={"PATH": os.defpath, "HOME": str(self.root / "home")},
                                       text=True, capture_output=True, timeout=15)
            self.assertEqual(completed.returncode, 0, completed.stderr)
            self.assertIn("Ran 2 tests", completed.stderr)

    def test_root_refusals_and_inherited_git_environment(self):
        occupied = self.base / "occupied"
        occupied.mkdir()
        sentinel = occupied / "keep"
        sentinel.write_text("untouched")
        candidates = [occupied, self.root, Path("relative-demo"), self.base / "missing" / "demo"]
        link = self.base / "parent-link"
        link.symlink_to(self.base, target_is_directory=True)
        candidates += [link / "escape", self.base / ".." / "noncanonical"]
        candidates += [str(self.base) + "/./noncanonical"]
        dangling = self.base / "dangling-root"
        dangling.symlink_to(self.base / "absent-target")
        file_parent = self.base / "file-parent"
        file_parent.write_text("keep")
        candidates += [dangling, file_parent, file_parent / "child"]
        for root in candidates:
            with self.subTest(root=root), self.assertRaises(demo.SeedError):
                demo.seed_workspace(root, self.day, environment={})
        empty = self.base / "empty"
        empty.mkdir()
        with self.assertRaises(demo.SeedError):
            demo.seed_workspace(empty, self.day, environment={})
        for key in ["GIT_DIR", "GIT_CONFIG_COUNT", "GIT_TEMPLATE_DIR", "GIT_CONFIG_GLOBAL"]:
            refused = self.base / ("refused-" + key)
            with self.subTest(key=key), self.assertRaises(demo.SeedError):
                demo.seed_workspace(refused, self.day, environment={key: "/untrusted"})
            self.assertFalse(refused.exists())
        self.assertEqual(sentinel.read_text(), "untouched")
        self.assertFalse((self.base / "escape").exists())
        for value in ["20261110", "2026-W46-2", "2026-02-30"]:
            with self.subTest(date=value), self.assertRaises(argparse.ArgumentTypeError):
                demo.calendar_date(value)

    def test_private_modes_empty_providers_and_honest_provenance(self):
        self.assertEqual((self.root / "state/agents.runner.stop").read_bytes(), b"stop\n")
        for provider in ["claude", "codex", "gemini"]:
            self.assertEqual(list((self.root / "providers" / provider).iterdir()), [])
        self.assertEqual(list((self.root / "home").iterdir()), [])
        for name in ["receipts.jsonl", "agents.json", "usage.json", "settings.toml"]:
            self.assertFalse((self.root / "state" / name).exists())
        marker = self.marker
        self.assertIn("synthetic", marker["classification"])
        self.assertEqual(marker["verified_outcomes"], [])
        self.assertIn("not verified", (self.root / "README.md").read_text())
        for path in self.root.rglob("*"):
            self.assertEqual(path.stat().st_mode & 0o777, 0o700 if path.is_dir() else 0o600)
        self.assertEqual(self.root.stat().st_mode & 0o777, 0o700)


if __name__ == "__main__":
    unittest.main()
