#!/usr/bin/env bash
# Real-window verification of the chat-tab DRAG surface: same-pane reorder,
# the self-drop refusal (e85ea6e44), a cross-pane move of the first tab (the
# gap docs/design-pane-tab-transfer.md discloses as never separately
# re-driven live), and the first tab's close behavior (sole tab vs a
# sibling present). Same isolated throwaway-bundle doctrine as
# verify-tab-click.sh / verify-chat-autoscroll.sh / verify-saved-views.sh --
# never the already-running, actively-used /Applications/Commandem.app.
#
# Drives REAL CGEventPost(tap: .cghidEventTap) input, which moves the actual
# system mouse cursor for the duration of each drag burst. Run this only
# when you are at the machine and able to let the cursor move for a few
# seconds at a time (ChatTabDragLiveProbe prints a notice to stderr before
# each burst).
set -euo pipefail
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
# STABLE path + bundle id (not a fresh mktemp/uuid per run): the real-drag
# checks (2/3) need CGEventPost(tap: .cghidEventTap), which on this machine
# requires a one-time Accessibility/Input Monitoring grant in System
# Settings > Privacy & Security. That grant is keyed to this app's identity
# (bundle id + path); a fresh random identity every run could never hold a
# grant across invocations. support/ and captures/ are still wiped each run
# (fresh fixture state); the .app bundle's PATH and bundle id persist so a
# one-time grant survives rebuild-and-rerun cycles.
# The bundle lives under the support dir, NOT /tmp: a reboot wiped the
# /tmp copy (2026-10) and with it the identity the grant was keyed to.
run_dir="${COMMANDEM_TABDRAG_DIR:-$HOME/Library/Application Support/commandem/test-harness/tabdrag}"
bundle_id="dev.commandem.tabdrag.fixed"
app="$run_dir/TabDrag.app"
rm -rf "$run_dir/support" "$run_dir/captures"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
bin="menubar/.build/debug/CommandemMenuBar"
[ -f "$bin" ] || bin="menubar/.build/arm64-apple-macosx/debug/CommandemMenuBar"
cp "$bin" "$app/Contents/MacOS/Commandem"
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
# Ad-hoc signing (the default) changes the code hash on every rebuild, which
# can drop the Accessibility grant. COMMANDEM_TABDRAG_SIGN_ID names a stable
# local code-signing identity (e.g. a self-signed or Apple Development
# certificate) so the grant survives rebuilds. Kept out of the script on
# purpose: identity names carry personal details.
codesign --force --timestamp=none --sign "${COMMANDEM_TABDRAG_SIGN_ID:--}" "$app" >/dev/null 2>&1
test_pid=""
cleanup() {
    if [ -n "$test_pid" ] && kill -0 "$test_pid" 2>/dev/null; then kill "$test_pid" 2>/dev/null || true; fi
    defaults delete "$bundle_id" >/dev/null 2>&1 || true
}
trap cleanup EXIT
COMMANDEM_HOME="$run_dir/support" COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
COMMANDEM_TABDRAG_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 \
COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 90); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "Tab-drag verification timed out; evidence: $run_dir" >&2
    exit 1
fi
wait "$test_pid" || {
    tail -40 "$run_dir/verification.log" >&2
    echo "Tab-drag verification failed; evidence: $run_dir" >&2
    exit 1
}
status=$(/usr/bin/plutil -extract status raw -o - "$run_dir/captures/tabdrag-verification.json")
test "$status" = "PASS"
echo "Chat-tab drag/close checks verified on the real assembled window with real HID input. Evidence: $run_dir"
cat "$run_dir/captures/tabdrag-verification.json"
