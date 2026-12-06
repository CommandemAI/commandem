#!/bin/bash
# `make update-path-test-vm`: the Sparkle update-path check (A updates itself to B from a
# signed loopback feed; a wrongly signed B is refused) inside the Tart VM, headless, so the
# throwaway app never launches on the owner's desktop (directive 2026-11-28).
#
#   host: load gate -> update-path-test.sh --prepare (package A and B ad hoc, sign the good feed
#   with a throwaway key whose public half is baked into the apps; no keychain, nothing launched)
#   -> vm-run.sh --bare -> guest update-path-test-guest.sh -> fetch -> verdict.
# Needs a built app: menubar/build.sh release (default menubar/.build/Commandem.app, or APP=path).
# Exit 0 only when the guest printed both PASS lines and no FAIL. 75 = load/VM gate refused
# (inconclusive); 70 = harness could not run (never a pass).
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
vm="${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-commandem-tahoe27-qa}}"
app="${1:-${APP:-$repo/menubar/.build/Commandem.app}}"
[ -d "$app" ] || { echo "commandem: update-path-test-vm FAILED: no app at $app. Build it first: ./menubar/build.sh release" >&2; exit 70; }
. "$here/vm-load-gate.sh"
vm_load_gate "$vm" update-path-test-vm || exit $?
. "$here/vm-orphan-cleanup.sh"; vm_cleanup_orphans
. "$here/vm-gate-guard.sh"
export VM_GATE_PGREP_PATTERN='scripts/(live-snapshots-vm|swift-test-batch-vm|soak-vm|packaged-install-check-vm|update-path-test-vm)\.sh'
vm_gate_acquire "$vm" || exit 1
work="$(mktemp -d /tmp/commandem-uptest-vm.XXXXXX)"
trap 'rm -rf "$work"; vm_gate_release' EXIT
"$here/update-path-test.sh" --prepare "$work/uptest" --throwaway-key --app "$app" || { echo "commandem: update-path-test-vm FAILED (harness): host-side prepare failed" >&2; exit 70; }
out="${UPTEST_OUT:-$repo/menubar/.update-path-vm}"
rm -rf "$out"; mkdir -p "$out"
"$here/vm-run.sh" --bare --share "xcode:${XCODE_APP:-/Applications/Xcode.app}:ro" --stage-extra "$work/uptest" --run-timeout "${UPTEST_VM_TIMEOUT:-900}" --fetch "uptest-out:$out" -- ./scripts/update-path-test-guest.sh
rc=$?
res="$out/result.txt"
if [ ! -f "$res" ]; then echo "commandem: update-path-test-vm FAILED (harness): no result.txt came back from the VM" >&2; exit 70; fi
grep -E '^(PASS|FAIL)' "$res"
if [ $rc -eq 0 ] && grep -q '^PASS  positive' "$res" && grep -q '^PASS  negative' "$res" && ! grep -q '^FAIL' "$res"; then
  echo "commandem: update-path-test-vm PASSED (guest exit 0; logs in $out)"; exit 0
fi
echo "commandem: update-path-test-vm FAILED (guest exit $rc; logs in $out)" >&2
[ $rc -eq 0 ] && rc=1
exit $rc
