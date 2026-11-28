#!/usr/bin/env bash
# Real-window Saved Views verification without live agents, account changes,
# the real registry, or the installed Commandem bundle/CLI. Each run gets a
# distinct app preference domain and a temporary Commandem support directory.
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
cd "$(dirname "$0")/.."
cd menubar
./swiftpm.sh build --jobs 2 -c debug
cd ..
run_dir=$(mktemp -d /tmp/commandem-saved-views.XXXXXX)
bundle_id="dev.commandem.savedviews.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/SavedViews.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
cp menubar/.build/debug/CommandemMenuBar "$app/Contents/MacOS/Commandem"
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
codesign --force --timestamp=none --sign - "$app" >/dev/null 2>&1
trap 'defaults delete "$bundle_id" >/dev/null 2>&1 || true' EXIT
COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
COMMANDEM_SAVED_VIEWS_ONLY=1 COMMANDEM_LIVE_COMPOSITE=1 COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
    "$app/Contents/MacOS/Commandem" > "$run_dir/verification.log" 2>&1 &
test_pid=$!
for _ in $(seq 1 60); do
    kill -0 "$test_pid" 2>/dev/null || break
    sleep 1
done
if kill -0 "$test_pid" 2>/dev/null; then
    kill "$test_pid" 2>/dev/null || true
    echo "Saved Views verification timed out; evidence: $run_dir" >&2
    exit 1
fi
wait "$test_pid" || {
    tail -20 "$run_dir/verification.log" >&2
    echo "Saved Views verification failed; evidence: $run_dir" >&2
    exit 1
}
for name in saved-views-01-two-agents saved-views-02-menu saved-views-03-default-restored; do
    test -s "$run_dir/captures/$name.png"
done
test -s "$run_dir/captures/saved-view-restored.json"
test -s "$run_dir/captures/00i-project-saved-views.png"
echo "Saved Views complete-layout default verified. Evidence: $run_dir"
