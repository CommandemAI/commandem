#!/bin/bash
# `make live-snapshots-vm`: the full live-snapshot harness in the Tart VM, so
# the owner's desktop is never touched (directive 2026-11-28). Boots the VM
# headless, copies in the DEBUG app built on the host (LiveSnapshot is
# #if DEBUG), runs it with COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1, copies the PNGs
# and log back to LIVEDIR, prints the CAPTURE SUMMARY, stops the VM.
# Exit nonzero on any failure. Optional: PLANT=blank:<capture-name> runs the
# planted-blank control, which must come out red.
#
# Builds on the host after acquiring the VM gate (no activation).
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
vm_load_gate "$vm" live-snapshots-vm || exit $?
. "$here/vm-orphan-cleanup.sh"
vm_cleanup_orphans
vm_gate_acquire "${COMMANDEM_TEST_VM:-${COMMANDEM_VM_NAME:-commandem-tahoe27-qa}}" || exit 1
# Acquire the VM gate before compiling: another run must finish before this
# build consumes host capacity or replaces the products that run is using.
( cd "$repo/menubar" && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all commandem slot run --label vm-swift-build -- ./swiftpm.sh build -c debug ) || exit $?
livedir="${LIVEDIR:-$repo/menubar/.live-snapshots-vm}"
hang="${LIVEHANG:-2400}"
rm -rf "$livedir"; mkdir -p "$livedir"
envargs=(--env "LIVEHANG=$hang" --env "COMMANDEM_PLAN_MOUNT_HOST_GATE=1")
# Stamp the commit into the guest run (the SwiftPM debug binary has no Info.plist, so every
# log line read build=unknown+debug). "+dirty" when tracked files differ from HEAD.
stamp="$(git -C "$repo" rev-parse --short=9 HEAD 2>/dev/null || echo unknown)"
git -C "$repo" diff --quiet HEAD -- 2>/dev/null || stamp="$stamp-dirty"
envargs+=(--env "COMMANDEM_BUILD_COMMIT=$stamp")
[ -n "${SEED_TURNS:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_SEED_TURNS=$SEED_TURNS")
[ -n "${PLANT:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_PLANT=$PLANT")
[ -n "${GUEST_QUIT_INSTALLED:-}" ] && envargs+=(--env "GUEST_QUIT_INSTALLED=$GUEST_QUIT_INSTALLED")
[ -n "${ONLY:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_ONLY=$ONLY")
for cw in COMMANDEM_CW_STATES COMMANDEM_CW_BRIDGE_CANDIDATES COMMANDEM_CW_ONLY_STATES COMMANDEM_CW_ONLY_COORDINATION COMMANDEM_CW_EXPAND_SQUADRON COMMANDEM_CW_OVERVIEW_SCROLL COMMANDEM_CW_DUAL_SCROLL; do
  [ -n "${!cw:-}" ] && envargs+=(--env "$cw=${!cw}")
done
# Plan-mount experiment (Mission m-aa38f554): treatment switches forwarded into the guest.
[ -n "${HANG_NO_SAMPLE:-}" ] && envargs+=(--env "COMMANDEM_HANG_NO_SAMPLE=$HANG_NO_SAMPLE")
[ -n "${DASH_STRIP_COLUMNS:-}" ] && envargs+=(--env "COMMANDEM_DASH_STRIP_COLUMNS=$DASH_STRIP_COLUMNS")
[ -n "${PLAN_COLLAPSED:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_PLAN_COLLAPSED=$PLAN_COLLAPSED")
[ -n "${GUEST_STOP_MEDIAANALYSISD:-}" ] && envargs+=(--env "GUEST_STOP_MEDIAANALYSISD=$GUEST_STOP_MEDIAANALYSISD")
[ -n "${MIN_STATES:-}" ] && envargs+=(--env "COMMANDEM_LIVE_SNAPSHOT_MIN_STATES=$MIN_STATES")
# CONTROL=activate-red: a normal activating launch under the external observer must go red.
[ "${CONTROL:-}" = activate-red ] && envargs+=(--env "GUEST_MODE=activate-red" --env "COMMANDEM_LIVE_SNAPSHOT_ONLY=clickwindow")
"$here/activation_observer.sh" build || exit 1
# Seed the fixture registry here (the guest may have no git) and point it at the guest path.
seed="$(mktemp -d /tmp/commandem-live-seed.XXXXXX)"; trap 'rm -rf "$seed"; vm_gate_release' EXIT
guest_support="/Users/${COMMANDEM_VM_USER:-admin}/commandem-vm/run/live-support"
stage_extra=(--stage-extra "$seed/live-support")
if [ "${CW_HARBOR:-}" = 1 ]; then
  # Click-window mode (Mission m-914cd4b5): the fictional Harbor fleet, not the soak fixture.
  envargs+=(--env "CW_HARBOR=1")
  guest_run="/Users/${COMMANDEM_VM_USER:-admin}/commandem-vm/run"
  python3 "$here/cw_harbor_stage.py" "$seed/cw" "$guest_run" || { echo "commandem: live-snapshots-vm FAILED: could not stage the Harbor fleet" >&2; exit 1; }
  stage_extra=(--stage-extra "$seed/cw/live-support" --stage-extra "$seed/cw/cw-fleet" --stage-extra "$seed/cw/cw-home")
