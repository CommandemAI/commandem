#!/bin/bash
# `make swift-test-batch-vm`: the Swift batch (ordinary, relaunch, snapshot cohorts) inside
# the Tart VM, headless, so the app-launching cohort never touches the owner's desktop
# (directive 2026-11-28). Same cohort split as `make swift-test-batch`; the guest has no
# SwiftPM, so the host builds the test bundle (`swiftpm.sh build --build-tests -c debug`,
# after acquiring the VM gate) and the guest runs it with the xctest binary of the host's Xcode,
# shared read-only into the guest (tart --dir; no Xcode is installed in the guest).
#
#   host: load gate -> class lists from `swift test list` -> stage bundle + sources ->
#   vm-run.sh -> guest swift-test-batch-guest.sh -> fetch batch-out -> verdict.
# Exit 0 only when every cohort exits 0 and ran at least one test. 75 = refused by the
# load/VM gate (inconclusive); 70 = the harness could not run (never a pass).
# Knobs: BATCH_CLASSES=<ERE> (scope to matching classes), BATCH_COHORTS="ordinary relaunch snapshot" (default all),
#        PLANT_TEST_FAILURE=1 (control: injects COMMANDEM_PLANT_TEST_FAILURE=1; the batch exits 1).
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"; repo="$(cd "$here/.." && pwd -P)"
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
vm_load_gate "$vm" swift-test-batch-vm || exit $?
. "$here/vm-orphan-cleanup.sh"; vm_cleanup_orphans
export VM_GATE_PGREP_PATTERN='scripts/(live-snapshots-vm|swift-test-batch-vm|soak-vm|packaged-install-check-vm)\.sh'
vm_gate_acquire "$vm" || exit 1
work="$(mktemp -d /tmp/commandem-batch-vm.XXXXXX)"
trap 'rm -rf "$work"; vm_gate_release' EXIT
# Acquire the VM gate before compiling: another run must finish before this
# build consumes host capacity or replaces the products that run is using.
( cd "$repo/menubar" && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all commandem slot run --label vm-swift-build -- ./swiftpm.sh build --build-tests -c debug ) || exit $?
dbg="$repo/menubar/.build/debug"
bundle="$(ls -d "$dbg"/*.xctest 2>/dev/null | head -1)"
[ -n "$bundle" ] || { echo "commandem: swift-test-batch-vm FAILED: no .xctest in $dbg. Build first: make swift-test-batch-vm (it builds with --build-tests)" >&2; exit 70; }
# Cohort class lists from the built bundle: ids look like Module.Class/method.
( cd "$repo/menubar" && ./swiftpm.sh test list --skip-build 2>/dev/null ) | sed -n 's|^\([A-Za-z0-9_]*\.[A-Za-z0-9_]*\)/.*|\1|p' | sort -u > "$work/all-classes.txt"
[ -s "$work/all-classes.txt" ] || { echo "commandem: swift-test-batch-vm FAILED: could not list the test classes" >&2; exit 70; }
# BATCH_CLASSES=<ERE>: keep only classes matching it (a scoped run; the full ordinary cohort is
# not green in the guest yet, see docs/testing.md). Unset = every class.
[ -n "${BATCH_CLASSES:-}" ] && { grep -E "$BATCH_CLASSES" "$work/all-classes.txt" > "$work/sel.txt"; mv "$work/sel.txt" "$work/all-classes.txt"; }
mkdir -p "$work/tests/repo-fixtures" || exit 70
grep -Ev '\.SnapshotTests$' "$work/all-classes.txt" | grep -v 'LiveChatRelaunchRuntimeTests$' > "$work/tests/ordinary.txt"
grep -E '\.SnapshotTests$' "$work/all-classes.txt" > "$work/tests/snapshot.txt"
grep -E 'LiveChatRelaunchRuntimeTests$' "$work/all-classes.txt" > "$work/tests/relaunch.txt"
echo "commandem: swift-test-batch-vm: classes ordinary=$(wc -l < "$work/tests/ordinary.txt" | tr -d ' ') relaunch=$(wc -l < "$work/tests/relaunch.txt" | tr -d ' ') snapshot=$(wc -l < "$work/tests/snapshot.txt" | tr -d ' ')"
# xctest reads checked-in fixtures and source guards relative to #filePath.
# Copy the current tracked files only, with the same repository-relative layout.
if ! cp -R "$bundle" "$work/tests/" ||
   ! printf '%s\n' "$repo" > "$work/tests/host-repo-path" ||
   ! (cd "$repo" && git ls-files -z -- contract testdata test/fixtures cmd internal docs ios/Sources gallery Makefile \
       menubar/Sources menubar/Tests menubar/Package.swift menubar/Resources |
       tar -cf - --null -T - | tar -xf - -C "$work/tests/repo-fixtures"); then
  echo "commandem: swift-test-batch-vm FAILED: could not stage the test bundle and repository fixtures" >&2
  exit 70
