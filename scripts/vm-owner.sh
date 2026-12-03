#!/bin/bash
# Source from scripts/vm-run.sh. Records who owns a running Tart VM so a VM whose
# runner died is visible (the Go reader is internal/vmowner; `commandem capacity`
# lists running VMs with owner alive or dead).
#
# Record: <support>/vm-owners/<vm>.<runner-pid>.json with the runner's pid, its
# `ps -o lstart=` start time (so a reused pid is not mistaken for the owner), a
# label, and COMMANDEM_SESSION_ID when set. The runner removes it on exit.
# Cross-lane claims are a separate record: `commandem vm lease` (internal/vmlease,
# <support>/vm-leases) says which lane intends to use a VM. The verb READS these
# runner records (a live one blocks a take and a reap-stop); take the lease first,
# then run vm-run.sh. Nothing here writes a lease.
# Support dir: COMMANDEM_SUPPORT_DIR, else COMMANDEM_HOME, else the macOS default.
vm_owner_dir() {
  local base="${COMMANDEM_SUPPORT_DIR:-${COMMANDEM_HOME:-$HOME/Library/Application Support/commandem}}"
  printf '%s/vm-owners' "$base"
}
# vm_owner_write VM LABEL REUSED(0|1) [PID]
vm_owner_write() {
  local vm="$1" label="$2" reused="${3:-0}" pid="${4:-$$}" dir started tmp
  dir="$(vm_owner_dir)"
  mkdir -p "$dir" 2>/dev/null || return 0
  # A VM this runner just booted is not a kept VM any more: drop a stale kept
  # record left by an earlier COMMANDEM_VM_KEEP=1 run of the same VM.
  if [ "$reused" != 1 ]; then
    local f
    for f in "$dir/$vm".*.json; do
      [ -f "$f" ] && grep -q '"kept": true' "$f" 2>/dev/null && rm -f "$f"
    done
  fi
  started="$(ps -o lstart= -p "$pid" 2>/dev/null | sed 's/^ *//;s/ *$//')"
  VM_OWNER_FILE="$dir/$vm.$pid.json"
  tmp="$VM_OWNER_FILE.tmp.$$"
  VM_NAME="$vm" VM_PID="$pid" VM_STARTED="$started" VM_LABEL="$label" VM_REUSED="$reused" \
    VM_SESSION="${COMMANDEM_SESSION_ID:-}" python3 -c '
import json, os
e = os.environ
rec = {"vm": e["VM_NAME"], "pid": int(e["VM_PID"]), "started": e["VM_STARTED"], "label": e["VM_LABEL"]}
if e["VM_SESSION"]: rec["session"] = e["VM_SESSION"]
if e["VM_REUSED"] == "1": rec["reused"] = True
print(json.dumps(rec))' > "$tmp" 2>/dev/null && mv "$tmp" "$VM_OWNER_FILE" || { rm -f "$tmp"; VM_OWNER_FILE=""; }
  return 0
}
vm_owner_remove() {
  [ -n "${VM_OWNER_FILE:-}" ] && rm -f "$VM_OWNER_FILE"
  VM_OWNER_FILE=""
  return 0
}
# vm_owner_keep: COMMANDEM_VM_KEEP=1 left the VM running on purpose. Mark this
# runner's record kept and leave it in place so the orphan cleanup and
# `commandem capacity` read it as owned, not abandoned.
vm_owner_keep() {
  [ -n "${VM_OWNER_FILE:-}" ] && [ -f "$VM_OWNER_FILE" ] || return 0
  local tmp="$VM_OWNER_FILE.tmp.$$"
  VM_FILE="$VM_OWNER_FILE" python3 -c '
import json, os
p = os.environ["VM_FILE"]
rec = json.load(open(p))
rec["kept"] = True
print(json.dumps(rec))' > "$tmp" 2>/dev/null && mv "$tmp" "$VM_OWNER_FILE" || rm -f "$tmp"
  VM_OWNER_FILE=""
  return 0
}
