#!/usr/bin/env python3
"""Fake-tool harness for scripts/git-hooks/menubar-build-worker.sh.

Mission m-b68983ca (2026-10-20 audit): the worker used to wait on raw
system load for up to 10 minutes before "building anyway" regardless, and
truncated its own log at the start of every iteration, destroying the
build-duration history the fix needs to accumulate. This exercises the
replacement behavior -- waiting only while an actual Swift/Xcode build
process is running, and an append-only, size-rotated log -- with a real
(throwaway) git repo and fake `pgrep` / `build.sh`, never a real Swift
build, never real Xcode/launchd/osascript side effects.

Run with system Python (`/usr/bin/python3`): mirrors
scripts/test_menubar_build_jobs.py's convention of copying/fixturing the
real script rather than mocking it away.
"""
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import time
import unittest

ROOT = Path(__file__).resolve().parents[1]
WORKER = ROOT / "scripts/git-hooks/menubar-build-worker.sh"

# Exits 0 by default (a build.sh "success"); records the nice level it ran
# at and the install env var it saw, so a test can assert both without a
# real Swift/SwiftPM invocation. $CM_WORKER_BUILD_EXIT lets a test force a
# failure without touching the fixture file.
FAKE_BUILD_SH = """#!/bin/sh
echo "fake build.sh invoked: $*"
ps -o nice= -p $$ | tr -d ' ' > "$CM_WORKER_ARM/nice_level.txt"
echo "${COMMANDEM_INSTALL_FROM_WORKTREE:-}" > "$CM_WORKER_ARM/install_env.txt"
printf '%s\\n' "${COMMANDEM_SWIFT_JOBS:-UNSET}" > "$CM_WORKER_ARM/swift_jobs.txt"
exit "${CM_WORKER_BUILD_EXIT:-0}"
"""

# Records every invocation (so a test can assert call COUNT, not just the
# final outcome) and answers from a state file the test flips, rather than
# ever inspecting real processes on the host running this suite.
FAKE_PGREP = """#!/bin/sh
echo "$*" >> "$CM_WORKER_ARM/pgrep.calls"
state="$(cat "$CM_WORKER_ARM/pgrep_running" 2>/dev/null || echo 0)"
[ "$state" = "1" ]
"""


@unittest.skipUnless(os.name == "posix" and Path("/bin/sh").is_file(),
                     "the worker script requires a POSIX shell")
class MenubarBuildWorkerTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory(prefix="cm-build-worker-")
        self.addCleanup(self.tmp.cleanup)
        self.arm = Path(self.tmp.name)
        self.root = self.arm / "repo"
        self.root.mkdir()
        self._git("init", "-q")
        self._git("config", "user.email", "test@example.com")
        self._git("config", "user.name", "Test")
        menubar = self.root / "menubar"
        menubar.mkdir()
        build_sh = menubar / "build.sh"
        build_sh.write_text(FAKE_BUILD_SH)
        build_sh.chmod(0o700)
        (self.root / "README.md").write_text("one\n")
        self._git("add", "-A")
        self._git("commit", "-q", "-m", "first")
        self.sha1 = self._git_out("rev-parse", "HEAD")
        (self.root / "README.md").write_text("two\n")
        self._git("add", "-A")
        self._git("commit", "-q", "-m", "second")
        self.sha2 = self._git_out("rev-parse", "HEAD")

        bindir = self.arm / "bin"
        bindir.mkdir()
        pgrep = bindir / "pgrep"
        pgrep.write_text(FAKE_PGREP)
        pgrep.chmod(0o700)

        self.hookstate = self.arm / "hookstate"
        self.hookstate.mkdir()
        self.lockdir = self.hookstate / "menubar-build.lock"
        self.pending = self.hookstate / "menubar-build.pending"
        self.log = self.hookstate / "menubar-build.log"
        self.rotated = self.hookstate / "menubar-build.log.1"
        self.shafile = self.hookstate / "last-installed-swift-sha"
        self.failed = self.hookstate / "menubar-build.failed"
        self.buildtree = self.hookstate / "build-tree"
        self.appfailed = self.arm / "appfailed"
        home = self.arm / "home"
        home.mkdir()

        self.env = {
            "PATH": str(bindir) + ":/usr/bin:/bin:/usr/sbin:/sbin",
            "HOME": str(home),
            "CM_WORKER_ARM": str(self.arm),
            "COMMANDEM_BUILD_WORKER_PGREP": str(pgrep),
            "LANG": "C", "LC_ALL": "C",
        }

    def _git(self, *args):
        subprocess.run(["git", "-C", str(self.root), *args], check=True,
                       stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

    def _git_out(self, *args):
        out = subprocess.run(["git", "-C", str(self.root), *args], check=True,
                             stdout=subprocess.PIPE)
        return out.stdout.decode().strip()

    def run_worker(self, sha, *, running=False, extra_env=None, timeout=20):
        self.pending.write_text(sha)
        (self.arm / "pgrep_running").write_text("1" if running else "0")
        env = dict(self.env)
        if extra_env:
            env.update(extra_env)
        # Source the unchanged worker with its ten normal positional arguments.
        # The worker prepends system PATH, so executable PATH stubs would not
        # prevent real service/notification calls. Shell functions do.
        launchctl_calls = self.arm / "launchctl.stub.calls"
        before_calls = launchctl_calls.read_text().splitlines() if launchctl_calls.exists() else []
        service_stubs = (
            'launchctl() { printf "%s\\n" "$*" >> "$CM_WORKER_ARM/launchctl.stub.calls"; return 0; }; '
            'osascript() { printf "%s\\n" "$*" >> "$CM_WORKER_ARM/osascript.stub.calls"; return 0; }; '
            'worker_source="$1"; shift; . "$worker_source"'
        )
        argv = ["/bin/sh", "-c", service_stubs, "worker-private-fixture", str(WORKER),
                str(self.root), str(self.lockdir), str(self.pending), str(self.log), str(self.shafile),
                str(self.failed), str(self.buildtree), str(self.appfailed),
                env["HOME"], "com.commandem.menubar-build-test"]
        start = time.monotonic()
        proc = subprocess.run(argv, env=env, cwd=str(self.root),
                              stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                              timeout=timeout)
        elapsed = time.monotonic() - start
        self.assertTrue(launchctl_calls.exists(), "service stub was not delivered")
        self.assertEqual(launchctl_calls.read_text().splitlines(),
                         before_calls + ["remove com.commandem.menubar-build-test"])
        return proc, elapsed

    def pgrep_calls(self):
        calls_file = self.arm / "pgrep.calls"
        return calls_file.read_text().splitlines() if calls_file.exists() else []

    # ---- Native auto-install must use the fixed two-job policy ----

    def test_fixed_two_jobs_when_unset(self):
        self.assertNotIn("COMMANDEM_SWIFT_JOBS", self.env)
        proc, _ = self.run_worker(self.sha1, running=False)
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        self.assertEqual((self.arm / "swift_jobs.txt").read_text().strip(), "2",
                         "WORKER_FIXED_JOBS_MISSING unset")
        self.assertEqual((self.arm / "nice_level.txt").read_text().strip(), "10")
        self.assertEqual((self.arm / "install_env.txt").read_text().strip(), "1")
        self.assertEqual(self.shafile.read_text().strip(), self.sha1)
        self.assertFalse(self.pending.exists())
        self.assertEqual(len(self.pgrep_calls()), 1)

    def test_fixed_two_jobs_overrides_inherited_value(self):
        proc, _ = self.run_worker(
            self.sha1, running=False, extra_env={"COMMANDEM_SWIFT_JOBS": "7"})
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        self.assertEqual((self.arm / "swift_jobs.txt").read_text().strip(), "2",
                         "WORKER_FIXED_JOBS_MISSING inherited")
        self.assertEqual(self.shafile.read_text().strip(), self.sha1)
        self.assertFalse(self.pending.exists())

    # ---- Change A: load wait proportionate to an actual running build ----

    def test_no_other_swift_build_running_does_not_wait(self):
        proc, elapsed = self.run_worker(self.sha1, running=False)
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        self.assertLess(elapsed, 8, "must not wait when no Swift build is running")
        log = self.log.read_text()
        self.assertNotIn("deferring", log)
        self.assertEqual(len(self.pgrep_calls()), 1, "polls exactly once, finds nothing, proceeds")
        self.assertEqual((self.arm / "nice_level.txt").read_text().strip(), "10")
        self.assertEqual((self.arm / "install_env.txt").read_text().strip(), "1")

    def test_running_swift_build_waits_then_proceeds_at_cap(self):
        proc, elapsed = self.run_worker(
            self.sha1, running=True,
            extra_env={"COMMANDEM_BUILD_WAIT_CAP_SECONDS": "2",
                      "COMMANDEM_BUILD_WAIT_INTERVAL_SECONDS": "1"})
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        self.assertGreaterEqual(elapsed, 2, "the cap must actually be honored, not skipped")
        self.assertLess(elapsed, 15)
        log = self.log.read_text()
        self.assertIn("deferring: another Swift build is running", log)
        self.assertIn("another Swift build still running after 2s; building anyway", log)
        # It polled more than once (the wait actually looped) and still built.
        self.assertGreaterEqual(len(self.pgrep_calls()), 2)
        self.assertTrue((self.arm / "nice_level.txt").exists(),
                       "must still build after the cap, never silently skip it")

    def test_never_calls_pgrep_with_full_command_line_matching_itself(self):
        # Regression guard for the self-match footgun: `pgrep -f pattern`
        # would match pgrep's OWN argv (which contains the pattern text).
        # The worker must invoke pgrep in NAME mode (no -f), so this never
        # becomes a hang-forever bug in production.
        self.run_worker(self.sha1, running=False)
        for call in self.pgrep_calls():
            self.assertNotIn("-f", call.split())

    # ---- Change A: append-only, size-rotated log ----

    def test_log_appends_across_two_runs_and_rotates_past_the_cap(self):
        proc1, _ = self.run_worker(self.sha1, running=False)
        self.assertEqual(proc1.returncode, 0, proc1.stderr.decode())
        first_log = self.log.read_text()
        self.assertIn(self.sha1, first_log)
        self.assertFalse(self.rotated.exists())

        proc2, _ = self.run_worker(
            self.sha2, running=False,
            extra_env={"COMMANDEM_BUILD_LOG_CAP_BYTES": "1"})
        self.assertEqual(proc2.returncode, 0, proc2.stderr.decode())

        self.assertTrue(self.rotated.exists(),
                       "exceeding the cap before the second build must rotate")
        self.assertIn(self.sha1, self.rotated.read_text())
        second_log = self.log.read_text()
        self.assertIn(self.sha2, second_log)
        self.assertNotIn(self.sha1, second_log,
                        "the rotated generation, not the live log, holds run 1")

    def test_log_header_and_footer_record_sha_and_exit_status(self):
        proc, _ = self.run_worker(self.sha1, running=False)
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        log = self.log.read_text()
        self.assertIn("== build " + self.sha1, log)
        self.assertIn("start=", log)
        self.assertIn("end=", log)
        self.assertIn("wall=", log)
        self.assertIn("exit=0", log)

    def test_log_footer_records_nonzero_exit_on_build_failure(self):
        proc, _ = self.run_worker(
            self.sha1, running=False, extra_env={"CM_WORKER_BUILD_EXIT": "17"})
        # The worker script itself still exits 0; only build.sh failed.
        self.assertEqual(proc.returncode, 0, proc.stderr.decode())
        log = self.log.read_text()
        self.assertIn("exit=17", log)
        self.assertTrue(self.failed.exists())
        notification_calls = (self.arm / "osascript.stub.calls").read_text().splitlines()
        self.assertEqual(len(notification_calls), 1, "failure notification stub was not delivered once")
        self.assertIn('display notification "menubar build FAILED', notification_calls[0])


if __name__ == "__main__":
    unittest.main()