fi
envargs=(--env "BATCH_COHORTS=${BATCH_COHORTS:-ordinary relaunch snapshot}")
[ "${PLANT_TEST_FAILURE:-}" = 1 ] && envargs+=(--env "COMMANDEM_PLANT_TEST_FAILURE=1")
out="${BATCHVM_OUT:-$repo/menubar/.swift-batch-vm}"
rm -rf "$out"; mkdir -p "$out"
start=$SECONDS
"$here/vm-run.sh" --share "xcode:${XCODE_APP:-/Applications/Xcode.app}:ro" --stage-extra "$work/tests" --run-timeout "${BATCH_VM_TIMEOUT:-5400}" "${envargs[@]}" --fetch "batch-out:$out" -- ./scripts/swift-test-batch-guest.sh
rc=$?
echo "commandem: swift-test-batch-vm run took $((SECONDS - start))s (guest exit $rc)"
sum="$out/summary.txt"
if [ ! -f "$sum" ]; then echo "commandem: swift-test-batch-vm FAILED (harness): no summary.txt came back from the VM (see the vm-run message above)" >&2; exit 70; fi
cat "$sum"
# Slow-test budget (roadmap 1305.49): list Swift tests over 10 s from the
# fetched cohort logs and keep the run's list beside them. Never changes the
# batch result.
python3 "$repo/scripts/swift-slow-tests.py" --log-dir "$out" "$out"/*.log || true
line="$(grep '^swift-test-batch-vm:' "$sum" | tail -1)"
green=1
for c in ${BATCH_COHORTS:-ordinary relaunch snapshot}; do
  case "$line" in *" $c=0 "*|*" $c=0") ;; *) green=0 ;; esac
done
[ $rc -eq 0 ] || green=0
if [ "${PLANT_TEST_FAILURE:-}" = 1 ]; then
  # The planted run IS the batch with a failing test injected: it must exit non-zero like any
  # red batch. Say whether the red came from the planted test (control held) or something else.
  if [ $green = 1 ]; then
    echo "commandem: swift-test-batch-vm CONTROL BROKEN: the planted failure was injected and the batch still passed" >&2
    exit 0
  fi
  if grep -q 'planted failure (COMMANDEM_PLANT_TEST_FAILURE=1)' "$out"/*.log 2>/dev/null; then
    echo "commandem: swift-test-batch-vm CONTROL HELD: the batch is red and the log names the planted failure" >&2
  else
    echo "commandem: swift-test-batch-vm red, but the planted failure is NOT in the logs (planted test not selected, or another failure)" >&2
  fi
  exit 1
fi
if [ $green = 1 ]; then
  "$repo/scripts/git-hooks/tested-tree.sh" record swift-full >/dev/null 2>&1 || true
  echo "commandem: swift-test-batch-vm PASS"; exit 0
fi
echo "commandem: swift-test-batch-vm FAIL (see $out)" >&2
exit 1
