#!/usr/bin/env bash
# Exercise preview Close in a real, isolated window with zero provider calls.
# The app sends real mouse events to its rendered button; an unavailable target is
# a retained BLOCKED result, not permission to substitute a state command.
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
umask 077
cd "$(dirname "$0")/.."
cd menubar
./swiftpm.sh build --jobs 2 -c debug
cd ..
run_dir=$(mktemp -d /tmp/commandem-preview-return.XXXXXX)
bundle_id="dev.commandem.previewreturn.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/PreviewReturn.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
cp menubar/.build/debug/CommandemMenuBar "$app/Contents/MacOS/Commandem"
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
codesign --force --timestamp=none --sign - "$app" >/dev/null 2>&1
test_pid=""
cleanup() {
    if [ -n "$test_pid" ] && kill -0 "$test_pid" 2>/dev/null; then
        kill "$test_pid" 2>/dev/null || true
    fi
    defaults delete "$bundle_id" >/dev/null 2>&1 || true
}
trap cleanup EXIT
COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
COMMANDEM_PREVIEW_RETURN_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 \
COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 180); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "Preview return verification timed out; evidence: $run_dir" >&2
    exit 1
fi
wait "$test_pid" || {
    tail -25 "$run_dir/verification.log" >&2
    echo "Preview return verification failed or blocked; evidence: $run_dir" >&2
    exit 1
}
test -s "$run_dir/captures/preview-verification.json"
status=$(/usr/bin/plutil -extract status raw -o - "$run_dir/captures/preview-verification.json")
test "$status" = "PASS"
presses=$(/usr/bin/plutil -extract actualMousePresses raw -o - "$run_dir/captures/preview-verification.json")
test "$presses" -eq 7
for name in explicit nested pinned-switch following-switch companion hidden reopen-after-hide; do
    for step in 01-before 02-open 03-after; do
        test -s "$run_dir/captures/preview-$name-$step.png"
    done
done
test -s "$run_dir/captures/preview-hide-03-after.png"
echo "Preview returns verified with seven real Close file pane mouse presses. Evidence: $run_dir"
