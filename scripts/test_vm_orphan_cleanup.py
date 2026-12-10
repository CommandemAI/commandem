import json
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

class OwnerRecordTests(unittest.TestCase):
    """The cleanup reads the vm-owners records vm-run.sh writes."""

    def run_cleanup(self, records, running, census=""):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            binary = root / "bin"
            binary.mkdir()
            listing = "".join(f"local {vm} 10 running\\n" for vm in running)
            (binary / "tart").write_text(f"""#!/bin/bash
case "$1" in
list) printf 'Source Name Size State\\n{listing}';;
ip) echo 192.0.2.1;;
stop) echo "$2" >> "$STOP_LOG";;
esac
""")
            # lstart= queries answer from ALIVE ("pid=started" lines); anything else is the census.
            (binary / "ps").write_text(f"""#!/bin/bash
case "$*" in
*lstart=*) pid="${{@: -1}}"; grep "^$pid=" "$ALIVE" | cut -d= -f2-; [ -n "$(grep "^$pid=" "$ALIVE")" ];;
*) cat "$CENSUS";;
esac
""")
            for file in binary.iterdir():
                file.chmod(0o755)
            owners = root / "support" / "vm-owners"
            owners.mkdir(parents=True)
            census_file = root / "census"
            census_file.write_text(census)
            alive = root / "alive"
            alive.write_text("777=Sun Nov 29 10:00:00 2026\n")
            for name, rec in records.items():
                (owners / name).write_text(json.dumps(rec))
            env = dict(os.environ, PATH=str(binary) + os.pathsep + os.environ["PATH"],
                       VM_GATE_LOCK_DIR=str(root), STOP_LOG=str(root / "stopped"),
                       COMMANDEM_SUPPORT_DIR=str(root / "support"), ALIVE=str(alive), CENSUS=str(census_file))
            result = subprocess.run(["python3", str(ROOT / "vm-orphan-cleanup.py")], env=env, text=True, capture_output=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            stopped = (root / "stopped").read_text().split() if (root / "stopped").exists() else []
            return sorted(stopped), result.stdout

    def test_unrelated_unbalanced_quote_does_not_abort_cleanup(self):
        stopped, _ = self.run_cleanup({}, ["commandem-orphan"],
                                      " 1 0 /sbin/launchd\n 10 1 editor unfinished'\n")
        self.assertEqual(stopped, ["commandem-orphan"])

    def test_ambiguous_owner_still_prevents_cleanup(self):
        stopped, _ = self.run_cleanup({}, ["commandem-orphan"],
                                      " 1 0 /sbin/launchd\n 10 1 tart run commandem-orphan'\n")
        self.assertEqual(stopped, [])

    def test_kept_and_owned_vms_are_never_stopped(self):
        census = " 1 0 /sbin/launchd\n"
        records = {
            "commandem-kept.5.json": {"vm": "commandem-kept", "pid": 5, "started": "gone", "kept": True},
            "commandem-owned.777.json": {"vm": "commandem-owned", "pid": 777, "started": "Sun Nov 29 10:00:00 2026"},
            "commandem-dead.6.json": {"vm": "commandem-dead", "pid": 6, "started": "gone"},
            # pid 777 is alive but is a different process now: pid reuse is a dead owner.
            "commandem-reused.777.json": {"vm": "commandem-reused", "pid": 777, "started": "another start"},
        }
        running = ["commandem-kept", "commandem-owned", "commandem-dead", "commandem-reused", "commandem-bare"]
        stopped, out = self.run_cleanup(records, running, census)
        self.assertEqual(stopped, ["commandem-bare", "commandem-dead", "commandem-reused"], out)

    def test_vm_without_a_record_falls_back_to_the_census(self):
        # No record: the process census decides, as before.
        stopped, out = self.run_cleanup({}, ["commandem-x"], " 1 0 /sbin/launchd\n")
        self.assertEqual(stopped, ["commandem-x"], out)


class VmRunKeepTests(unittest.TestCase):
    def test_keep_leaves_a_kept_owner_record(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            bindir = root / "bin"
            bindir.mkdir()
            (bindir / "tart").write_text(f"""#!/bin/bash
case "$1" in
list) if [ -e {root}/booted ]; then s=running; else s=stopped; fi; printf 'Source Name Size State\\nlocal vm-fixture 10 %s\\n' "$s";;
run) touch {root}/booted; exec sleep 25;;
ip) echo 192.0.2.9;;
stop) echo stop >> {root}/stops;;
esac
""")
            (bindir / "ssh").write_text("#!/bin/bash\nexit 1\n")
            (bindir / "load").write_text('#!/bin/bash\necho "{ 0.0 0.0 0.0 }"\n')
            for f in bindir.iterdir():
                f.chmod(0o755)
            env = dict(os.environ, PATH=f"{bindir}:{os.environ['PATH']}", COMMANDEM_SUPPORT_DIR=str(root / "support"),
                       COMMANDEM_QA_VM="vm-fixture", COMMANDEM_VM_LOADAVG_CMD="load",
                       VM_GATE_LOCK_DIR=temp, COMMANDEM_VM_SSH_TIMEOUT="2", COMMANDEM_VM_KEEP="1", COMMANDEM_VM_KEY="")
            env.pop("COMMANDEM_SLOT_CONTROL", None)
            r = subprocess.run(["bash", str(ROOT / "vm-run.sh"), "--", "true"], env=env, text=True, capture_output=True, timeout=90)
            self.assertEqual(r.returncode, 70, r.stdout + r.stderr)
            self.assertFalse((root / "commandem-vm-gate-vm-fixture.lock").exists())
            self.assertFalse((root / "stops").exists(), "COMMANDEM_VM_KEEP=1 must not stop the VM")
            recs = [json.loads(f.read_text()) for f in (root / "support" / "vm-owners").glob("*.json")]
            self.assertEqual([(x["vm"], x.get("kept")) for x in recs], [("vm-fixture", True)], recs)


if __name__ == "__main__":
    unittest.main()
