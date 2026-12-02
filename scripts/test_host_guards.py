#!/usr/bin/env python3
"""Host guards: whole-cohort Swift runs and the update-path test must refuse on the host.

Evidence (2026-12-02): a host `make swift-test-batch` left an xctest process presented as
"Commandem" frontmost on the owner's desktop, and `make update-path-test` launched its
throwaway app on the host. Owner directive 2026-11-28: nothing that can take focus runs on
the owner's desktop. These tests only use `make -n` (nothing executes) and a bogus --app path.

Run: python3 scripts/test_host_guards.py
"""
import os
import subprocess
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
OVERRIDE = "COMMANDEM_ALLOW_HOST_SWIFT_BATCH"
WHOLE_COHORT = ["swift-test-batch", "swift-test-full", "swift-test-full-awake", "menubar-test"]


def make_n(target, **env):
    e = {k: v for k, v in os.environ.items() if k not in ("COMMANDEM_IN_VM", OVERRIDE)}
    e.update(env)
    return subprocess.run(["make", "-n", target], cwd=ROOT, env=e, text=True, capture_output=True)


class WholeCohortGuard(unittest.TestCase):
    def test_host_refuses_each_whole_cohort_target(self):
        for t in WHOLE_COHORT:
            with self.subTest(target=t):
                r = make_n(t)
                self.assertNotEqual(r.returncode, 0, f"{t} must refuse on the host:\n{r.stdout[-300:]}")
                self.assertIn("make swift-test-batch-vm", r.stderr)

    def test_guest_is_allowed(self):
        for t in WHOLE_COHORT:
            with self.subTest(target=t):
                r = make_n(t, COMMANDEM_IN_VM="1")
                self.assertEqual(r.returncode, 0, r.stderr)

    def test_documented_override_is_allowed(self):
        r = make_n("swift-test-batch", **{OVERRIDE: "1"})
        self.assertEqual(r.returncode, 0, r.stderr)

    def test_override_must_be_exactly_one(self):
        r = make_n("swift-test-batch", **{OVERRIDE: "yes"})
        self.assertNotEqual(r.returncode, 0)

    def test_focused_targets_still_work_on_the_host(self):
        for t in ("snapshots", "swift-test-batch-vm"):
            with self.subTest(target=t):
                r = make_n(t)
                self.assertEqual(r.returncode, 0, r.stderr)


class UpdatePathGuard(unittest.TestCase):
    def test_make_target_refuses_on_host_and_names_vm_variant(self):
        r = make_n("update-path-test")
        self.assertNotEqual(r.returncode, 0, r.stdout[-300:])
        self.assertIn("make update-path-test-vm", r.stderr)

    def test_script_refuses_on_host_before_touching_anything(self):
        e = {k: v for k, v in os.environ.items() if k not in ("COMMANDEM_IN_VM", OVERRIDE)}
        r = subprocess.run([str(ROOT / "scripts/update-path-test.sh"), "--app", "/nonexistent.app"],
                           cwd=ROOT, env=e, text=True, capture_output=True)
        self.assertNotEqual(r.returncode, 0)
        self.assertIn("REFUSED", r.stderr)
        self.assertIn("update-path-test-vm", r.stderr)

    def test_vm_variant_is_wired_and_not_refused_on_host(self):
        r = make_n("update-path-test-vm")
        self.assertEqual(r.returncode, 0, r.stderr)
        self.assertIn("update-path-test-vm.sh", r.stdout)

    def test_guest_script_runs_only_in_vm(self):
        e = {k: v for k, v in os.environ.items() if k != "COMMANDEM_IN_VM"}
        r = subprocess.run(["bash", str(ROOT / "scripts/update-path-test-guest.sh")],
                           cwd=ROOT, env=e, text=True, capture_output=True)
        self.assertEqual(r.returncode, 64)


if __name__ == "__main__":
    unittest.main()
