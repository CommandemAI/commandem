"""Real watchdog controls with synthetic owned renderers; never the app."""
import json
import errno
import os
from pathlib import Path
import signal
import shutil
import subprocess
import sys
import tempfile
import time
import unittest


SCRIPT = Path(os.environ.get("SNAPSHOT_CHILD_SCRIPT", str(Path(__file__).with_name("snapshot-child.py"))))


class SnapshotSignalErrorPolicyControls(unittest.TestCase):
    def subject(self, actually_closed):
        namespace = {"__name__": "snapshot_policy_controls", "__file__": str(SCRIPT)}
        exec(compile(SCRIPT.read_text(), str(SCRIPT), "exec"), namespace)
        trace = []
        class Pipe:
            def close(self): trace.append(("pipe_close",))
        class Child:
            def __init__(self, name, pid): self.name, self.pid, self.stdin = name, pid, Pipe()
            def wait(self, timeout):
                trace.append(("wait", self.name, timeout))
                if not actually_closed: raise subprocess.TimeoutExpired(self.name, timeout)
                return 0
        def denied(group, kind):
            trace.append(("signal", group, kind))
            raise PermissionError(errno.EPERM, "synthetic signal-error opposite")
        def census(group):
            trace.append(("read_only_census", group))
            return actually_closed
        clock = [0.0]
        facts = namespace["close_owned_group"](Child("guardian", 91001), Child("renderer", 91002),
            "caller_pipe_closed", 1.0, send_signal=denied, census=census,
            now=lambda: clock[0], sleep=lambda seconds: clock.__setitem__(0, clock[0] + seconds))
        return facts, trace

    def testSignalErrorsRemainVisibleWhenIndependentWaitsAndAbsenceProveClosure(self):
        facts, trace = self.subject(actually_closed=True)
        self.assertEqual(facts["cleanup_status"], "closed")
        self.assertTrue(facts["renderer_reaped"] and facts["guardian_reaped"] and facts["owned_group_absent"])
        self.assertEqual(facts["renderer_returncode"], 0)
        self.assertEqual([row["phase"] for row in facts["signal_errors"]], ["owned_group_term", "owned_group_kill"])
        self.assertTrue(all(row["errno"] == errno.EPERM and row["message"] for row in facts["signal_errors"]))
        guardian_wait = trace.index(("wait", "guardian", 5))
        self.assertTrue(all(index < guardian_wait for index, row in enumerate(trace) if row[0] == "signal"))
        self.assertIn(("wait", "renderer", 5), trace)
        self.assertIn(("read_only_census", 91001), trace)

    def testSignalErrorsWithUnresolvedWaitsAndPresentGroupStayUnknown(self):
        facts, trace = self.subject(actually_closed=False)
        self.assertEqual(facts["cleanup_status"], "unknown_child_wait_or_group_presence")
        self.assertFalse(facts["renderer_reaped"] or facts["guardian_reaped"] or facts["owned_group_absent"])
        self.assertIsNone(facts["renderer_returncode"], "Unknown exit cannot become exit zero")
        self.assertEqual(len(facts["signal_errors"]), 2)
        phases = [row["phase"] for row in facts["cleanup_errors"]]
        self.assertIn("renderer_final_wait", phases)
        self.assertIn("guardian_final_wait", phases)
        self.assertIn(("wait", "renderer", 5), trace)
        self.assertIn(("wait", "guardian", 5), trace)
        self.assertTrue(any(row[0] == "read_only_census" for row in trace))


