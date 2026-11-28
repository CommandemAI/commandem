#!/bin/bash
# `make live-snapshots-vm`: the full live-snapshot harness in the Tart VM, so
# the owner's desktop is never touched (directive 2026-11-28). Boots the VM
# headless, copies in the DEBUG app built on the host (LiveSnapshot is
# #if DEBUG), runs it with COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1, copies the PNGs
# and log back to LIVEDIR, prints the CAPTURE SUMMARY, stops the VM.
# Exit nonzero on any failure. Optional: PLANT=blank:<capture-name> runs the
# planted-blank control, which must come out red.
#
# Build first (host, no activation):
#   swiftlock.sh ./menubar/swiftpm.sh build -c debug
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd)"
livedir="${LIVEDIR:-$repo/menubar/.live-snapshots-vm}"
hang="${LIVEHANG:-2400}"
rm -rf "$livedir"; mkdir -p "$livedir"
envargs=(--env "LIVEHANG=$hang")
[ -n "${PLANT:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_PLANT=$PLANT")
[ -n "${GUEST_QUIT_INSTALLED:-}" ] && envargs+=(--env "GUEST_QUIT_INSTALLED=$GUEST_QUIT_INSTALLED")
[ -n "${ONLY:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_ONLY=$ONLY")
[ -n "${MIN_STATES:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_MIN_STATES=$MIN_STATES")
# CONTROL=activate-red: a normal activating launch under the external observer must go red.
[ "${CONTROL:-}" = activate-red ] && envargs+=(--env "GUEST_MODE=activate-red" --env "COMMANDEM_LIVE_SNAPSHOT_ONLY=clickwindow")
"$here/activation_observer.sh" build || exit 1
# Seed the fixture registry here (the guest may have no git) and point it at the guest path.
seed="$(mktemp -d /tmp/commandem-live-seed.XXXXXX)"; trap 'rm -rf "$seed"' EXIT
guest_support="/Users/${COMMANDEM_VM_USER:-admin}/commandem-vm/run/live-support"
"$here/soak-seed-registry.sh" "$seed/live-support" >/dev/null || { echo "commandem: live-snapshots-vm FAILED: could not seed the fixture registry" >&2; exit 1; }
sed -i '' "s|$seed/live-support|$guest_support|g" "$seed"/live-support/projects/*.toml
start=$SECONDS
"$here/vm-run.sh" --stage-extra "$seed/live-support" --run-timeout $((hang + 120)) "${envargs[@]}" --fetch "live:$livedir" -- ./scripts/live-snapshots-guest.sh
rc=$?
echo "commandem: vm run took $((SECONDS - start))s (exit $rc)"
log="$livedir/live-snapshots.log"
if [ ! -f "$log" ]; then
  echo "commandem: live-snapshots-vm FAILED: no log came back from the VM (see the vm-run message above)" >&2
  exit 1
fi
# An app that exits 0 without printing its own summary (for example the render
# watchdog auto-restarted a wedged app) is NOT a pass.
if [ $rc -eq 0 ] && [ -z "${CONTROL:-}" ] && [ -z "${ONLY:-}" ] && ! grep -q 'CAPTURE SUMMARY:' "$log"; then
  echo "commandem: live-snapshots-vm FAILED: the app exited without reaching its CAPTURE SUMMARY (watchdog restart or early exit). Last log lines:" >&2
  tail -3 "$log" | cut -c1-200 >&2
  rc=1
fi
n=$(ls -1 "$livedir"/*.png 2>/dev/null | wc -l | tr -d ' ')
echo "commandem: --- CAPTURE SUMMARY ($log) ---"
grep "CAPTURE SUMMARY\|INCOMPLETE\|FAILING:\|SKIP vm-only\|VM-ONLY SKIPPED\|PLANTED" "$log" \
  || echo "commandem: no CAPTURE SUMMARY line found in $log (did the app exit before reaching it?)"
dn=$(ls -1 "$livedir"/diagnostics/hang_samples "$livedir"/diagnostics/crash-reports 2>/dev/null | grep -c '\.')
echo "commandem: hang diagnostics copied to $livedir/diagnostics ($dn hang sample/crash report file(s); load.log has load per run)"
echo "commandem: captured $n live window state(s) in the VM, copied to $livedir"
if [ "${CONTROL:-}" = activate-red ]; then
  if [ $rc -eq 0 ]; then echo "commandem: CONTROL activate-red PASSED: the observer flagged the activating launch (red, as required)"; exit 0; fi
  echo "commandem: CONTROL activate-red FAILED: the activating launch was not flagged" >&2; exit 1
fi
if [ -n "${PLANT:-}" ]; then
  # Planted-blank control: the run must be red, and ONLY the planted capture may be INCOMPLETE.
  planted="${PLANT#blank:}"
  inc="$(grep -E 'Z +INCOMPLETE +[0-9]+% ' "$log")"
  hit="$(printf '%s\n' "$inc" | grep -c " $planted\$")"
  bad="$(printf '%s\n' "$inc" | grep -v '^$' | grep -vc " $planted\$")"
  ok="$(grep -cE 'Z +ok +[0-9]+% ' "$log")"
  echo "commandem: planted control: planted INCOMPLETE=$hit, other INCOMPLETE=$bad, unplanted ok=$ok, run exit=$rc"
  if [ $rc -ne 0 ] && [ "$hit" = 1 ] && [ "$bad" = 0 ] && [ "$ok" -gt 50 ]; then
    echo "commandem: CONTROL planted-blank PASSED: the run is red because of the planted capture only; the other states passed in the same run"; exit 0
  fi
  echo "commandem: CONTROL planted-blank FAILED" >&2; exit 1
fi
if [ $rc -ne 0 ]; then
  echo "commandem: live-snapshots-vm FAILED (exit $rc). See the INCOMPLETE/FAILING lines above and $log." >&2
  exit $rc
fi
