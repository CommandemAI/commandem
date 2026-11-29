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
            for load, gap, expected in [(88, 3.777, 75), (2, 3.777, 1), (2, 1.1, 0)]:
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

if __name__ == "__main__":
    unittest.main()
