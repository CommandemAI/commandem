#!/usr/bin/env python3
"""Reclaim Commandem test VMs only after proving their gate has no owner."""
import json
import os
from pathlib import Path
import re
import shlex
import subprocess

NAME = re.compile(r"commandem-[a-zA-Z0-9_-]+$")
LOCK_ROOT = Path(os.environ.get("VM_GATE_LOCK_DIR", "/tmp"))

def support_dir():
    # Same resolution as scripts/vm-owner.sh.
    base = os.environ.get("COMMANDEM_SUPPORT_DIR") or os.environ.get("COMMANDEM_HOME")
    return Path(base) if base else Path.home() / "Library" / "Application Support" / "commandem"

def run(args):
    return subprocess.run(args, check=True, capture_output=True, text=True, timeout=10).stdout

def processes():
    rows = []
    for line in run(["ps", "-axo", "pid=,ppid=,command="]).splitlines():
        fields = line.split(None, 2)
        if len(fields) != 3 or not fields[0].isdigit() or not fields[1].isdigit():
            raise ValueError("process inventory is incomplete")
        command = fields[2]
        try:
            args = shlex.split(command)
        except ValueError:
            # ps prints flattened argv, not a shell command. A literal quote
            # in an unrelated process must not invalidate the whole census.
            # Keep failing closed if the row could identify a VM owner.
            if any(name in command for name in ("tart", "ssh", "vm-run.sh", "live-snapshots-vm.sh")):
                raise ValueError("could not parse a potential VM owner") from None
            args = []
        rows.append((int(fields[0]), int(fields[1]), args))
    if not rows:
        raise ValueError("process inventory is empty")
    return rows

def pid_started(pid):
    """`ps -o lstart=` for a pid, or None when it is not running."""
    try:
        out = run(["ps", "-o", "lstart=", "-p", str(pid)]).strip()
    except subprocess.CalledProcessError:
        return None  # ps exits 1 for a pid that is gone
    return out or None

def recorded_owner(vm):
    """The owner records vm-run.sh writes (scripts/vm-owner.sh, internal/vmowner).

    Returns None when the VM has no record, else True when a record names a
    live owner (same pid and start time) or says the VM was kept on purpose
    (COMMANDEM_VM_KEEP=1), else False (every recorded owner is gone).
    """
    records = []
    owners = support_dir() / "vm-owners"
    try:
        names = sorted(owners.glob(f"{vm}.*.json"))
    except OSError:
        return None
    for path in names:
        try:
            rec = json.loads(path.read_text())
        except (OSError, ValueError):
            continue
        if isinstance(rec, dict) and rec.get("vm") == vm and isinstance(rec.get("pid"), int) and rec["pid"] > 0:
            records.append(rec)
    if not records:
        return None
    for rec in records:
        if rec.get("kept") is True:
            return True
        started = pid_started(rec["pid"])
        if started is not None and started == rec.get("started"):
            return True
    return False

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
            # One ownership mechanism: the owner records. The process census
            # only decides for a VM nobody recorded (started by hand or by an
            # older runner); it never lowers the protection a record gives.
            recorded = recorded_owner(vm)
            if recorded is True:
                continue
            if recorded is None and owner_present(processes(), vm, ip):
                continue
            # The lock prevents a new cooperating gate from starting.
            # tart run itself is the orphan's VM process, not its gate owner.
            run(["tart", "stop", vm])
            print(f"commandem: VM cleanup stopped {vm}: no gate lock and no live or kept owner")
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
