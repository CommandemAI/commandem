#!/usr/bin/env python3
"""Reclaim Commandem test VMs only after proving their gate has no owner."""
import os
from pathlib import Path
import re
import shlex
import subprocess

NAME = re.compile(r"commandem-[a-zA-Z0-9_-]+$")
LOCK_ROOT = Path(os.environ.get("VM_GATE_LOCK_DIR", "/tmp"))

def run(args):
    return subprocess.run(args, check=True, capture_output=True, text=True, timeout=10).stdout

def processes():
    rows = []
    for line in run(["ps", "-axo", "pid=,ppid=,command="]).splitlines():
        fields = line.split(None, 2)
        if len(fields) != 3 or not fields[0].isdigit() or not fields[1].isdigit():
            raise ValueError("process inventory is incomplete")
        rows.append((int(fields[0]), int(fields[1]), shlex.split(fields[2])))
    if not rows:
        raise ValueError("process inventory is empty")
    return rows

def owner_present(rows, vm, ip):
    live_pids = {pid for pid, _, _ in rows}
    for pid, parent, args in rows:
        if pid in (os.getpid(), os.getppid()):
            continue
        names = [Path(arg).name for arg in args]
        if "tart" in names and "run" in args and vm in args and parent > 1 and parent in live_pids:
            return True
        if "vm-run.sh" in names or "live-snapshots-vm.sh" in names:
            declared = [arg.split("=", 1)[-1] for arg in args if "commandem-" in arg and NAME.fullmatch(arg.split("=", 1)[-1])]
            if not declared or vm in declared:
                return True
        if "ssh" in names and any(arg == ip or arg.endswith("@" + ip) for arg in args):
            return True
    return False

def cleanup():
    try:
        listing = run(["tart", "list"])
        processes()  # Refuse all cleanup when the census is unavailable.
    except (OSError, ValueError, subprocess.SubprocessError) as error:
        print(f"commandem: VM cleanup skipped: {type(error).__name__}")
        return
    for line in listing.splitlines():
        fields = line.split()
        if len(fields) < 3 or fields[0] != "local" or fields[-1] != "running":
            continue
        vm = fields[1]
        if not NAME.fullmatch(vm):
            continue
        lock = LOCK_ROOT / f"commandem-vm-gate-{vm}.lock"
        # Even a stale gate lock belongs to the gate's recovery path.
        if lock.exists() or lock.is_symlink():
            continue
        try:
            lock.mkdir()
        except OSError:
            continue
        pidfile = lock / "pid"
        try:
            pidfile.write_text(str(os.getpid()) + "\n")
            ip = run(["tart", "ip", vm]).strip()
            if not re.fullmatch(r"[0-9a-fA-F:.]+", ip):
                print(f"commandem: VM cleanup kept {vm}: guest IP is unavailable")
                continue
            if owner_present(processes(), vm, ip):
                continue
            # The lock prevents a new cooperating gate from starting.
            # tart run itself is the orphan's VM process, not its gate owner.
            run(["tart", "stop", vm])
            print(f"commandem: VM cleanup stopped {vm}: no gate lock or live vm-run/SSH owner")
        except (OSError, ValueError, subprocess.SubprocessError) as error:
            print(f"commandem: VM cleanup unqualified for {vm}: owner check or stop failed ({type(error).__name__})")
        finally:
            try:
                if pidfile.read_text().strip() == str(os.getpid()):
                    pidfile.unlink()
                    lock.rmdir()
            except OSError:
                pass

if __name__ == "__main__":
    cleanup()
