#!/bin/bash
# Guest half of `make update-path-test-vm`. Runs inside the Tart VM via vm-run.sh --bare.
# Payload staged by the host: ../uptest (built apps, signed good and bad feeds, the port).
# Runs `scripts/update-path-test.sh --run`, which launches the throwaway app in the GUI
# session, and copies its log and artifacts to ../uptest-out. Exit 0 only when both the
# positive (A updates itself to B) and the negative (wrongly signed B refused) cases PASS.
set -u
[ "${COMMANDEM_IN_VM:-}" = 1 ] || { echo "commandem: update-path-test-guest.sh runs only inside the VM" >&2; exit 64; }
cd "$(dirname "$0")/.."
root="$(cd .. && pwd)"; out="$root/uptest-out"; rm -rf "$out"; mkdir -p "$out"
# The test serves its feed with python3, which on a bare guest is a shim needing an active
# developer dir; use the host's Xcode, shared read-only (vm-run.sh --share xcode:...), as
# swift-test-batch-guest.sh does. Guest-only state.
share="/Volumes/My Shared Files/xcode"
if [ ! -d "$share/Contents/Developer" ]; then
  echo "update-path-test-vm: HARNESS FAIL: no Xcode share at '$share' (the VM was already running without it; stop the VM and rerun)" | tee "$out/result.txt"
  exit 70
fi
sudo -n ln -sfn "$share" /Applications/Xcode.app
sudo -n xcode-select -s /Applications/Xcode.app/Contents/Developer
sudo -n xcodebuild -license accept > /dev/null 2>&1
/usr/bin/python3 -c 'print(1)' > /dev/null 2>&1 || { echo "update-path-test-vm: HARNESS FAIL: no working python3 in the guest" | tee "$out/result.txt"; exit 70; }
xattr -cr "$root/uptest" 2>/dev/null
./scripts/update-path-test.sh --run "$root/uptest" 2>&1 | tee "$out/result.txt"
rc=${PIPESTATUS[0]}
cp "$root"/uptest/*.log "$root"/uptest/appcast.log "$out/" 2>/dev/null
exit "$rc"
