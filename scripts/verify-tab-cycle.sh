#!/usr/bin/env bash
# Real-window verification of Option+Tab chat-tab cycling: does it cycle the
# selected tab, or does it reproduce the owner-reported regression ("created
# a new chat tab instead of cycling")? Same isolated throwaway-bundle
# doctrine as verify-tab-click.sh / verify-tab-drag.sh -- never the
# already-running, actively-used /Applications/Commandem.app.
#
# Delivers a real NSEvent keyDown via NSApp.sendEvent (no mouse movement,
# so no CGEventPost warning here -- see ChatTabCycleLiveProbe's header for
# why this level of input is sufficient for a menu-key-equivalent check).
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
run_dir=$(mktemp -d /tmp/commandem-tabcycle.XXXXXX)
bundle_id="dev.commandem.tabcycle.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/TabCycle.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
bin="menubar/.build/debug/CommandemMenuBar"
[ -f "$bin" ] || bin="menubar/.build/arm64-apple-macosx/debug/CommandemMenuBar"
cp "$bin" "$app/Contents/MacOS/Commandem"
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
COMMANDEM_TABCYCLE_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 \
COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 60); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "Tab-cycle verification timed out; evidence: $run_dir" >&2
    exit 1
fi
set +e
wait "$test_pid"
code=$?
set -e
echo "--- tabcycle-verification.json ---"
cat "$run_dir/captures/tabcycle-verification.json" 2>/dev/null || echo "(not written)"
if [ "$code" != "0" ]; then
    echo "Tab-cycle check exited $code (FAIL or BLOCKED is expected on an unfixed build -- see the JSON above); evidence: $run_dir" >&2
fi
exit "$code"
