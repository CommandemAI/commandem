#!/bin/bash
# `make packaged-install-check-vm VM=commandem-sonoma-qa [APP=path/to/Commandem.app|.zip]`:
# the packaged-app install check (RC runbook gates 9 and 10, flag F2) on an older-macOS QA
# VM, headless, so the owner's desktop is never touched (directive 2026-11-28).
#   boot headless -> copy the built .app in -> record sw_vers -> install to /Applications ->
#   codesign verify -> launch in the guest GUI session -> stay alive -> quit gracefully ->
#   record the app's exit status and any new crash report.
# Exit 0 only when every step passed. Exit 75 = refused by the load/VM gate (inconclusive).
# Only ONE QA VM can run at a time while another lane's VM holds the second slot: the gate
# refuses a third running VM rather than waiting forever (COMMANDEM_VM_GATE_WAIT to wait).
#
# Knobs: RUNS=N (repeat the smoke N times in one boot), ISOLATE_SUPPORT=1 (private support dir for
# the app), HANG_RECOVER_OFF=1, RUN_TAG=x (suffix for the output dir).
# PLANT=preexisting: positive control, a first instance is started with `open` and not stopped;
# the check must go red with "exited by itself" (a handoff to the first instance).
# PLANT=corrupt-bundle: the staged copy of the app has its executable overwritten with
# garbage. The check MUST go red; with PLANT set the script exits 0 only if it did.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
vm="${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-commandem-sonoma-qa}}"
app="${1:-${APP:-$repo/menubar/.build/Commandem.app}}"
. "$here/vm-load-gate.sh"
vm_load_gate "$vm" packaged-install-check-vm || exit $?
. "$here/vm-orphan-cleanup.sh"; vm_cleanup_orphans
. "$here/vm-gate-guard.sh"
export VM_GATE_PGREP_PATTERN='scripts/(live-snapshots-vm|swift-test-batch-vm|soak-vm|packaged-install-check-vm)\.sh'
vm_gate_acquire "$vm" || exit 1
work="$(mktemp -d /tmp/commandem-pkg-check.XXXXXX)"
trap 'rm -rf "$work"; vm_gate_release' EXIT
case "$app" in
  *.zip) ditto -x -k "$app" "$work/unzip" || { echo "commandem: packaged-install-check FAILED: could not unzip $app" >&2; exit 1; }
         app="$(ls -d "$work"/unzip/*.app 2>/dev/null | head -1)" ;;
esac
[ -d "$app/Contents/MacOS" ] || { echo "commandem: packaged-install-check FAILED: no app bundle at '$app' (build one: ./menubar/build.sh release, or make package)" >&2; exit 1; }
mkdir -p "$work/payload" "$work/out"
ditto "$app" "$work/payload/Commandem.app" || exit 1
if [ "${PLANT:-}" = corrupt-bundle ]; then
  exe="$(ls "$work"/payload/Commandem.app/Contents/MacOS/* | head -1)"
  printf 'planted corruption, not a Mach-O\n' > "$exe"
  echo "commandem: PLANT=corrupt-bundle: overwrote $(basename "$exe") in the staged copy"
fi
# One output dir per VM and mode, so a control never overwrites the evidence of the run before it.
out="${PKGCHECK_OUT:-$repo/menubar/.pkg-check-vm/$vm${PLANT:+-$PLANT}${RUN_TAG:+-$RUN_TAG}}"
rm -rf "$out"; mkdir -p "$out"
start=$SECONDS
envargs=()
for k in RUNS ISOLATE_SUPPORT HANG_RECOVER_OFF SKIP_LOGIN_ITEM_DISABLE KEEP_INSTALLED; do [ -n "${!k:-}" ] && envargs+=(--env "$k=${!k}"); done
[ "${PLANT:-}" = preexisting ] && envargs+=(--env "PREEXISTING=1")
"$here/vm-run.sh" --bare ${envargs[@]+"${envargs[@]}"} --stage-extra "$work/payload" --run-timeout $((300 + ${RUNS:-1} * 120)) --fetch "pkg-out:$out" -- ./scripts/packaged-install-guest.sh
rc=$?
echo "commandem: packaged-install-check run took $((SECONDS - start))s on $vm (guest exit $rc)"
[ -f "$out/sw_vers.txt" ] && { echo "commandem: guest macOS:"; sed 's/^/  /' "$out/sw_vers.txt"; }
[ -f "$out/result.txt" ] && sed 's/^/  guest: /' "$out/result.txt"
if [ -n "${PLANT:-}" ]; then
  # Red for the RIGHT reason: the guest reached a verdict (a FAIL line), not a harness failure (exit 70).
  if [ $rc -ne 0 ] && [ $rc -ne 70 ] && grep -qE '^FAIL (codesign|launch|quit|crash)' "$out/result.txt" 2>/dev/null; then
    echo "commandem: CONTROL $PLANT PASSED: the check went red (guest exit $rc) on the planted bundle: $(grep -E '^FAIL' "$out/result.txt" | head -1)"; exit 0
  fi
  echo "commandem: CONTROL $PLANT FAILED: the planted bundle passed the install check" >&2; exit 1
fi
if [ $rc -eq 0 ]; then echo "commandem: packaged-install-check PASS on $vm"; exit 0; fi
echo "commandem: packaged-install-check FAIL on $vm (guest exit $rc); see $out" >&2
exit 1
