"""Build-number floor and minimum-macOS agreement (Mission 1150).

COMMANDEM_RELEASE_VERSION_SCRIPT lets a red control point the same assertions
at an older copy of scripts/release-version.sh.
"""
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
SCRIPT = Path(os.environ.get("COMMANDEM_RELEASE_VERSION_SCRIPT", ROOT / "scripts/release-version.sh"))
PRIVATE_COUNT_NOW = 7800  # a little above the private repo's count at the 2026-11-24 audit (7,706)


def git(repo, *args):
    env = dict(os.environ, GIT_AUTHOR_NAME="t", GIT_AUTHOR_EMAIL="t@users.noreply.github.com",
               GIT_COMMITTER_NAME="t", GIT_COMMITTER_EMAIL="t@users.noreply.github.com")
    return subprocess.run(["git", "-C", str(repo), *args], check=True, capture_output=True,
                          text=True, env=env).stdout.strip()


class BuildNumberFloorTests(unittest.TestCase):
    def repo(self, tmp, marker):
        repo = Path(tmp)
        git(repo, "init", "-q", "-b", "main")
        (repo / "scripts").mkdir()
        (repo / "release").mkdir()
        shutil.copy(SCRIPT, repo / "scripts/release-version.sh")
        shutil.copy(ROOT / "release/version.env", repo / "release/version.env")
        if marker:
            (repo / "release/public-export.marker").write_text("x\n")
        git(repo, "add", "-A")
        git(repo, "commit", "-q", "-m", "export")
        return repo

    def build(self, repo):
        return int(subprocess.run(["bash", str(repo / "scripts/release-version.sh"), "--build"],
                                  check=True, capture_output=True, text=True).stdout)

    def test_fresh_public_export_sorts_above_private_history(self):
        with tempfile.TemporaryDirectory() as tmp:
            n = self.build(self.repo(tmp, marker=True))
        self.assertGreater(n, PRIVATE_COUNT_NOW)

    def test_private_history_keeps_plain_commit_count(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = self.repo(tmp, marker=False)
            self.assertEqual(self.build(repo), 1)

    def test_export_marker_is_added_by_release_public(self):
        self.assertIn("release/public-export.marker", (ROOT / "scripts/release_public.py").read_text())


class BuildNumberBaseHeadroomTests(unittest.TestCase):
    MARGIN = 500

    def base(self):
        text = Path(os.environ.get("COMMANDEM_VERSION_ENV", ROOT / "release/version.env")).read_text()
        return int(re.search(r"^BUILD_NUMBER_BASE=(\d+)$", text, re.M).group(1))

    def test_base_is_at_least_10000(self):
        self.assertGreaterEqual(self.base(), 10000)

    def test_base_keeps_the_margin_over_a_private_count_of_9500(self):
        # Deterministic form of the guard below (Mission m-a7a462a7): the private
        # count reached ~9,470 on 2026-12-04 growing 100-200 a day, so a base of
        # 10,000 left no margin. At a simulated 9,500 the base must still clear
        # the margin; a base lowered or left at 10,000 fails here.
        self.assertGreater(self.base() - 9500, self.MARGIN)

    def test_base_has_at_least_5000_commits_of_headroom(self):
        if (ROOT / "release/public-export.marker").exists():
            self.skipTest("public export tree")
        if git(ROOT, "rev-parse", "--is-shallow-repository") != "false":
            self.skipTest("shallow clone: the commit count is not trustworthy")
        count = int(git(ROOT, "rev-list", "--count", "HEAD"))
        self.assertGreaterEqual(self.base() - count, 5000,
                                "BUILD_NUMBER_BASE %d is within 5000 of the private count %d (about a month of "
                                "commits): raise it, never lower it" % (self.base(), count))

    def test_base_orders_above_every_published_build(self):
        # Sparkle orders by build number: the first public build is base + 1 and
        # must exceed every build already in the appcast feed. The feed has no
        # items yet (a skeleton), so this is a guard for when it does.
        feed = (ROOT / "release/downloads-repo/appcast.xml").read_text()
        published = [int(n) for n in re.findall(r"<sparkle:version>(\d+)</sparkle:version>", feed)]
        published += [int(n) for n in re.findall(r'sparkle:version="(\d+)"', feed)]
        for build in published:
            self.assertGreater(self.base() + 1, build)

    def test_private_commit_count_is_not_within_500_of_the_base(self):
        # In the private repo only: the export has a one-commit history and the marker.
        if (ROOT / "release/public-export.marker").exists():
            self.skipTest("public export tree")
        shallow = git(ROOT, "rev-parse", "--is-shallow-repository")
        if shallow != "false":
            self.skipTest("shallow clone: the commit count is not trustworthy")
        count = int(git(ROOT, "rev-list", "--count", "HEAD"))
        base = self.base()
        self.assertGreater(abs(base - count), self.MARGIN,
                           "private commit count %d is within %d of BUILD_NUMBER_BASE %d: raise the base "
                           "(never lower it) before the two histories can collide or reorder in Sparkle"
                           % (count, self.MARGIN, base))


class MinimumMacOSTests(unittest.TestCase):
    def test_info_plist_matches_package_swift(self):
        pkg = re.search(r"\.macOS\(\.v(\d+)\)", (ROOT / "menubar/Package.swift").read_text())
        plist = re.search(r"<key>LSMinimumSystemVersion</key>\s*<string>(\d+)\.0</string>",
                          (ROOT / "menubar/Resources/Info.plist").read_text())
        self.assertTrue(pkg and plist)
        self.assertEqual(plist.group(1), pkg.group(1))
        self.assertIn(f"macOS {pkg.group(1)} or later", (ROOT / "README.md").read_text())


class SetDateTests(unittest.TestCase):
    """--set-date stamps the CHANGELOG heading of the current version."""

    def repo(self, tmp, heading="## [1.0.0-beta.1] - Unreleased (draft, 2026-11-19)"):
        repo = Path(tmp)
        (repo / "scripts").mkdir()
        (repo / "release").mkdir()
        shutil.copy(SCRIPT, repo / "scripts/release-version.sh")
        (repo / "release/version.env").write_text("MARKETING_VERSION=1.0.0-beta.1\nBUILD_NUMBER_BASE=8000\n")
        (repo / "CHANGELOG.md").write_text("# Changelog\n\n%s\n\nbody\n\n## [1.1.0] - 2026-10-01\n" % heading)
        return repo

    def run_script(self, repo, *args):
        return subprocess.run(["bash", str(repo / "scripts/release-version.sh"), *args],
                              capture_output=True, text=True)

    def test_set_date_rewrites_only_the_current_heading(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = self.repo(tmp)
            p = self.run_script(repo, "--set-date", "2026-11-27")
            self.assertEqual(p.returncode, 0, p.stderr)
            text = (repo / "CHANGELOG.md").read_text()
            self.assertIn("## [1.0.0-beta.1] - 2026-11-27\n", text)
            self.assertNotIn("Unreleased", text)
            self.assertIn("## [1.1.0] - 2026-10-01", text)
            # idempotent
            self.assertEqual(self.run_script(repo, "--set-date", "2026-11-27").returncode, 0)

    def test_set_date_rejects_bad_dates_and_missing_heading(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = self.repo(tmp)
            before = (repo / "CHANGELOG.md").read_text()
            for bad in ("2026-13-40", "tomorrow", "2026-1-5"):
                self.assertNotEqual(self.run_script(repo, "--set-date", bad).returncode, 0, bad)
            self.assertNotEqual(self.run_script(repo, "--set-date").returncode, 0)
            self.assertEqual((repo / "CHANGELOG.md").read_text(), before)
        with tempfile.TemporaryDirectory() as tmp:
            repo = self.repo(tmp, heading="## [9.9.9] - Unreleased")
            p = self.run_script(repo, "--set-date", "2026-11-27")
            self.assertNotEqual(p.returncode, 0)
            self.assertIn("1.0.0-beta.1", p.stderr)

    def test_default_print_is_unchanged(self):
        with tempfile.TemporaryDirectory() as tmp:
            repo = self.repo(tmp)
            self.assertEqual(self.run_script(repo, "--version").stdout, "1.0.0-beta.1\n")


class GateWiringTests(unittest.TestCase):
    """The release script tests must be reachable from a gate (runbook gap 14)."""
    TESTS = ("test_package_app.py", "test_verify_package.py", "test_release_version.py",
             "test_beta_package_feed.py", "test_release_public.py")

    def test_release_script_test_target_runs_every_script_test_and_ci_local_runs_it(self):
        mk = Path(os.environ.get("COMMANDEM_MAKEFILE", ROOT / "Makefile")).read_text()
        body = re.search(r"^release-script-test:\n((?:\t.*\n)+)", mk, re.M)
        self.assertIsNotNone(body, "no release-script-test target")
        for name in self.TESTS:
            self.assertIn("scripts/" + name, body.group(1))
        ci = re.search(r"^ci-local:(.*)$", mk, re.M)
        self.assertIn("release-script-test", ci.group(1).split())


if __name__ == "__main__":
    unittest.main()
