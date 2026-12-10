"""scripts/vm-run.sh records an owner per VM and removes it on exit.

Part 1 drives the helper directly. Part 2 runs the real vm-run.sh with a fake
tart (VM already running under a fixed-guest lease) and a fake ssh that fails, and checks the record
existed while the script ran (the fake ssh copies it aside) and is gone after
the script exits with its harness failure.
"""
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest

SCRIPTS = Path(__file__).resolve().parent


class VmOwnerTests(unittest.TestCase):
    def test_helper_writes_and_removes_record(self):
        with tempfile.TemporaryDirectory() as temp:
            env = dict(os.environ, COMMANDEM_SUPPORT_DIR=temp, COMMANDEM_SESSION_ID="sess-9")
            script = f'. "{SCRIPTS}/vm-owner.sh"; vm_owner_write vm-x lane-label 1; cat "$VM_OWNER_FILE"; vm_owner_remove; ls "{temp}/vm-owners"'
            r = subprocess.run(["bash", "-c", script], env=env, text=True, capture_output=True)
            self.assertEqual(r.returncode, 0, r.stderr)
            rec = json.loads(r.stdout.splitlines()[0])
            self.assertEqual((rec["vm"], rec["label"], rec["session"], rec["reused"]), ("vm-x", "lane-label", "sess-9", True))
            self.assertGreater(rec["pid"], 0)
            self.assertTrue(rec["started"])
            self.assertEqual(r.stdout.splitlines()[1:], [])  # removed

    def test_vm_run_records_owner_while_running_and_cleans_up(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            bindir = root / "bin"
            bindir.mkdir()
            seen = root / "seen"
            (bindir / "tart").write_text('#!/bin/bash\ncase "$1" in list) printf "Source Name Size State\\nlocal vm-fixture 10 running\\n";; ip) echo 192.0.2.9;; esac\n')
            (bindir / "ssh").write_text(f'#!/bin/bash\ncp {root}/support/vm-owners/*.json {seen} 2>/dev/null\nexit 1\n')
            for f in bindir.iterdir():
                f.chmod(0o755)
            env = dict(os.environ, PATH=f"{bindir}:{os.environ['PATH']}", COMMANDEM_SUPPORT_DIR=str(root / "support"),
                       COMMANDEM_TEST_VM="vm-fixture", COMMANDEM_VM_SSH_TIMEOUT="2", COMMANDEM_SESSION_ID="sess-7",
                       COMMANDEM_VM_KEY="", VM_GATE_LOCK_DIR=temp,
                       VM_GATE_PGREP_PATTERN="fake-vm-owner-pattern-does-not-match")
            env.pop("COMMANDEM_SLOT_CONTROL", None)
            env.pop("COMMANDEM_VM_GATE_WAIT", None)
            script = '''
source "$1/vm-gate-guard.sh"
trap vm_gate_release EXIT
vm_gate_acquire vm-fixture || exit
"$1/vm-run.sh" -- true
'''
            r = subprocess.run(["bash", "-c", script, "_", str(SCRIPTS)],
                               env=env, text=True, capture_output=True, timeout=60)
            self.assertEqual(r.returncode, 70, r.stdout + r.stderr)
            self.assertTrue(seen.exists(), "no owner record existed while vm-run.sh ran")
            rec = json.loads(seen.read_text())
            self.assertEqual((rec["vm"], rec["session"], rec["reused"]), ("vm-fixture", "sess-7", True))
            left = list((root / "support" / "vm-owners").glob("*.json"))
            self.assertEqual(left, [], "owner record left behind after exit")


if __name__ == "__main__":
    unittest.main()
