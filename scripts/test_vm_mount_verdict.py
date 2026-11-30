import importlib.util
from pathlib import Path
import unittest

path = Path(__file__).with_name("vm-mount-verdict.py")
spec = importlib.util.spec_from_file_location("vm_mount_verdict", path)
module = importlib.util.module_from_spec(spec) if path.exists() else None
if module is not None:
    spec.loader.exec_module(module)

class MountVerdictTests(unittest.TestCase):
    def test_load_changes_admission_without_erasing_a_quiet_failure(self):
        decide = module.verdict if module else lambda gap, limit, host, cores: (1 if gap > limit else 0)
        self.assertEqual(decide(3.777, 2.0, 88.0, 16), 75)
        self.assertEqual(decide(3.777, 2.0, 2.0, 16), 1)
        self.assertEqual(decide(1.1, 2.0, 2.0, 16), 0)

    def test_a_mount_within_the_limit_passes_at_any_load(self):
        # Trigger: the verdict checked load before the gap, so a fast mount under
        # load was INCONCLUSIVE. Only an over-limit mount can be load's fault.
        decide = module.verdict if module else lambda gap, limit, host, cores: 99
        self.assertEqual(decide(1.1, 2.0, 88.0, 16), 0)
        self.assertEqual(decide(2.0, 2.0, 88.0, 16), 0)
        self.assertEqual(decide(3.777, 2.0, 88.0, 16), 75)
        self.assertEqual(decide(0.0, 2.0, 1000.0, 1), 0)

    def test_malformed_input_stays_inconclusive_even_when_under_the_limit(self):
        decide = module.verdict if module else lambda gap, limit, host, cores: 99
        self.assertEqual(decide(float("nan"), 2.0, 2.0, 16), 75)
        self.assertEqual(decide(-1.0, 2.0, 2.0, 16), 75)
        self.assertEqual(decide(1.0, 2.0, -1.0, 16), 75)
        self.assertEqual(decide(1.0, 2.0, 2.0, 0), 75)


class EvidenceTests(unittest.TestCase):
    def test_mount_uses_a_fresh_preceding_host_sample(self):
        import contextlib
        import io
        log = ("PLAN-MOUNT-START epoch=100.0 guest_load_1=2.5 guest_cores=4\n"
               "PLAN-MOUNT-LIMIT max gap 3.777s vs limit 2.000s: EXCEEDED\n")
        for load, expected in [(88.0, 75), (2.0, 1)]:
            output = io.StringIO()
            with contextlib.redirect_stdout(output):
                code = module.evaluate(log, [{"at": 99.5, "load_1": load, "cores": 16}])
            self.assertEqual(code, expected)
            self.assertIn("guest_1=2.500 guest_cores=4", output.getvalue())
            self.assertIn("host_limit=1.0/core", output.getvalue())
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(module.evaluate(log, [{"at": 90, "load_1": 1, "cores": 16}]), 75)
            self.assertEqual(module.evaluate(log, [{"at": 101, "load_1": 1, "cores": 16}]), 75)

    def test_real_log_prefix_and_unknown_guest_load_still_reach_a_verdict(self):
        # The guest log lines carry a "commandem-livesnapshot: <ts> " prefix, and
        # getloadavg failure logs guest_load_1=unknown. Neither may erase the verdict.
        import contextlib
        import io
        pre = "commandem-livesnapshot: 2026-11-29T20:00:00Z "
        log = (pre + "PLAN-MOUNT-START epoch=1764446400.123456 guest_load_1=unknown guest_cores=4\n"
               + pre + "PLAN-MOUNT-LIMIT max gap 1.250s vs limit 2.000s: ok\n")
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = module.evaluate(log, [{"at": 1764446399.9, "load_1": 88.0, "cores": 16}])
        self.assertEqual(code, 0, out.getvalue())
        self.assertIn("PLAN-MOUNT-VERDICT PASSED", out.getvalue())

    def test_no_fresh_sample_message_names_the_clock_offset(self):
        import contextlib
        import io
        log = ("PLAN-MOUNT-START epoch=1000.0 guest_load_1=1.0 guest_cores=4\n"
               "PLAN-MOUNT-LIMIT max gap 3.000s vs limit 2.000s: EXCEEDED\n")
        out = io.StringIO()
        with contextlib.redirect_stdout(out):
            code = module.evaluate(log, [{"at": 1060.0, "load_1": 1.0, "cores": 16}])
        self.assertEqual(code, 75)
        self.assertIn("clock", out.getvalue())

    def test_incomplete_mount_evidence_is_inconclusive(self):
        import contextlib
        import io
        for log, expected in [("other cohort", 0),
                              ("PLAN-MOUNT-START epoch=100", 75),
                              ("PLAN-MOUNT-LIMIT max gap nan", 75)]:
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(module.evaluate(log, []), expected)

    def test_cli_exit_codes(self):
        import json
        import subprocess
        import sys
        import tempfile
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            log, samples = root / "log", root / "samples"
            for load, gap, expected in [(88, 3.777, 75), (2, 3.777, 1), (2, 1.1, 0), (88, 1.1, 0)]:
                log.write_text(f"PLAN-MOUNT-START epoch=100 guest_load_1=2 guest_cores=4\n"
                               f"PLAN-MOUNT-LIMIT max gap {gap}s vs limit 2.000s: EXCEEDED\n")
                samples.write_text(json.dumps({"at": 99.5, "load_1": load, "cores": 16}) + "\n")
                result = subprocess.run([sys.executable, str(path), "check", str(log), str(samples)], capture_output=True, text=True)
                self.assertEqual(result.returncode, expected, result.stdout + result.stderr)

    def test_host_qualification_is_wired_for_both_mount_paths(self):
        source = (path.parent.parent / "menubar/Sources/CommandemMenuBar/LiveSnapshot.swift").read_text()
        self.assertEqual(source.count('log("PLAN-MOUNT-START epoch='), 2)
        self.assertEqual(source.count('["COMMANDEM_PLAN_MOUNT_HOST_GATE"] != "1"'), 2)
        host = path.with_name("live-snapshots-vm.sh").read_text()
        guest = path.with_name("live-snapshots-guest.sh").read_text()
        self.assertIn('--env "COMMANDEM_PLAN_MOUNT_HOST_GATE=1"', host)
        self.assertIn('echo "export COMMANDEM_PLAN_MOUNT_HOST_GATE=1"', guest)
        self.assertIn('mount_rc=${PIPESTATUS[0]}', host)
        self.assertIn('if [ "$rc" -eq 0 ] && [ "$mount_rc" -eq 75 ]; then', host)

    def test_load_sampling_works_with_path_stripped(self):
        # Trigger: sysctl is not on PATH in agent shells, so a bare call read
        # empty and the verdict went INCONCLUSIVE. The script must call it by
        # absolute path.
        import json, os, tempfile
        from unittest import mock
        self.assertIsNotNone(module)
        class Stop(Exception):
            pass
        def stop(_):
            raise Stop()
        with tempfile.TemporaryDirectory() as d:
            out = Path(d) / "load.jsonl"
            with mock.patch.dict(os.environ, {"PATH": ""}), mock.patch.object(module.time, "sleep", stop):
                with self.assertRaises(Stop):
                    module.sample(out)
            row = json.loads(out.read_text().splitlines()[0])
        self.assertNotIn("unavailable", row)
        self.assertGreater(row["cores"], 0)

if __name__ == "__main__":
    unittest.main()
