#!/usr/bin/env python3
"""DCO sign-off hook, run against a temp message file in a throwaway repo.

Disposable fixtures only: private HOME, a repo-local identity, no real repo.
"""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

HOOK = Path(__file__).resolve().parent / "prepare-commit-msg"
SIGN = "Signed-off-by: Test Person <test@users.noreply.github.com>"


class SignOffTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        (self.root / "home").mkdir()
        self.env = {"PATH": "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin",
                    "HOME": str(self.root / "home"),
                    "GIT_CONFIG_NOSYSTEM": "1"}
        self.repo = self.root / "repo"
        self.repo.mkdir()
        self.git("init", "-q")
        self.git("config", "user.name", "Test Person")
        self.git("config", "user.email", "test@users.noreply.github.com")
        self.msg = self.root / "MSG"

    def git(self, *args):
        subprocess.run(["git", *args], cwd=self.repo, env=self.env, check=True)

    def run_hook(self, text, source=None):
        self.msg.write_text(text)
        args = ["bash", str(HOOK), str(self.msg)] + ([source] if source else [])
        r = subprocess.run(args, cwd=self.repo, env=self.env,
                           capture_output=True, text=True)
        self.assertEqual(r.returncode, 0, r.stderr)
        return self.msg.read_text()

    def test_appends_once(self):
        out = self.run_hook("feat(x): y\n\nbody\n")
        self.assertEqual(out.count(SIGN), 1)
        self.assertTrue(out.rstrip().endswith(SIGN))

    def test_no_duplicate_on_second_run(self):
        once = self.run_hook("feat(x): y\n\nbody\n")
        twice = self.run_hook(once)
        self.assertEqual(once, twice)
        self.assertEqual(twice.count(SIGN), 1)

    def test_joins_existing_trailer_block(self):
        out = self.run_hook("feat(x): y\n\nbody\n\nMission: m-625f8d30\n")
        self.assertIn("Mission: m-625f8d30\n" + SIGN, out)
        self.assertEqual(out.count("\n\n"), 2)  # no new blank-line block

    def test_subject_only_gets_blank_line(self):
        out = self.run_hook("feat(x): y\n")
        self.assertEqual(out, "feat(x): y\n\n" + SIGN + "\n")

    def test_no_coauthor_and_comments_kept(self):
        out = self.run_hook("feat(x): y\n\n# Please enter\n")
        self.assertNotIn("Co-Authored-By", out)
        self.assertIn("# Please enter", out)

    def test_merge_source_untouched(self):
        self.assertEqual(self.run_hook("Merge branch 'a'\n", "merge"),
                         "Merge branch 'a'\n")

    def test_squash_source_untouched(self):
        self.assertEqual(self.run_hook("Squashed\n", "squash"), "Squashed\n")


if __name__ == "__main__":
    unittest.main()