class SnapshotCensusTimeoutControls(unittest.TestCase):
    def close(self, census):
        namespace = {"__name__": "snapshot_census_timeout_controls", "__file__": str(SCRIPT)}
        exec(compile(SCRIPT.read_text(), str(SCRIPT), "exec"), namespace)
        class Pipe:
            def close(self): pass
        class Child:
            def __init__(self, pid): self.pid, self.stdin = pid, Pipe()
            def wait(self, timeout): return 0
        calls = []
        def timed(group):
            calls.append(group)
            return census(len(calls))
        clock = [0.0]
        facts = namespace["close_owned_group"](Child(91001), Child(91002), "child_exit", 1.0,
            send_signal=lambda group, kind: None, census=timed,
            now=lambda: clock[0], sleep=lambda seconds: clock.__setitem__(0, clock[0] + seconds))
        return facts, calls

    def testCensusThatTimesOutOnceThenReportsAbsentIsClosed(self):
        def census(call):
            if call == 1:
                raise subprocess.TimeoutExpired("ps", 0.5)
            return True
        facts, calls = self.close(census)
        self.assertEqual(facts["cleanup_status"], "closed")
        self.assertTrue(facts["owned_group_absent"])
        self.assertEqual(len(calls), 2)
        self.assertEqual(facts["cleanup_errors"], [])

    def testCensusThatAlwaysTimesOutStaysUnknownAfterRetrying(self):
        def census(call):
            raise subprocess.TimeoutExpired("ps", 0.5)
        facts, calls = self.close(census)
        self.assertEqual(facts["cleanup_status"], "unknown_child_wait_or_group_presence")
        self.assertFalse(facts["owned_group_absent"])
        self.assertGreater(len(calls), 1, "a timeout must be retried until the deadline")
        self.assertEqual([row["phase"] for row in facts["cleanup_errors"]], ["final_group_census"])
        self.assertEqual(facts["cleanup_errors"][0]["error_type"], "TimeoutExpired")

    def testCensusOsErrorStaysFatalWithoutRetry(self):
        def census(call):
            raise OSError(errno.EIO, "synthetic ps failure")
        facts, calls = self.close(census)
        self.assertEqual(facts["cleanup_status"], "unknown_child_wait_or_group_presence")
        self.assertEqual(len(calls), 1)