else
"$here/soak-seed-registry.sh" "$seed/live-support" >/dev/null || { echo "commandem: live-snapshots-vm FAILED: could not seed the fixture registry" >&2; exit 1; }
sed -i '' "s|$seed/live-support|$guest_support|g" "$seed"/live-support/projects/*.toml
fi
# Keep a host sample spanning the actual guest mount, rather than using
# host load at boot or after the VM has stopped.
host_load="$seed/host-load.jsonl"
python3 "$here/vm-mount-verdict.py" sample "$host_load" &
host_load_pid=$!
trap 'kill "$host_load_pid" 2>/dev/null; wait "$host_load_pid" 2>/dev/null; rm -rf "$seed"; vm_gate_release' EXIT
start=$SECONDS
"$here/vm-run.sh" "${stage_extra[@]}" --run-timeout $((hang + 120)) "${envargs[@]}" --fetch "live:$livedir" -- ./scripts/live-snapshots-guest.sh
rc=$?
kill "$host_load_pid" 2>/dev/null
wait "$host_load_pid" 2>/dev/null
host_load_pid=""
mkdir -p "$livedir/diagnostics"
cp "$host_load" "$livedir/diagnostics/host-load.jsonl"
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
grep "CAPTURE SUMMARY\|INCOMPLETE\|FAILING:\|SKIP vm-only\|VM-ONLY SKIPPED\|PRECONDITION SKIPPED\|PHASE-TIMES\|PLAN-MOUNT-PHASES\|PLANTED\|PLANT NOT DELIVERED\|PLAN-MOUNT\|PLAN-MOUNT-LIMIT\|PLAN-IDLE-BASELINE\|PLAN-DASH\|DASH-STRIP" "$log" \
  || echo "commandem: no CAPTURE SUMMARY line found in $log (did the app exit before reaching it?)"
dn=$(ls -1 "$livedir"/diagnostics/hang_samples "$livedir"/diagnostics/crash-reports 2>/dev/null | grep -c '\.')
echo "commandem: hang diagnostics copied to $livedir/diagnostics ($dn hang sample/crash report file(s); load.log has load per run)"
echo "commandem: captured $n live window state(s) in the VM, copied to $livedir"
mount_rc=0
python3 "$here/vm-mount-verdict.py" check "$log" "$livedir/diagnostics/host-load.jsonl" | tee "$livedir/diagnostics/plan-mount-verdict.log"
mount_rc=${PIPESTATUS[0]}
if [ "$rc" -eq 0 ] && [ "$mount_rc" -eq 75 ]; then
  echo "commandem: live-snapshots-vm INCONCLUSIVE: Plan mount needs qualified host load (exit 75)."
  exit 75
fi
if [ "$mount_rc" -ne 0 ] && [ "$rc" -eq 0 ]; then rc=$mount_rc; fi
if [ "${CONTROL:-}" = activate-red ]; then
  if [ $rc -eq 0 ]; then echo "commandem: CONTROL activate-red PASSED: the observer flagged the activating launch (red, as required)"; exit 0; fi
  echo "commandem: CONTROL activate-red FAILED: the activating launch was not flagged" >&2; exit 1
fi
if [ "${PLANT:-}" != "${PLANT#plan-mount-block:}" ]; then
  # Planted plan-mount block (the experiment's discriminating control): the log must say
  # PLANTED, and PLAN-MOUNT must read back at least the planted seconds.
  secs="${PLANT#plan-mount-block:}"
  got="$(grep -o 'PLAN-MOUNT max main-thread gap [0-9.]*' "$log" | awk '{print $NF}')"
  # A planted block over the PLAN-MOUNT limit is expected to turn the run red: the limit gate fired.
  limit_red=0; [ $rc -ne 0 ] && grep -q "PLAN-MOUNT-LIMIT .*EXCEEDED" "$log" && limit_red=1
  if { [ $rc -eq 0 ] || [ $limit_red = 1 ]; } && grep -q "PLANTED plan-mount-block" "$log" && [ -n "$got" ] \
     && awk -v g="$got" -v s="$secs" 'BEGIN{exit !(g >= s - 0.1)}'; then
    echo "commandem: CONTROL plan-mount-block PASSED: planted ${secs}s, PLAN-MOUNT read back ${got}s"; exit 0
  fi
  echo "commandem: CONTROL plan-mount-block FAILED: planted ${secs}s, PLAN-MOUNT read ${got:-nothing}, run exit=$rc" >&2; exit 1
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
