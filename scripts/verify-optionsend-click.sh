#!/usr/bin/env bash
# Owner report 2026-10-13: tapping "Use N selected" on an options-multi chat
# block renders fine and checking a box works, but the composer never
# receives the checked option's text. Real-window verification without
# touching the already-running, actively-used installed Commandem.app. Same
# isolated throwaway-bundle doctrine as verify-tab-click.sh /
# verify-chat-autoscroll.sh / verify-saved-views.sh.
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
run_dir=$(mktemp -d /tmp/commandem-optionsend.XXXXXX)
bundle_id="dev.commandem.optionsend.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/OptionSend.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
bin="menubar/.build/debug/CommandemMenuBar"
[ -f "$bin" ] || bin="menubar/.build/arm64-apple-macosx/debug/CommandemMenuBar"
cp "$bin" "$app/Contents/MacOS/Commandem"
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
codesign --force --timestamp=none --sign - "$app" >/dev/null 2>&1
# The owner's active renderer is AppKitTranscriptView, armed by this default
# (Settings > Chat > Chat rendering). Set it in the throwaway bundle's OWN
# defaults domain before launch so the harness exercises the SAME renderer
# the owner's installed app uses, not the SwiftUI fallback.
defaults write "$bundle_id" commandem.appkitChat -bool true
test_pid=""
cleanup() {
    if [ -n "$test_pid" ] && kill -0 "$test_pid" 2>/dev/null; then kill "$test_pid" 2>/dev/null || true; fi
    defaults delete "$bundle_id" >/dev/null 2>&1 || true
}
trap cleanup EXIT
COMMANDEM_HOME="$run_dir/support" COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
COMMANDEM_OPTIONSEND_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 COMMANDEM_TRACE_LINKS=1 \
COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 60); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "OptionSend verification timed out; evidence: $run_dir" >&2
    exit 1
fi
set +e
wait "$test_pid"
wait_status=$?
set -e
if [ ! -s "$run_dir/captures/optionsend-verification.json" ]; then
    tail -40 "$run_dir/verification.log" >&2
    echo "OptionSend verification produced no verdict (process exit $wait_status); evidence: $run_dir" >&2
    exit 1
fi
status=$(/usr/bin/plutil -extract status raw -o - "$run_dir/captures/optionsend-verification.json")
checkbox=$(/usr/bin/plutil -extract checkboxCalibrationPassed raw -o - "$run_dir/captures/optionsend-verification.json")
detail=$(/usr/bin/plutil -extract detail raw -o - "$run_dir/captures/optionsend-verification.json")
draft=$(/usr/bin/plutil -extract composerDraft raw -o - "$run_dir/captures/optionsend-verification.json" 2>/dev/null || echo "")
echo "status=$status checkboxCalibrationPassed=$checkbox composerDraft='$draft'"
echo "detail: $detail"
echo "Evidence: $run_dir"
if [ "$status" = "BLOCKED" ]; then
    echo "BLOCKED: the harness itself could not be calibrated (checkbox click failed under the real window too)." >&2
    exit 2
fi
test "$status" = "PASS"
