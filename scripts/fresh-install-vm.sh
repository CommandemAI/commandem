#!/bin/bash
# `scripts/fresh-install-vm.sh [APP=path/to/Commandem.app|.zip|.dmg]`: the release gate
# "fresh-account install test", dry-run form, in the Tart QA VM (never the owner's desktop,
# directive 2026-11-28). Boots headless, installs the app (from a DMG when given one), launches
# it with NO prior support directory and NO saved preferences, and records first-run state
# without posting any HID event:
#   install (DMG mount, copy, codesign verify, Gatekeeper assessment) -> fresh launch ->
#   self-capture of the window (commandem://diagnostics/capture-window, no Screen Recording
#   grant needed) -> the files first run created -> agent CLIs the guest has -> app log lines
#   about setup and agent detection -> graceful quit -> crash reports.
# What it cannot check yet is written to cannot.txt in the output (see the guest half).
# Default APP is /Applications/Commandem.app as a STAND-IN until the notarized DMG exists; it
# is only read (ditto), never modified. Output: menubar/.fresh-install-vm/<vm>/.
# Exit 0 only when every PASS step passed; INFO lines never fail the run.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
vm="${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-commandem-tahoe27-qa}}"
app="${1:-${APP:-/Applications/Commandem.app}}"
. "$here/vm-load-gate.sh"
vm_load_gate "$vm" fresh-install-vm || exit $?
. "$here/vm-orphan-cleanup.sh"; vm_cleanup_orphans
. "$here/vm-gate-guard.sh"
export VM_GATE_PGREP_PATTERN='scripts/(live-snapshots-vm|swift-test-batch-vm|soak-vm|packaged-install-check-vm|fresh-install-vm)\.sh'
vm_gate_acquire "$vm" || exit 1
work="$(mktemp -d /tmp/commandem-fresh-install.XXXXXX)"
trap 'rm -rf "$work"; vm_gate_release' EXIT
mkdir -p "$work/payload"
case "$app" in
  *.dmg) cp "$app" "$work/payload/Commandem.dmg" || exit 1 ;;
  *.zip) ditto -x -k "$app" "$work/unzip" || { echo "commandem: fresh-install FAILED: could not unzip $app" >&2; exit 1; }
         ditto "$(ls -d "$work"/unzip/*.app | head -1)" "$work/payload/Commandem.app" || exit 1 ;;
  *) [ -d "$app/Contents/MacOS" ] || { echo "commandem: fresh-install FAILED: no app bundle at '$app'" >&2; exit 1; }
     ditto "$app" "$work/payload/Commandem.app" || exit 1 ;;
esac
out="${FRESH_OUT:-$repo/menubar/.fresh-install-vm/$vm}"
rm -rf "$out"; mkdir -p "$out"
"$here/vm-run.sh" --bare --stage-extra "$work/payload" --run-timeout 420 --fetch "fresh-out:$out" -- ./scripts/fresh-install-guest.sh
rc=$?
[ -f "$out/result.txt" ] && sed 's/^/  guest: /' "$out/result.txt"
[ -f "$out/cannot.txt" ] && { echo "commandem: not checked (needs a grant or a person):"; sed 's/^/  /' "$out/cannot.txt"; }
if [ $rc -eq 0 ]; then echo "commandem: fresh-install PASS on $vm; evidence: $out"; exit 0; fi
echo "commandem: fresh-install FAIL on $vm (guest exit $rc); evidence: $out" >&2
exit 1
