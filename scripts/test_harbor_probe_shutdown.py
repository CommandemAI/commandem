#!/usr/bin/env python3
"""Finite shutdown controls: fake census only; never launch or signal a child.

Criteria written before execution: empty passes; recognized live read-only
helper then absence passes only after observing absence; unexpected, stuck,
retired-but-present, reused identity, and census-error cases fail. State and
start identity must survive in evidence. An always-green gate is broken if
the unexpected or lingering controls pass. The extracted single-scan baseline
must fail the delayed-helper case, while its empty opposite passes.
"""
import unittest
from pathlib import Path
import importlib.util
import json
import subprocess
import tempfile
from unittest import mock

from harbor_probe_shutdown import observe_shutdown, parse_processes, probe_verdict, _retire_owned_session, _capture_focus, _DeferredSignals, _run_owned_app


ROOT = Path("/private/harbor-fixture/harbor")
APP_PGID = 700
START = "Thu Nov 12 12:00:00 2026"
HELPER = str(ROOT / "bin/commandem-core") + " activity Harbor Desk --news-json --limit 20"


def row(command=HELPER, *, pid=710, pgid=APP_PGID, stat="S", start=START, ppid=1):
    return f"{pid} {ppid} {pgid} {stat} {start} {command}\n"


class Fixture:
    def __init__(self, *samples):
        self.samples = samples
        self.reads = 0
        self.now = 0.0
        self.waits = []

    def read(self):
        sample = self.samples[min(self.reads, len(self.samples) - 1)]
        self.reads += 1
        if isinstance(sample, Exception):
            raise sample
        return sample

    def pause(self, seconds):
        self.waits.append(seconds)
        self.now += seconds

    def observe(self):
        return observe_shutdown(ROOT, APP_PGID, read=self.read,
                                clock=lambda: self.now, pause=self.pause,
                                budget=0.3, interval=0.1)


