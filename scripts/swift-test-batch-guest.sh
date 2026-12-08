#!/bin/bash
# Guest half of `make swift-test-batch-vm`. Runs inside the Tart VM via vm-run.sh. Runs each
# cohort with the shared Xcode's `xctest -XCTest <classes>` against the staged test bundle, in the GUI
# session (launchctl asuser) so app-launching tests see a real session. One log per cohort in
# ../batch-out; summary.txt carries `swift-test-batch-vm: ordinary=N relaunch=N snapshot=N`.
# A cohort with no listed classes, or that ran zero tests, is a failure (never a skip).
set -u
[ "${COMMANDEM_IN_VM:-}" = 1 ] || { echo "commandem: swift-test-batch-guest.sh runs only inside the VM" >&2; exit 64; }
cd "$(dirname "$0")/.."
repo="$(pwd)"; root="$(cd .. && pwd)"
out="$root/batch-out"; rm -rf "$out"; mkdir -p "$out"
sum="$out/summary.txt"
tests="$root/tests"
dbg="$repo/menubar/.build/debug"
# No Xcode in the guest: use the host's Xcode, shared read-only (vm-run.sh --share xcode:...).
# Tests spawn fixtures with #!/usr/bin/python3, which on a bare guest is a shim that needs an
# active developer dir, so link the share where Xcode lives, select it and accept the license
# (the guest user has passwordless sudo; all of this is guest-only state).
share="/Volumes/My Shared Files/xcode"
if [ ! -x "$share/Contents/Developer/usr/bin/xctest" ]; then
  echo "swift-test-batch-vm: HARNESS FAIL: no Xcode share at '$share' (the VM was already running without it; stop the VM and rerun)" | tee "$sum"
  exit 70
fi
sudo -n ln -sfn "$share" /Applications/Xcode.app
sudo -n xcode-select -s /Applications/Xcode.app/Contents/Developer
sudo -n xcodebuild -license accept > /dev/null 2>&1
xctest="$(xcrun --find xctest 2>/dev/null)"
if [ -z "$xctest" ] || ! /usr/bin/python3 -c 'print(1)' > /dev/null 2>&1; then
  echo "swift-test-batch-vm: HARNESS FAIL: the shared Xcode did not provide xctest and python3 in the guest" | tee "$sum"
  exit 70
