#!/usr/bin/env python3
"""Disposable hook fixtures only: no real Git merge, install, or user state.

Both allow and deny cases must reach the fake window command. Installation
must fail on an unrelated hook and preserve its bytes. A no-op backstop is
the planted-bug control: it must fail the held-window assertion.
"""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SOURCE = Path(__file__).resolve().parent


class MergeGuardTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name)
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.hooks = self.root / "hooks"
        self.hooks.mkdir()
        (self.root / "home").mkdir()
        self.env = {
            "PATH": f"{self.bin}:/usr/bin:/bin",
            "HOME": str(self.root / "home"),
            "COMMANDEM_HOME": str(self.root / "support"),
            "FIXTURE": str(self.root),
        }
        self.shim("git", '''case "$*" in
"rev-parse --git-path hooks") printf '%s/hooks\\n' "$FIXTURE";;
"rev-parse --absolute-git-dir"|"rev-parse --path-format=absolute --git-common-dir") printf '%s/hooks\\n' "$FIXTURE";;
*) exit 97;;
esac
''')
        self.shim("commandem", '''printf '%s\\n' "$*" >> "$FIXTURE/calls"
[ "$*" = "window check" ] || exit 98
[ "${HELD:-0}" = 0 ] || { echo 'window held by fixture: gate running' >&2; exit 1; }
''')

    def shim(self, name, body):
        path = self.bin / name
        path.write_text("#!/bin/sh\n" + body)
        path.chmod(0o700)

    def run_script(self, path, **env):
        return subprocess.run(["/bin/bash", str(path)], cwd=self.root,
                              env={**self.env, **env}, text=True,
                              capture_output=True, timeout=10)

    def test_open_and_held_reach_window(self):
        hook = SOURCE / "primary-write-window.sh"
        self.assertEqual(self.run_script(hook).returncode, 0)
        held = self.run_script(hook, HELD="1")
        self.assertNotEqual(held.returncode, 0)
        self.assertIn("gate running", held.stderr)
        self.assertEqual((self.root / "calls").read_text().splitlines(),
                         ["window check", "window check"])

    def test_noop_mutant_is_detected(self):
        mutant = self.root / "noop"
        mutant.write_text("exit 0\n")
        with self.assertRaises(AssertionError):
            self.assertNotEqual(self.run_script(mutant, HELD="1").returncode, 0)

    def test_install_refuses_and_preserves_unrelated_hook(self):
        target = self.hooks / "pre-merge-commit"
        original = b"#!/bin/sh\n# unrelated owner hook\nexit 0\n"
        target.write_bytes(original)
        result = self.run_script(SOURCE / "install-merge-guard.sh")
        self.assertNotEqual(result.returncode, 0)
        self.assertIn("NOT installed", result.stderr)
        self.assertEqual(target.read_bytes(), original)

    def test_fixture_install_is_executable_and_idempotent(self):
        for _ in range(2):
            result = self.run_script(SOURCE / "install-merge-guard.sh")
            self.assertEqual(result.returncode, 0, result.stderr)
        target = self.hooks / "pre-merge-commit"
        self.assertEqual(target.read_bytes(), (SOURCE / "primary-write-window.sh").read_bytes())
        self.assertTrue(target.stat().st_mode & 0o111)

    def test_install_preserves_symlink(self):
        original = self.root / "original"
        original.write_text("original\n")
        (self.hooks / "pre-merge-commit").symlink_to(original)
        self.assertNotEqual(self.run_script(SOURCE / "install-merge-guard.sh").returncode, 0)
        self.assertEqual(original.read_text(), "original\n")


if __name__ == "__main__":
    unittest.main()
