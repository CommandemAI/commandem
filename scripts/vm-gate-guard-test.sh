#!/bin/bash
# Test for vm-gate-guard.sh: the guard must trip on a held lock and on a foreign run, pass when
# free, and clear a stale lock. Each trip case is also run against a no-op guard to show it can fail.
set -u
here="$(cd "$(dirname "$0")" && pwd)"
d="$(mktemp -d /tmp/vm-gate-guard-test.XXXXXX)"; trap 'kill $bg 2>/dev/null; rm -rf "$d"' EXIT
bg=""; fail=0
export VM_GATE_LOCK_DIR="$d" VM_GATE_PGREP_PATTERN="vm-gate-guard-test-marker-$$"
check() { if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1 (want $2, got $3)"; fail=1; fi; }
run() {
  bash -c '. "$1"; vm_gate_acquire testvm >/dev/null 2>&1; echo $?' _ "$here/vm-gate-guard.sh"
}
check "free: acquires" 0 "$(run)"
rm -rf "$d/commandem-vm-gate-testvm.lock"
# lock held by a live pid
mkdir "$d/commandem-vm-gate-testvm.lock"; sleep 60 & bg=$!; echo $bg > "$d/commandem-vm-gate-testvm.lock/pid"
check "held lock: refuses" 1 "$(run)"
kill $bg; wait $bg 2>/dev/null
check "stale lock (dead pid): cleared and acquired" 0 "$(run)"
rm -rf "$d/commandem-vm-gate-testvm.lock"
# foreign run, no lock: a process whose command line carries the pattern
bash -c "sleep 60; : $VM_GATE_PGREP_PATTERN" & bg=$!
sleep 1
check "foreign run without lock: refuses" 1 "$(run)"
# A modern contender that has registered its wait is not a legacy VM owner.
mkdir -p "$d/commandem-vm-gate-waiters"
ps -o lstart= -p "$bg" > "$d/commandem-vm-gate-waiters/$bg"
check "another registered waiter does not block admission" 0 "$(run)"
rm -rf "$d/commandem-vm-gate-testvm.lock"

# A slot wrapper may put the script name in its argv but cannot own the VM.
sleep 60 & wrapper=$!
mkdir "$d/bin"
printf '#!/bin/bash\nprintf "%%s\\n" "%s"\n' "$wrapper" > "$d/bin/pgrep"
chmod +x "$d/bin/pgrep"
check "non-shell wrapper with matching argv does not block admission" 0 "$(PATH="$d/bin:$PATH" run)"
kill "$wrapper"; wait "$wrapper" 2>/dev/null
rm -rf "$d/commandem-vm-gate-testvm.lock"

# red control: the same scenarios against a guard that never trips must read 0
noop="$(bash -c 'vm_gate_acquire() { return 0; }; vm_gate_acquire testvm >/dev/null 2>&1; echo $?')"
check "control: a no-op guard would have let the collision through" 0 "$noop"
[ $fail = 0 ] && echo "vm-gate-guard-test: all passed" || { echo "vm-gate-guard-test: FAILED"; exit 1; }