fi
X="/Applications/Xcode.app/Contents/Developer"
fw="$X/Platforms/MacOSX.platform/Developer/Library/Frameworks:$X/Platforms/MacOSX.platform/Developer/Library/PrivateFrameworks"
if ! cp -R "$tests"/*.xctest "$dbg/" || ! cp -R "$tests/repo-fixtures/." "$repo/"; then
  echo "swift-test-batch-vm: HARNESS FAIL: could not install staged repository fixtures" | tee "$sum"
  exit 70
fi
# The already-built test bundle embeds the host checkout's absolute paths.
# Alias that checkout to the staged tree inside the disposable guest only.
host_repo="$(cat "$tests/host-repo-path")"
if [ "$host_repo" != "$repo" ]; then
  case "$host_repo" in
    /Users/*/*/*) ;;
    *) echo "swift-test-batch-vm: HARNESS FAIL: invalid host checkout path" | tee "$sum"; exit 70 ;;
  esac
  case "$host_repo/" in
    */../*|*/./*|*//*) echo "swift-test-batch-vm: HARNESS FAIL: noncanonical host checkout path" | tee "$sum"; exit 70 ;;
  esac
  # Refuse existing guest paths and symlinked parents, including dangling links.
  # A previous interrupted batch may have left this exact alias behind.
  parent="$(dirname "$host_repo")"
  ancestor="$parent"
  while [ ! -e "$ancestor" ] && [ ! -L "$ancestor" ]; do ancestor="$(dirname "$ancestor")"; done
  if [ "$(cd -P "$ancestor" && pwd -P)" != "$ancestor" ] ||
     { [ "$(readlink "$host_repo")" != "$repo" ] &&
       { [ -e "$host_repo" ] || [ -L "$host_repo" ] ||
         ! sudo -n mkdir -p "$parent" || ! sudo -n ln -sh "$repo" "$host_repo"; }; }; then
    echo "swift-test-batch-vm: HARNESS FAIL: could not alias the host checkout to staged fixtures" | tee "$sum"
    exit 70
  fi
  cleanup_checkout_alias() {
    if [ "$(readlink "$host_repo")" = "$repo" ]; then sudo -n rm -- "$host_repo"; fi
  }
  trap cleanup_checkout_alias EXIT
fi
bundle="$(ls -d "$dbg"/*.xctest | head -1)"
# The ordinary cohort hangs in XCTWaiter without a flushed "started." line.
# The bundle principal writes the current test name as current.txt. swiftpm.sh
# installs that principal for `swift test`; this direct xctest launch does not.
plist="$bundle/Contents/Info.plist"
[ -e "$plist" ] || /usr/bin/plutil -create xml1 "$plist"
principal="$(/usr/bin/plutil -extract NSPrincipalClass raw "$plist" 2>/dev/null || true)"
case "$principal" in
  "") /usr/bin/plutil -insert NSPrincipalClass -string CommandemXCTestHangWatchdog "$plist" ;;
  CommandemXCTestHangWatchdog) ;;
  *) echo "swift-test-batch-vm: HARNESS FAIL: $bundle declares NSPrincipalClass $principal" | tee "$sum"; exit 70 ;;
esac
uid="$(id -u)"; user="$(id -un)"
result=""; worst=0
for c in ${BATCH_COHORTS:-ordinary relaunch snapshot}; do
  list="$tests/$c.txt"; log="$out/$c.log"; status=1
  if [ -s "$list" ]; then
    classes="$(paste -sd, "$list")"
    envs="DYLD_FRAMEWORK_PATH='$fw' DYLD_LIBRARY_PATH='$X/Platforms/MacOSX.platform/Developer/usr/lib' COMMANDEM_IN_VM=1 COMMANDEM_SUPPORT_DIR='$root/support-$c' COMMANDEM_HOME='$root/support-$c' HOME='$HOME'"
    [ "$c" = relaunch ] && envs="$envs COMMANDEM_LIVE_RELAUNCH_TEST=1 COMMANDEM_STARTUP_HISTORY_TEST=1"
    [ -n "${COMMANDEM_PLANT_TEST_FAILURE:-}" ] && envs="$envs COMMANDEM_PLANT_TEST_FAILURE='$COMMANDEM_PLANT_TEST_FAILURE'"
    mkdir -p "$root/support-$c"
    wd="$out/watchdog-$c"
    mkdir -p "$wd"
    envs="$envs COMMANDEM_XCTEST_WATCHDOG_DIR='$wd'"
    printf '#!/bin/sh\ncd "%s/menubar"\nenv %s "%s" -XCTest "%s" "%s" > "%s" 2>&1\necho $? > "%s/%s.status"\n' \
      "$repo" "$envs" "$xctest" "$classes" "$bundle" "$log" "$out" "$c" > "$root/cohort-$c.sh"
    chmod +x "$root/cohort-$c.sh"; rm -f "$out/$c.status"
    sudo -n launchctl asuser "$uid" sudo -n -u "$user" -H "$root/cohort-$c.sh" &
    runner=$!
    # A hung test must not eat the whole run: bound each cohort (BATCH_COHORT_TIMEOUT, default 3000 s).
    for _ in $(seq 1 "${BATCH_COHORT_TIMEOUT:-3000}"); do [ -s "$out/$c.status" ] && break; sleep 1; done
    if [ ! -s "$out/$c.status" ]; then
      pkill -TERM -f "$xctest" 2>/dev/null; sleep 3; pkill -KILL -f "$xctest" 2>/dev/null
      current="$(tr -d '\n' < "$out/watchdog-$c/current.txt" 2>/dev/null || true)"
      started="$(grep 'started\.' "$log" | tail -1 | cut -c1-200)"
      echo "cohort $c exceeded ${BATCH_COHORT_TIMEOUT:-3000}s and was killed (current test: ${current:-unknown}; last started line: ${started:-none})" >> "$log"
      echo 124 > "$out/$c.status"
    fi
    wait "$runner" 2>/dev/null
    status="$(cat "$out/$c.status" 2>/dev/null || echo 1)"
    ran="$(grep -c "Test Case .* passed" "$log" 2>/dev/null)"
    if [ "$status" = 0 ] && [ "${ran:-0}" -lt 1 ]; then status=1; echo "zero tests ran in cohort $c" >> "$log"; fi
  else
    echo "no test classes listed for cohort $c" > "$log"
  fi
  [ "$status" != 0 ] && worst=1
  result="$result $c=$status"
  echo "guest: cohort $c exit $status ($(grep -c 'Test Case .* passed' "$log" 2>/dev/null) passed, $(grep -c 'Test Case .* failed' "$log" 2>/dev/null) failed)" | tee -a "$sum"
done
echo "swift-test-batch-vm:$result " | tee -a "$sum"
exit $worst