class HarborProbeShutdownTests(unittest.TestCase):
    def test_original_owned_child_retires_after_capture_failure_and_escalates(self):
        class Child:
            pid = 777
            returncode = None
            waits = 0
            def poll(self): return self.returncode
            def wait(self, timeout):
                self.waits += 1
                if self.waits == 1: raise subprocess.TimeoutExpired(["owned fixture"], timeout)
                self.returncode = -9
                return self.returncode
        child = Child()
        with mock.patch("harbor_probe_shutdown.os.getpgid", return_value=777), \
             mock.patch("harbor_probe_shutdown.os.getsid", return_value=777), \
             mock.patch("harbor_probe_shutdown.os.killpg") as signals:
            result = _retire_owned_session(child)
        self.assertTrue(result["app_process_closed"], result)
        self.assertEqual(result["app_exit"], -9)
        self.assertEqual(result["signals"], [15, 9])
        self.assertEqual(signals.call_count, 2)

    def test_foreign_group_refuses_signals_and_never_claims_closure(self):
        child = mock.Mock(pid=777)
        child.poll.return_value = None
        with mock.patch("harbor_probe_shutdown.os.getpgid", return_value=999), \
             mock.patch("harbor_probe_shutdown.os.killpg") as signals:
            result = _retire_owned_session(child)
        self.assertFalse(result["app_process_closed"])
        self.assertIn("signal refused", result["error"])
        signals.assert_not_called()
        child.wait.assert_not_called()

    def test_exited_child_is_a_healthy_no_signal_opposite(self):
        child = mock.Mock(pid=777)
        child.poll.return_value = 0
        with mock.patch("harbor_probe_shutdown.os.killpg") as signals:
            result = _retire_owned_session(child)
        self.assertTrue(result["app_process_closed"])
        self.assertEqual(result["signals"], [])
        signals.assert_not_called()

    def test_existing_capture_geometry_refuses_focus_and_missing_evidence(self):
        with tempfile.TemporaryDirectory() as raw:
            output = Path(raw) / "coordination-captures"
            output.mkdir()
            for stage in ("plan-before-display", "plan", "build", "review"):
                (output / (stage + "-geometry.json")).write_text(json.dumps({
                    "app_active": False, "window_key": False, "window_main": False}))
            self.assertTrue(_capture_focus(raw)["passed"])
            (output / "build-geometry.json").write_text(json.dumps({"app_active": True, "window_key": True}))
            self.assertFalse(_capture_focus(raw)["passed"])
            (output / "build-geometry.json").unlink()
            self.assertFalse(_capture_focus(raw)["passed"])

    def test_cancel_before_constructor_returns_and_second_demand_during_wait_still_joins(self):
        cancellation = _DeferredSignals()
        class Child:
            pid = 777
            returncode = None
            def poll(self): return self.returncode
            def wait(self, timeout):
                cancellation._record(15, None)  # second demand must never throw
                self.returncode = -15
                return self.returncode
        child = Child()
        def spawn():
            cancellation._record(2, None)  # real launch callback before assignment
            return child
        receive = mock.Mock()
        with mock.patch("harbor_probe_shutdown.signal.getsignal", return_value=0), \
             mock.patch("harbor_probe_shutdown.signal.signal") as handlers, \
             mock.patch("harbor_probe_shutdown.os.getpgid", return_value=777), \
             mock.patch("harbor_probe_shutdown.os.getsid", return_value=777), \
             mock.patch("harbor_probe_shutdown.os.killpg") as signals:
            outcome = _run_owned_app(spawn, receive, cancellation)
            receive.assert_not_called()
            self.assertEqual(outcome["retirement"]["cancellation"]["count"], 2)
            self.assertTrue(outcome["retirement"]["app_process_closed"])
            self.assertIn("cancel demanded", outcome["error"])
            self.assertEqual(handlers.call_count, 3, "handlers must remain installed until independent closure")
            self.assertFalse(cancellation.restore_after_closure(app_closed=True, group_clear=False))
            self.assertEqual(handlers.call_count, 3)
            self.assertTrue(cancellation.restore_after_closure(app_closed=True, group_clear=True))
            self.assertEqual(handlers.call_count, 6)
            self.assertEqual(signals.call_count, 1)

    def test_constructor_failure_is_unknown_ownership_never_guessed_signal_or_closed(self):
        cancellation = _DeferredSignals()
        def spawn():
            raise OSError("owned synthetic constructor failure")
        with mock.patch("harbor_probe_shutdown.signal.getsignal", return_value=0), \
             mock.patch("harbor_probe_shutdown.signal.signal") as handlers, \
             mock.patch("harbor_probe_shutdown.os.killpg") as signals:
            outcome = _run_owned_app(spawn, mock.Mock(), cancellation)
            self.assertIsNone(outcome["child"])
            self.assertFalse(outcome["retirement"]["app_process_closed"])
            self.assertEqual(outcome["retirement"]["ownership"], "unknown")
            self.assertIn("ownership unknown", outcome["error"])
            self.assertFalse(cancellation.restore_after_closure(app_closed=False, group_clear=True))
            signals.assert_not_called()
            self.assertEqual(handlers.call_count, 3)

    def test_nominal_receive_return_cannot_consume_a_late_cancel(self):
        cancellation = _DeferredSignals()
        child = mock.Mock(pid=777)
        child.poll.return_value = 0
        def receive(_child, demand):
            demand._record(2, None)  # callback returns normally after demand
        with mock.patch("harbor_probe_shutdown.signal.getsignal", return_value=0), \
             mock.patch("harbor_probe_shutdown.signal.signal"), \
             mock.patch("harbor_probe_shutdown.os.killpg") as signals:
            outcome = _run_owned_app(lambda: child, receive, cancellation)
            self.assertTrue(outcome["retirement"]["app_process_closed"])
            self.assertIn("cancel demanded", outcome["error"])
            cancellation.restore_after_closure(app_closed=True, group_clear=True)
            verdict = probe_verdict(0, {"passed": True}, {"passed": True}, cancellation=cancellation)
        self.assertFalse(verdict["passed"])
        self.assertEqual(verdict["cancellation"]["count"], 1)
        self.assertTrue(verdict["simulation_passed"], "actual work result must not be rewritten")
        self.assertTrue(verdict["shutdown"]["passed"], "actual group receipt must survive refusal")
        signals.assert_not_called()

    def test_census_or_handler_restoration_cancel_always_refuses_final_nominal_verdict(self):
        for phase in ("census", "restoration"):
            with self.subTest(phase=phase):
                cancellation = _DeferredSignals()
                child = mock.Mock(pid=777)
                child.poll.return_value = 0
                handler_calls = []
                def set_handler(number, handler):
                    handler_calls.append((number, handler))
                    if phase == "restoration" and len(handler_calls) == 6:
                        cancellation._record(15, None)
                def read_census():
                    if phase == "census": cancellation._record(15, None)
                    return ""
                with mock.patch("harbor_probe_shutdown.signal.getsignal", return_value=0), \
                     mock.patch("harbor_probe_shutdown.signal.signal", side_effect=set_handler):
                    outcome = _run_owned_app(lambda: child, mock.Mock(), cancellation)
                    self.assertIsNone(outcome["error"], "cancel must arrive strictly after receive/retirement")
                    self.assertEqual(cancellation.count, 0)
                    shutdown = observe_shutdown(ROOT, child.pid, read=read_census)
                    self.assertTrue(shutdown["passed"])
                    self.assertTrue(cancellation.restore_after_closure(app_closed=True, group_clear=True))
                    verdict = probe_verdict(0, {"passed": True}, shutdown, cancellation=cancellation)
                self.assertFalse(verdict["passed"])
                self.assertEqual(verdict["cancellation"]["count"], 1)
                self.assertIn("cancellation requested", verdict["error"])
                self.assertTrue(outcome["retirement"]["app_process_closed"])
                self.assertTrue(verdict["shutdown"]["passed"])

    def test_outer_timeout_records_unknown_closure_and_never_starts_second_theme(self):
        spec = importlib.util.spec_from_file_location("owned_capture", Path(__file__).with_name("capture_harbor_coordination.py"))
        capture = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(capture)
        with tempfile.TemporaryDirectory(prefix="harbor-outer-timeout-") as raw:
            root = Path(raw)
            (root / "menubar/.build/debug").mkdir(parents=True)
            (root / "menubar/.build/debug/CommandemMenuBar").write_bytes(b"owned synthetic app")
            (root / "menubar/.build/harbor-capture-cli-91b0edc1c").write_bytes(b"owned synthetic cli")
            themes = []
            def run(argv, **kwargs):
                if argv[0] == "git": return subprocess.CompletedProcess(argv, 0)
                self.assertEqual(argv[0], "/usr/bin/caffeinate")
                themes.append(argv[argv.index("--theme") + 1])
                raise subprocess.TimeoutExpired(argv, kwargs["timeout"])
            def output(argv, **kwargs):
                if argv[0] != "git": return "91b0edc1c synthetic CLI"
                return "" if argv[1] == "status" else "synthetic revision"
            digest = mock.Mock()
            digest.hexdigest.return_value = "65561e557b8fc9bd7e15462b9384b635a21020da0cc35c98a96517d8d9e6b828"
            # Receive only the real wrapper's orchestration. Every external
            # process/digest boundary is owned fake input; no App or capture runs.
            with mock.patch.object(capture, "ROOT", root), \
                 mock.patch.object(capture.sys, "argv", ["owned-capture"]), \
                 mock.patch.dict(capture.os.environ, {"COMMANDEM_CAPTURE_READINESS_ONLY": "1"}), \
                 mock.patch.object(capture.Path, "home", return_value=root), \
                 mock.patch.object(capture.hashlib, "file_digest", return_value=digest), \
                 mock.patch.object(capture.subprocess, "run", side_effect=run), \
                 mock.patch.object(capture.subprocess, "check_output", side_effect=output):
                with self.assertRaises(SystemExit) as stopped: capture.main()
            self.assertEqual(stopped.exception.code, 1)
            self.assertEqual(themes, ["light"], "Unresolved light closure must never launch dark")
            results = list(root.rglob("RESULT.json"))
            self.assertEqual(len(results), 1)
            result = json.loads(results[0].read_text())
            self.assertFalse(result["passed"])
            self.assertEqual(result["stopped_after_theme"], "light")
            self.assertEqual(result["themes"]["light"]["process_closure"], "unverified")
            self.assertIn("CAPTURE_THEME_FAILURE: light", result["error"])

    def test_empty_healthy_opposite_passes_immediately(self):
        fixture = Fixture("")
        receipt = fixture.observe()
        self.assertTrue(receipt["passed"])
        self.assertEqual(fixture.reads, 1)
        self.assertEqual(fixture.waits, [])

    def test_recognized_live_helper_then_absent_waits_and_passes(self):
        fixture = Fixture(row(), "")
        receipt = fixture.observe()
        self.assertTrue(receipt["passed"], receipt)
        self.assertEqual(fixture.reads, 2, "absence must be observed, never assumed")
        self.assertEqual(receipt["remaining"], [])
        self.assertEqual(receipt["samples"][0]["processes"][0]["stat"], "S")

    def test_recognized_helper_own_process_group_then_absent_passes(self):
        # Actual failed sample: both activity helpers led their own groups.
        fixture = Fixture(row(pgid=710), "")
        receipt = fixture.observe()
        self.assertTrue(receipt["passed"], receipt)
        self.assertEqual(fixture.reads, 2)
        self.assertEqual(receipt["samples"][0]["processes"][0]["pgid"], 710)

    def test_stuck_recognized_helper_fails_within_budget(self):
        fixture = Fixture(row())
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertLessEqual(fixture.now, 0.3)
        self.assertEqual(receipt["remaining"][0]["pid"], 710)

    def test_unexpected_owned_command_fails_without_wait(self):
        fixture = Fixture(row(str(ROOT / "bin/commandem-core") + " chat Harbor Desk"), "")
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertEqual(fixture.reads, 1)
        self.assertEqual(fixture.waits, [])

    def test_similar_read_only_arguments_do_not_earn_wait(self):
        fixture = Fixture(row(HELPER + " --unexpected"), "")
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertEqual(fixture.reads, 1)
        self.assertEqual(fixture.waits, [])

    def test_recognized_command_in_other_group_does_not_earn_wait(self):
        fixture = Fixture(row(pgid=999), "")
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertEqual(fixture.reads, 1)
        self.assertEqual(fixture.waits, [])

    def test_retired_but_present_helper_does_not_count_as_absent(self):
        fixture = Fixture(row(), row("(commandem-core)", stat="Z"))
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertLessEqual(fixture.now, 0.3)
        self.assertEqual(receipt["remaining"][0]["stat"], "Z")
        self.assertEqual(receipt["remaining"][0]["lstart"], START)

    def test_unexpected_same_group_without_root_is_not_missed(self):
        receipt = Fixture(row("/usr/bin/unexpected", pid=711)).observe()
        self.assertFalse(receipt["passed"])

    def test_pid_reuse_cannot_be_mistaken_for_helper_retirement(self):
        fixture = Fixture(row(), row("(unrelated)", start="Thu Nov 12 12:00:01 2026"))
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertIn("identity", receipt["error"])

    def test_census_error_fails_closed(self):
        receipt = Fixture(OSError("fixture unavailable")).observe()
        self.assertFalse(receipt["passed"])
        self.assertIn("fixture unavailable", receipt["error"])

    def test_malformed_census_fails_closed(self):
        receipt = Fixture("710 1 incomplete\n").observe()
        self.assertFalse(receipt["passed"])
        self.assertIn("census", receipt["error"])

    def test_unrelated_kernel_process_zero_is_valid_census_data(self):
        receipt = Fixture(row("kernel_task", pid=0, ppid=0, pgid=0)).observe()
        self.assertTrue(receipt["passed"], receipt)

    def test_parser_records_full_state_and_command(self):
        parsed = parse_processes(row(stat="Z+"))[0]
        self.assertEqual(parsed, {"pid": 710, "ppid": 1, "pgid": APP_PGID,
                                  "stat": "Z+", "lstart": START, "command": HELPER})

    def test_retired_helper_can_pass_only_after_observed_absence(self):
        fixture = Fixture(row(pgid=710), row("(commandem-core)", pgid=710, stat="Z"), "")
        receipt = fixture.observe()
        self.assertTrue(receipt["passed"], receipt)
        self.assertEqual(fixture.reads, 3)
        self.assertEqual(receipt["samples"][1]["processes"][0]["stat"], "Z")
        self.assertEqual(receipt["samples"][1]["processes"][0]["pid"], 710)
        self.assertEqual(receipt["signals_sent"], [])

    def test_same_helper_group_unexpected_descendant_fails(self):
        fixture = Fixture(row(pgid=710), row(pgid=710)+row("/usr/bin/unexpected",pid=711,pgid=710))
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertIn("unexpected", receipt["error"])

    def test_census_failure_after_live_helper_retains_last_state(self):
        fixture = Fixture(row(), OSError("fixture later census unavailable"))
        receipt = fixture.observe()
        self.assertFalse(receipt["passed"])
        self.assertEqual(receipt["remaining"][0]["stat"], "S")
        self.assertIn("later census unavailable", receipt["error"])

    def test_probe_projection_preserves_app_failure_and_original_result(self):
        simulation = {"passed": False, "error": "actual app failure"}
        receipt = probe_verdict(0, simulation, {"passed": True})
        self.assertFalse(receipt["passed"])
        self.assertIn("actual app failure", receipt["error"])
        self.assertEqual(simulation, {"passed": False, "error": "actual app failure"})

    def test_probe_projection_nonzero_exit_still_fails(self):
        receipt = probe_verdict(7, {"passed": True}, {"passed": True})
        self.assertFalse(receipt["passed"])
        self.assertIn("status 7", receipt["error"])

    def test_probe_projection_missing_result_still_fails(self):
        receipt = probe_verdict(0, None, {"passed": True})
        self.assertFalse(receipt["passed"])
        self.assertIn("missing", receipt["error"])

    def test_probe_projection_unclosed_state_fails_with_named_error(self):
        shutdown = {"passed": False, "error": "recognized helper remains", "remaining": [{"stat": "Z"}]}
        receipt = probe_verdict(0, {"passed": True}, shutdown)
        self.assertFalse(receipt["passed"])
        self.assertEqual(receipt["error"], "recognized helper remains")
        self.assertEqual(receipt["shutdown"]["remaining"][0]["stat"], "Z")

    def test_probe_projection_all_independent_gates_must_pass(self):
        receipt = probe_verdict(0, {"passed": True}, {"passed": True, "remaining": []})
        self.assertTrue(receipt["passed"])
        self.assertIsNone(receipt["error"])


if __name__ == "__main__":
    unittest.main(verbosity=2)