class SnapshotChildWatchdogControls(unittest.TestCase):
    def testClosedCallerAtEntryLaunchesNoGuardianOrRenderer(self):
        with tempfile.TemporaryDirectory(prefix="snapshot-child-closed-entry-") as raw:
            directory = Path(raw)
            receipt = directory / "receipt.json"
            started = directory / "must-not-start"
            read_fd, write_fd = os.pipe()
            os.close(write_fd)  # EOF exists before watchdog process construction.
            try:
                renderer = "from pathlib import Path; Path(" + repr(str(started)) + ").write_text('started')"
                process = subprocess.run([sys.executable, "-I", str(SCRIPT), "--timeout", "2", "--receipt", str(receipt),
                                          "--", sys.executable, "-I", "-c", renderer], stdin=read_fd,
                                         capture_output=True, text=True, timeout=4)
            finally:
                os.close(read_fd)
            value = json.loads(receipt.read_text())
            self.assertEqual(process.returncode, 125)
            self.assertEqual(value["outcome"], "caller_pipe_closed")
            self.assertFalse(value["guardian_launched"])
            self.assertFalse(value["renderer_launched"])
            self.assertEqual(value["cleanup_status"], "closed_no_child_launched")
            self.assertFalse(started.exists())

    def invoke(self, directory, code, seconds=0.15):
        receipt = directory / "receipt.json"
        process = subprocess.Popen([sys.executable, "-I", str(SCRIPT), "--timeout", str(seconds),
                                    "--receipt", str(receipt), "--", sys.executable, "-I", "-c", code],
                                   stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE)
        def cleanup():
            if not process.stdin.closed:
                process.stdin.close()  # Exercise the watchdog's owned-child closure path first.
            if process.poll() is None:
                process.terminate()
                process.wait(timeout=4)
            process.stdout.close(); process.stderr.close()
        self.addCleanup(cleanup)
        status = process.wait(timeout=10)
        process.stdin.close()
        output, error = process.stdout.read(), process.stderr.read()
        value = json.loads(receipt.read_text())
        with self.assertRaises(ProcessLookupError):
            os.kill(value["renderer_pid"], 0)
        self.assertTrue(value["renderer_reaped"])
        self.assertTrue(value["guardian_reaped"])
        self.assertTrue(value["owned_group_absent"])
        self.assertEqual(value["cleanup_status"], "closed")
        self.assertTrue(all(not row["guardian_reaped"] for row in value["group_signals"]))
        return status, value, error.decode()

    def testHealthyExitZeroAndActualNonzeroHaveDifferentOutcomes(self):
        for child_status in [0, 7]:
            with self.subTest(child_status=child_status), tempfile.TemporaryDirectory(prefix="snapshot-child-control-") as raw:
                status, receipt, error = self.invoke(Path(raw), "raise SystemExit(" + str(child_status) + ")", seconds=2)
                self.assertEqual(status, child_status)
                self.assertEqual(receipt["outcome"], "child_exit")
                self.assertEqual(receipt["renderer_returncode"], child_status)

    def testHungIgnoringTermRendererIsKilledAndReapedAtItsOwnDeadline(self):
        with tempfile.TemporaryDirectory(prefix="snapshot-child-timeout-") as raw:
            ready = Path(raw) / "ignore-term-installed"
            status, receipt, error = self.invoke(Path(raw),
                "import signal,time; from pathlib import Path; signal.signal(signal.SIGTERM,signal.SIG_IGN); Path("
                + repr(str(ready)) + ").write_text('ready'); time.sleep(60)", seconds=2)
            self.assertTrue(ready.exists(), "ignoring-TERM treatment must actually install before deadline")
            self.assertEqual(status, 124)
            self.assertEqual(receipt["outcome"], "renderer_timeout")
            self.assertEqual(receipt["renderer_returncode"], -signal.SIGKILL)
            self.assertIn("SNAPSHOT_CHILD_FAILURE: renderer_timeout", error)
            self.assertLess(receipt["wall_seconds"], 4)

    def testKillingActualCallerDoesNotOrphanTheOwnedRenderer(self):
        directory = Path(tempfile.mkdtemp(prefix="snapshot-child-parent-death-"))
        receipt = directory / "receipt.json"
        started = directory / "renderer-started.json"
        parent_ready = directory / "caller-ready.json"
        stdout_path, stderr_path = directory / "stdout.log", directory / "stderr.log"
        renderer = "import os,json,time; from pathlib import Path; Path(" + repr(str(started)) + ").write_text(json.dumps({'pid':os.getpid()})); time.sleep(60)"
        command = [sys.executable, "-I", str(SCRIPT), "--timeout", "10", "--receipt", str(receipt),
                   "--", sys.executable, "-I", "-c", renderer]
        caller = ("import subprocess,time,json; from pathlib import Path; "
                  "child=subprocess.Popen(" + repr(command) + ",stdin=subprocess.PIPE); "
                  "Path(" + repr(str(parent_ready)) + ").write_text(json.dumps({'watchdog_pid':child.pid})); time.sleep(60)")
        passed = False
        with stdout_path.open("wb") as stdout, stderr_path.open("wb") as stderr:
            parent = subprocess.Popen([sys.executable, "-I", "-c", caller], stdout=stdout, stderr=stderr)
            def diagnostic():
                return (" fixture=" + str(directory) + " receipt=" + (receipt.read_text() if receipt.exists() else "MISSING")
                        + " stdout=" + stdout_path.read_text(errors="replace")
                        + " stderr=" + stderr_path.read_text(errors="replace"))
            try:
                deadline = time.monotonic() + 3
                while not (parent_ready.exists() and started.exists()) and time.monotonic() < deadline:
                    time.sleep(0.01)
                self.assertTrue(parent_ready.exists() and started.exists(), "actual synthetic caller and renderer must both start" + diagnostic())
                parent.kill(); parent.wait(timeout=2)
                while not receipt.exists() and time.monotonic() < deadline + 3:
                    time.sleep(0.01)
                self.assertTrue(receipt.exists(), "independent watchdog must finish after killed caller" + diagnostic())
                try:
                    value = json.loads(receipt.read_text())
                except (OSError, ValueError) as error:
                    self.fail("receipt decode error=" + repr(error) + diagnostic())
                details = diagnostic()
                print("snapshot_parent_death_diagnostic" + details, flush=True)
                self.assertEqual(value["outcome"], "caller_pipe_closed", details)
                self.assertTrue(value["renderer_reaped"], details)
                self.assertTrue(value["guardian_reaped"], details)
                self.assertTrue(value["owned_group_absent"], details)
                self.assertEqual(value["cleanup_status"], "closed", details)
                with self.assertRaises(ProcessLookupError, msg=details):
                    os.kill(json.loads(started.read_text())["pid"], 0)
                passed = True
            finally:
                if parent.poll() is None:
                    parent.kill(); parent.wait(timeout=2)
                if not passed:
                    print("snapshot_parent_death_retained" + diagnostic(), flush=True)
        if passed:
            shutil.rmtree(directory)  # Exact owned fixture only; failures remain reviewable.

    def testExitedRendererLeaderDoesNotLeaveItsDeliveredGrandchildRunning(self):
        with tempfile.TemporaryDirectory(prefix="snapshot-child-grandchild-") as raw:
            directory = Path(raw)
            ready = directory / "grandchild-ready.json"
            exiting = directory / "leader-early-exit.json"
            grandchild = ("import os,json,signal,time; from pathlib import Path; "
                          "signal.signal(signal.SIGTERM,signal.SIG_IGN); "
                          "Path(" + repr(str(ready)) + ").write_text(json.dumps({'pid':os.getpid(),'group':os.getpgrp()})); time.sleep(60)")
            renderer = ("import os,json,subprocess,time; from pathlib import Path; "
                        "child=subprocess.Popen(" + repr([sys.executable, "-I", "-c", grandchild]) + "); "
                        "deadline=time.monotonic()+2\n"
                        "while not Path(" + repr(str(ready)) + ").exists() and time.monotonic()<deadline: time.sleep(0.01)\n"
                        "assert Path(" + repr(str(ready)) + ").exists(); os.kill(child.pid,0); "
                        "Path(" + repr(str(exiting)) + ").write_text(json.dumps({'pid':os.getpid(),'grandchild_alive_when_leader_exited':True})); "
                        "raise SystemExit(0)")
            status, receipt, error = self.invoke(directory, renderer, seconds=4)
            self.assertEqual(status, 0, error)
            self.assertTrue(json.loads(exiting.read_text())["grandchild_alive_when_leader_exited"])
            child = json.loads(ready.read_text())
            self.assertEqual(child["group"], receipt["renderer_process_group"])
            self.assertNotEqual(receipt["renderer_pid"], receipt["renderer_process_group"], "Guardian reserves group independently of exited renderer leader")
            with self.assertRaises(ProcessLookupError): os.kill(child["pid"], 0)

    def testActualPostSpawnTermSignalIsDeliveredAndClosesOwnedGroup(self):
        with tempfile.TemporaryDirectory(prefix="snapshot-child-post-spawn-signal-") as raw:
            directory = Path(raw)
            ready = directory / "renderer-ready.json"
            receipt = directory / "receipt.json"
            renderer = ("import os,json,signal,time; from pathlib import Path; "
                        "signal.signal(signal.SIGTERM,signal.SIG_IGN); "
                        "Path(" + repr(str(ready)) + ").write_text(json.dumps({'pid':os.getpid()})); time.sleep(60)")
            process = subprocess.Popen([sys.executable, "-I", str(SCRIPT), "--timeout", "10", "--receipt", str(receipt),
                                        "--", sys.executable, "-I", "-c", renderer],
                                       stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            try:
                deadline = time.monotonic() + 3
                while not ready.exists() and time.monotonic() < deadline: time.sleep(0.01)
                self.assertTrue(ready.exists(), "Real renderer must be delivered before cancelling its watchdog")
                self.assertIsNone(process.poll())
                process.send_signal(signal.SIGTERM)
                self.assertEqual(process.wait(timeout=7), 125)
                value = json.loads(receipt.read_text())
                self.assertEqual(value["outcome"], "watchdog_cancelled")
                self.assertIn(signal.SIGTERM, value["received_signals"])
                self.assertTrue(value["renderer_reaped"] and value["guardian_reaped"] and value["owned_group_absent"])
                self.assertEqual(value["cleanup_status"], "closed")
                with self.assertRaises(ProcessLookupError): os.kill(json.loads(ready.read_text())["pid"], 0)
            finally:
                process.stdin.close()
                if process.poll() is None:
                    process.terminate(); process.wait(timeout=7)


class SnapshotKnownKillEpermControls(unittest.TestCase):
    """Guest log 2026-12-08: TERM sent, then KILL on the owned group got EPERM.
    Once closure is proven that is a recorded known case, not a signal error;
    with closure unproven it stays a signal error."""
    def run_case(self, closed):
        namespace = {"__name__": "snapshot_known_eperm", "__file__": str(SCRIPT)}
        exec(compile(SCRIPT.read_text(), str(SCRIPT), "exec"), namespace)
        class Pipe:
            def close(self): pass
        class Child:
            def __init__(self, pid): self.pid, self.stdin = pid, Pipe()
            def wait(self, timeout):
                if not closed: raise subprocess.TimeoutExpired("c", timeout)
                return 0
        def send(group, kind):
            if kind == signal.SIGKILL:
                raise PermissionError(errno.EPERM, "Operation not permitted")
        clock = [0.0]
        return namespace["close_owned_group"](Child(92001), Child(92002), "child_exit", 1.0,
            send_signal=send, census=lambda g: closed, now=lambda: clock[0],
            sleep=lambda s: clock.__setitem__(0, clock[0] + s))

    def testKillEpermAfterTermWithProvenClosureIsKnown(self):
        facts = self.run_case(closed=True)
        self.assertEqual(facts["cleanup_status"], "closed")
        self.assertEqual(facts["signal_errors"], [])
        self.assertEqual([r["phase"] for r in facts["known_signal_cases"]], ["owned_group_kill"])
        self.assertEqual(facts["known_signal_cases"][0]["known_case"], "kill_eperm_after_term_closed")

    def testKillEpermWithUnprovenClosureStaysAnError(self):
        facts = self.run_case(closed=False)
        self.assertEqual([r["phase"] for r in facts["signal_errors"]], ["owned_group_kill"])
        self.assertEqual(facts.get("known_signal_cases", []), [])


class SnapshotRendererOutputControls(unittest.TestCase):
    """A guest run with no PNGs must say why: the renderer's stdout and
    stderr land in a file the receipt names."""
    def testRendererOutputIsKeptAndNamedInReceipt(self):
        with tempfile.TemporaryDirectory(prefix="snapshot-child-output-") as raw:
            receipt, log = Path(raw) / "receipt.json", Path(raw) / "renderer.log"
            code = "import sys; print('to-stdout'); print('to-stderr', file=sys.stderr); raise SystemExit(3)"
            # The lifetime pipe stays open until the renderer is done.
            process = subprocess.Popen([sys.executable, "-I", str(SCRIPT), "--timeout", "5", "--receipt", str(receipt),
                                        "--output", str(log), "--", sys.executable, "-I", "-c", code],
                                       stdin=subprocess.PIPE, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            status = process.wait(timeout=15)
            process.stdin.close()
            self.assertEqual(status, 3)
            value = json.loads(receipt.read_text())
            self.assertEqual(value["renderer_output"], str(log))
            text = log.read_text()
            self.assertIn("to-stdout", text)
            self.assertIn("to-stderr", text)


if __name__ == "__main__":
    unittest.main()
