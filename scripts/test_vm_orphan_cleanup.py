import os
from pathlib import Path
import subprocess
import tempfile
import unittest

ROOT = Path(__file__).resolve().parent

class OrphanCleanupTests(unittest.TestCase):
    def test_orphan_locked_and_foreign(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            binary = root / "bin"
            binary.mkdir()
            (binary / "tart").write_text("""#!/bin/bash
case "$1" in
list) printf 'Source Name Size State\nlocal commandem-orphan 10 running\nlocal commandem-locked 10 running\nlocal sequoia-qa 10 running\nlocal foreign 10 running\nlocal commandem-owned 10 running\nlocal commandem-ssh 10 running\nlocal commandem-interactive 10 running\n';;
ip) if [ "$2" = commandem-owned ]; then echo 192.0.2.2; elif [ "$2" = commandem-ssh ]; then echo 192.0.2.3; else echo 192.0.2.1; fi;;
stop) echo "$2" >> "$STOP_LOG";;
esac
""")
            (binary / "ps").write_text("""#!/bin/bash
printf '%s 1 /bin/bash scripts/live-snapshots-vm.sh\n' "$STARTER_PID"
printf ' 12 1 /bin/bash scripts/vm-run.sh --env COMMANDEM_TEST_VM=commandem-owned\n 13 1 ssh admin@192.0.2.3\n 14 1 tart run commandem-orphan\n 15 20 tart run commandem-interactive\n 20 1 /bin/zsh\n'
""")
            for file in binary.iterdir():
                file.chmod(0o755)
            (root / "commandem-vm-gate-commandem-locked.lock").mkdir()
            env = dict(os.environ, PATH=str(binary) + os.pathsep + os.environ["PATH"],
                       VM_GATE_LOCK_DIR=str(root), STOP_LOG=str(root / "stopped"))
            helper = ROOT / "vm-orphan-cleanup.sh"
            command = f'export STARTER_PID=$$; . "{helper}"; vm_cleanup_orphans' if helper.exists() else ":"
            result = subprocess.run(["bash", "-c", command], env=env, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            stopped = (root / "stopped").read_text().splitlines() if (root / "stopped").exists() else []
            self.assertEqual(stopped, ["commandem-orphan"])
            self.assertIn("no gate lock", result.stdout)

if __name__ == "__main__":
    unittest.main()
