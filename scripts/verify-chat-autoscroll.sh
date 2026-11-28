#!/usr/bin/env bash
# Run both production renderers in a real fixture window with private defaults.
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
umask 077
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
run_dir=$(mktemp -d /tmp/commandem-autoscroll.XXXXXX)
bundle_id="dev.commandem.autoscroll.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/AutoScroll.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
cp menubar/.build/debug/CommandemMenuBar "$app/Contents/MacOS/Commandem"
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
codesign --force --timestamp=none --sign - "$app" >/dev/null 2>&1
test_pid=""
cleanup() {
    if [ -n "$test_pid" ] && kill -0 "$test_pid" 2>/dev/null; then kill "$test_pid" 2>/dev/null || true; fi
    defaults delete "$bundle_id" >/dev/null 2>&1 || true
}
trap cleanup EXIT
COMMANDEM_HOME="$run_dir/support" COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
COMMANDEM_AUTOSCROLL_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 \
COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 180); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "Auto-scroll verification timed out; evidence: $run_dir" >&2
    exit 1
fi
wait "$test_pid" || {
    tail -25 "$run_dir/verification.log" >&2
    echo "Auto-scroll verification failed; evidence: $run_dir" >&2
    exit 1
}
status=$(/usr/bin/plutil -extract status raw -o - "$run_dir/captures/autoscroll-verification.json")
test "$status" = "PASS"
if [ "${COMMANDEM_AUTOSCROLL_SETTINGS_ACCEPTANCE:-}" = "1" ]; then
    actions=$(/usr/bin/plutil -extract assertions.settings-assembled-actions-verified raw -o - "$run_dir/captures/autoscroll-verification.json")
    test "$actions" = "true"
    settings_presses=$(/usr/bin/plutil -extract actualSettingsMousePresses raw -o - "$run_dir/captures/autoscroll-verification.json")
    test "$settings_presses" -eq 3
    for preset in bubbles vsCode compact custom; do
        test -s "$run_dir/captures/autoscroll-settings-$preset.png"
    done
fi
if [ -n "${COMMANDEM_AUTOSCROLL_CONTROLS:-}${COMMANDEM_AUTOSCROLL_RENDERERS:-}" ]; then
    echo "Diagnostic subset passed; full three-mode coverage was not run. Evidence: $run_dir"
    exit 0
fi
presses=$(/usr/bin/plutil -extract actualMousePresses raw -o - "$run_dir/captures/autoscroll-verification.json")
test "$presses" -eq 6
for renderer in document fallback; do
    for mode in always atBottomOnly never; do
        for step in 01-initial 02-append 03-latest-visible 04-manual-latest; do
            test -s "$run_dir/captures/$renderer-$mode-$step.png"
        done
    done
done
test -s "$run_dir/captures/autoscroll-settings-appearance.png"
echo "Auto-scroll verified across both renderers and all three modes, with six real Latest mouse presses. Evidence: $run_dir"
