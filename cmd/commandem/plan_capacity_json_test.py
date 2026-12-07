"""Isolated capacity CLI regression. Set COMMANDEM_TEST_BINARY to the candidate."""
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


class CapacityVMInventoryTest(unittest.TestCase):
    def test_vm_inventory_source_status(self):
        binary = os.environ.get("COMMANDEM_TEST_BINARY") or shutil.which("commandem")
        self.assertIsNotNone(binary, "Set COMMANDEM_TEST_BINARY to a built commandem")
        binary = str(Path(binary).resolve())
        cases = (
            ("failed", "exit 42\n", True, None),
            ("missing", None, True, None),
            ("empty", "printf 'Source Name Disk State\\n'\n", False, None),
            ("running", "printf 'Source Name Disk State\\nlocal fixture-vm 10 running\\nlocal stopped-vm 10 stopped\\n'\n", False, "fixture-vm"),
        )
        for name, script, unavailable, vm in cases:
            with self.subTest(name=name), tempfile.TemporaryDirectory(prefix="capacity-vm-") as tmp:
                root = Path(tmp)
                for directory in ("home", "support", "bin"):
                    (root / directory).mkdir()
                if script is not None:
                    tart = root / "bin" / "tart"
                    tart.write_text('#!/bin/sh\n[ "$1" = list ] || exit 99\n' + script)
                    tart.chmod(0o700)
                env = os.environ.copy()
                for key in ("POLARIS_HOME", "POLARIS_SUPPORT_DIR", "CFFIXED_USER_HOME", "CLAUDE_CONFIG_DIR"):
                    env.pop(key, None)
                env.update(HOME=str(root / "home"), COMMANDEM_HOME=str(root / "support"),
                           COMMANDEM_SUPPORT_DIR=str(root / "support"),
                           PATH=str(root / "bin") + ":/usr/bin:/bin", COMMANDEM_BUILD_SLOTS="3")
                result = subprocess.run([binary, "capacity", "--json"], env=env,
                                        capture_output=True, text=True, timeout=30)
                self.assertEqual(result.returncode, 0, result.stderr)
                report = json.loads(result.stdout)["capacity"]
                failures = [s for s in report["unavailable"] if s.startswith("VM inventory:")]
                self.assertEqual(bool(failures), unavailable, report)
                if vm:
                    self.assertEqual(report["vms"], [{"vm": vm, "owner": "unknown"}])
                else:
                    self.assertFalse(report.get("vms"), report)


if __name__ == "__main__":
    unittest.main()
