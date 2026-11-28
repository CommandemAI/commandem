#!/usr/bin/env bash
# Mission 662 task 9: real-window verification of the pane-switch
# pill-callback routing fix (commit e2dfc9171) without touching the
# already-running, actively-used installed Commandem.app. Same isolated
# throwaway-bundle doctrine as verify-chat-autoscroll.sh / verify-saved-views.sh.
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
run_dir=$(mktemp -d /tmp/commandem-tabclick.XXXXXX)
bundle_id="dev.commandem.tabclick.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/TabClick.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
# Prefer the `.build/debug` convenience symlink; some toolchain routings on
# this machine fall back to SwiftPM's native build system, which does not
# always create it, so fall back to the arch-qualified path directly.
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
COMMANDEM_TABCLICK_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 \
COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 60); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "Tab-click verification timed out; evidence: $run_dir" >&2
    exit 1
fi
wait "$test_pid" || {
    tail -25 "$run_dir/verification.log" >&2
    echo "Tab-click verification failed; evidence: $run_dir" >&2
    exit 1
}
status=$(/usr/bin/plutil -extract status raw -o - "$run_dir/captures/tabclick-verification.json")
test "$status" = "PASS"
presses=$(/usr/bin/plutil -extract actualMousePresses raw -o - "$run_dir/captures/tabclick-verification.json")
test "$presses" -eq 1

# Screenshots are best-effort supplementary evidence only (the verdict above
# is decided from real ChatTabStore state, not pixels); the chat pane's own
# List/ScrollView content is a Core-Animation-hosted surface cacheDisplay can
# under-capture (same class as the sidebar), so a missing PNG is noted, not fatal.
for name in tabclick-01-pane-a tabclick-02-pane-b-before-click tabclick-03-pane-b-after-click tabclick-04-final; do
    test -s "$run_dir/captures/$name.png" || echo "note: $name.png missing or empty (best-effort capture only)" >&2
done
echo "Tab-click routing verified on the real assembled window with one real mouse press. Evidence: $run_dir"
