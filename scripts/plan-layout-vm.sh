#!/bin/bash
# `make`-free VM check of the Plan pane layout in the REAL window (owner directive 2026-11-28: GUI work
# runs only in the Tart VM). Needs a DEBUG app built on the host (swiftpm.sh build -c debug). Stages the
# Harbor example fleet, runs the guest script, fetches the AX frame dump and runs plan_layout_check.py.
# Terminal in the VM must hold Accessibility (granted once; see docs/testing.md). Exit: checker status.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
vm="${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-commandem-tahoe27-qa}}"
. "$here/vm-load-gate.sh"; vm_load_gate "$vm" plan-layout-vm || exit $?
. "$here/vm-gate-guard.sh"; vm_gate_acquire "$vm" || exit 1
work="$(mktemp -d /private/tmp/plan-layout-vm.XXXXXX)"; trap 'rm -rf "$work"; vm_gate_release' EXIT
xcrun swiftc -O "$here/plan-layout-vm/axframes.swift" -o "$work/axframes" && codesign --force --sign - "$work/axframes" >/dev/null 2>&1 || { echo "plan-layout-vm: could not build axframes" >&2; exit 1; }
mkdir -p "$work/stage/plan-layout-vm"; cp "$here"/plan-layout-vm/*.sh "$work/stage/plan-layout-vm/"; cp "$work/axframes" "$work/stage/plan-layout-vm/"
guest_run="/Users/${COMMANDEM_VM_USER:-admin}/commandem-vm/run"
python3 "$here/cw_harbor_stage.py" "$work/cw" "$guest_run" >/dev/null || { echo "plan-layout-vm: could not stage the Harbor fleet" >&2; exit 1; }
out="${PLAN_LAYOUT_OUT:-$work/out}"; mkdir -p "$out"
"$here/vm-run.sh" --stage-extra "$work/cw/live-support" --stage-extra "$work/cw/cw-fleet" --stage-extra "$work/cw/cw-home" \
  --stage-extra "$work/stage/plan-layout-vm" --fetch "measure-out:$out" --run-timeout 600 -- bash ../plan-layout-vm/guest.sh
[ -f "$out/plan.dump.txt" ] || { echo "plan-layout-vm: no dump came back from the VM" >&2; exit 1; }
[ -n "${PLAN_LAYOUT_OUT:-}" ] && cp "$out/plan.dump.txt" "$PLAN_LAYOUT_OUT/" 2>/dev/null
python3 "$here/plan_layout_check.py" "$out/plan.dump.txt"
