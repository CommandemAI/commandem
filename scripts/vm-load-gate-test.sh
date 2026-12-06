#!/bin/bash
# Test for vm-load-gate.sh with a FAKE load source (no VM, no tart):
#  1. COMMANDEM_VM_GATE_WAIT waits for a load that drops, then passes;
#  2. a load that never drops refuses with exit 75 after the wait, and the message says why;
#  3. no wait refuses at once;
#  4. every script that boots a VM calls vm_load_gate (the pass-through gap that let
#     live-snapshots-vm skip the wait setting).
set -u
here="$(cd "$(dirname "$0")" && pwd)"
d="$(mktemp -d /tmp/vm-load-gate-test.XXXXXX)"; trap 'rm -rf "$d"' EXIT
fail=0
check() { if [ "$2" = "$3" ]; then echo "ok   $1"; else echo "FAIL $1 (want $2, got $3)"; fail=1; fi; }
# Fake load source: first N reads return 30, then 3. A fake tart reports no running VM.
mkdir -p "$d/bin"; printf '#!/bin/sh\nexit 0\n' > "$d/bin/tart"; chmod +x "$d/bin/tart"
cat > "$d/load.sh" <<'LOAD'
#!/bin/bash
n=$(cat "$FAKE_LOAD_DIR/n" 2>/dev/null || echo 0); echo $((n+1)) > "$FAKE_LOAD_DIR/n"
if [ "$n" -lt "$FAKE_LOAD_HIGH_READS" ]; then echo "{ 30.00 29.00 28.00 }"; else echo "{ 3.00 3.00 3.00 }"; fi
LOAD
chmod +x "$d/load.sh"
run() { ( export PATH="$d/bin:$PATH" FAKE_LOAD_DIR="$d" COMMANDEM_VM_LOADAVG_CMD="$d/load.sh" COMMANDEM_VM_GATE_POLL=1 "$@"
  rm -f "$d/n"; . "$here/vm-load-gate.sh"; vm_load_gate testvm gate-test 2>"$d/err"; echo $? ); }
check "low load passes" 0 "$(run FAKE_LOAD_HIGH_READS=0 COMMANDEM_VM_GATE_WAIT=0)"
check "high load, no wait: refuses 75" 75 "$(run FAKE_LOAD_HIGH_READS=99 COMMANDEM_VM_GATE_WAIT=0)"
check "high load drops within the wait: passes" 0 "$(run FAKE_LOAD_HIGH_READS=2 COMMANDEM_VM_GATE_WAIT=30)"
s=$SECONDS
check "load never drops: refuses 75 after the wait" 75 "$(run FAKE_LOAD_HIGH_READS=999 COMMANDEM_VM_GATE_WAIT=3)"
[ $((SECONDS - s)) -ge 3 ] && echo "ok   waited the full setting" || { echo "FAIL did not wait the full setting"; fail=1; }
grep -q "load 30.00 is at or above the limit 14" "$d/err" && grep -q "waited" "$d/err" && echo "ok   message names load, limit and wait" || { echo "FAIL message: $(cat "$d/err")"; fail=1; }
for f in "$here"/*-vm.sh; do
  grep -q "vm_load_gate" "$f" && echo "ok   $(basename "$f") calls vm_load_gate" || { echo "FAIL $(basename "$f") never calls vm_load_gate"; fail=1; }
done
[ $fail = 0 ] && echo "vm-load-gate-test: all passed" || { echo "vm-load-gate-test: FAILED"; exit 1; }
