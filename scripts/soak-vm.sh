#!/bin/bash
# `make soak-vm`: the interaction soak (LiveSoak) inside the Tart VM, headless, so the
# owner's desktop is never touched (directive 2026-11-28). Mirrors live-snapshots-vm.sh:
# load gate, one gate run per VM, copy the debug app in, run scripts/soak-guest.sh, copy
# soak.log and render_storms.log out, print the verdict. PASS needs the explicit
# "commandem-soak: PASS" line; anything else is red. Exit 75 = refused by the load/VM gate.
#
# Builds on the host after acquiring the VM gate (no activation).
# Knobs: SOAKSECS (default 90), SOAKSESSIONS (40), SOAKSECOND (diff), SOAKDIR_VM (output dir),
#        SOAK_PLANT=nopass (control: the guest verdict must go red; exit 0 only if it did).
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
vm="${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-commandem-tahoe27-qa}}"
. "$here/vm-gate-guard.sh"
# Cleanup must be armed before acquisition: resume can wait after taking the VM lock.
trap vm_gate_release EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
# Neither load admission nor VM ownership waits may consume build capacity.
vm_gate_slot yield || exit 1
. "$here/vm-load-gate.sh"
vm_load_gate "$vm" soak-vm || exit $?
. "$here/vm-orphan-cleanup.sh"; vm_cleanup_orphans
export VM_GATE_PGREP_PATTERN='scripts/(live-snapshots-vm|swift-test-batch-vm|soak-vm|packaged-install-check-vm)\.sh'
vm_gate_acquire "$vm" || exit 1
seed=""; trap 'rm -rf "$seed"; vm_gate_release' EXIT
# Acquire the VM gate before compiling: another run must finish before this
# build consumes host capacity or replaces the products that run is using.
( cd "$repo/menubar" && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all commandem slot run --label vm-swift-build -- ./swiftpm.sh build -c debug ) || exit $?
out="${SOAKDIR_VM:-$repo/menubar/.soak-vm}"
rm -rf "$out"; mkdir -p "$out"
seed="$(mktemp -d /tmp/commandem-soak-seed.XXXXXX)"
guest_support="/Users/${COMMANDEM_VM_USER:-admin}/commandem-vm/run/soak-support"
"$here/soak-seed-registry.sh" "$seed/soak-support" >/dev/null || { echo "commandem: soak-vm FAILED: could not seed the fixture registry" >&2; exit 1; }
sed -i '' "s|$seed/soak-support|$guest_support|g" "$seed"/soak-support/projects/*.toml
secs="${SOAKSECS:-90}"
envargs=(--env "SOAKSECS=$secs" --env "SOAKSESSIONS=${SOAKSESSIONS:-40}" --env "SOAKSECOND=${SOAKSECOND:-diff}")
[ -n "${SOAK_PLANT:-}" ] && envargs+=(--env "SOAK_PLANT=$SOAK_PLANT")
start=$SECONDS
"$here/vm-run.sh" --stage-extra "$seed/soak-support" --run-timeout $((secs + 400)) "${envargs[@]}" --fetch "soak-out:$out" -- ./scripts/soak-guest.sh
rc=$?
echo "commandem: soak-vm run took $((SECONDS - start))s (guest exit $rc)"
log="$out/soak.log"
[ -f "$log" ] || { echo "commandem: soak-vm FAILED: no soak.log came back from the VM (see the vm-run message above)" >&2; exit 1; }
grep -E "commandem-soak:" "$log" || true
pass=0; [ $rc -eq 0 ] && grep -q "commandem-soak: PASS" "$log" && pass=1
if [ "${SOAK_PLANT:-}" = nopass ]; then
  if [ $pass = 0 ]; then echo "commandem: CONTROL soak-nopass PASSED: the planted run was red (guest exit $rc, no PASS line)"; exit 0; fi
  echo "commandem: CONTROL soak-nopass FAILED: the planted run still read as PASS" >&2; exit 1
fi
if [ $pass = 1 ]; then echo "commandem: soak-vm PASS"; exit 0; fi
if grep -qE "STALL detected|HANG main" "$out/render_storms.log" 2>/dev/null; then
  echo "commandem: soak-vm FAIL -- reproduced main-thread trouble:" >&2
  grep -hE "STALL detected|HANG main|HANG auto-restart" "$out/render_storms.log" | tail -3 >&2
else
  echo "commandem: soak-vm FAIL (guest exit $rc; a pass REQUIRES the explicit PASS line)" >&2
fi
exit 1
