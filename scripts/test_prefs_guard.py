#!/usr/bin/env python3
"""The preference guard reports; it must never write a defaults domain.

Uses throwaway decoy domains (commandem.test.prefs-guard.<uuid>), never a real
com.scarcrux.commandem.* or CommandemMenuBar domain.
"""
import os
import subprocess
import sys
import tempfile
import unittest
import uuid

GUARD = os.path.join(os.path.dirname(os.path.abspath(__file__)), "prefs_guard.py")


def defaults(*args):
    return subprocess.run(["defaults", *args], capture_output=True, text=True)


class GuardNeverWrites(unittest.TestCase):
    def setUp(self):
        self.decoy = "commandem.test.prefs-guard." + uuid.uuid4().hex
        self.live = "commandem.test.prefs-guard-live." + uuid.uuid4().hex
        for d in (self.decoy, self.live):
            defaults("write", d, "key", "before")
        self.tmp = tempfile.mkdtemp()

    def tearDown(self):
        for d in (self.decoy, self.live):
            defaults("delete", d)

    def run_guard(self, mode):
        env = dict(os.environ, COMMANDEM_PREFS_GUARD_DOMAINS=f"{self.decoy},{self.live}",
                   COMMANDEM_PREFS_GUARD_LIVE_DOMAIN=self.live)
        return subprocess.run([sys.executable, "-I", GUARD, mode, self.tmp],
                              capture_output=True, text=True, env=env)

    def value(self, domain):
        return defaults("read", domain, "key").stdout.strip()

    def test_changed_domain_is_reported_not_restored(self):
        self.assertEqual(self.run_guard("begin").returncode, 0)
        defaults("write", self.decoy, "key", "after")
        defaults("write", self.live, "key", "after")
        r = self.run_guard("verify")
        self.assertEqual(self.value(self.decoy), "after", "guard wrote the decoy domain back")
        self.assertEqual(self.value(self.live), "after", "guard wrote the live-style domain back")
        self.assertIn("CHANGED", r.stdout)
        self.assertEqual(r.returncode, 1, "a changed harness domain must still fail the run")
        self.assertNotIn("pre-run state", r.stdout)

    def test_live_domain_alone_changing_does_not_fail(self):
        self.run_guard("begin")
        defaults("write", self.live, "key", "after")
        r = self.run_guard("verify")
        self.assertEqual(self.value(self.live), "after")
        self.assertEqual(r.returncode, 0, r.stdout + r.stderr)

    def test_unchanged_passes(self):
        self.run_guard("begin")
        self.assertEqual(self.run_guard("verify").returncode, 0)


if __name__ == "__main__":
    unittest.main()
