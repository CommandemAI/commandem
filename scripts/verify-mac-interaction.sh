#!/usr/bin/env bash
# Mac interaction coverage, VM only (Mission m-10ee9e67, task t-6e9c4674):
# native menus fire, window sheets dismiss on Escape, Tab walks every Settings
# route, and a Settings choice survives a relaunch. Two launches of one
# throwaway bundle id (own support dir and defaults domain), never the owner's
# running app. Same doctrine as verify-tab-cycle.sh.
#
#   ./scripts/vm-run.sh -- ./scripts/verify-mac-interaction.sh --skip-build
#   COMMANDEM_INTERACTION_PLANT=esc-skipped ...   # that check must go red
#     (plants: menu-no-fire, esc-skipped, tab-skipped, persist-skipped)
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
run_dir=$(mktemp -d /tmp/commandem-macinteraction.XXXXXX)
bundle_id="dev.commandem.macinteraction.$(uuidgen | tr '[:upper:]' '[:lower:]')"
app="$run_dir/MacInteraction.app"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
bin="menubar/.build/debug/CommandemMenuBar"
[ -f "$bin" ] || bin="menubar/.build/arm64-apple-macosx/debug/CommandemMenuBar"
cp "$bin" "$app/Contents/MacOS/Commandem"
# The debug binary finds Sparkle and the resource bundles through @loader_path,
# so they must sit beside the copy (the first VM run died in dyld without them).
cp -R "$(dirname "$bin")"/*.framework "$(dirname "$bin")"/*.bundle "$app/Contents/MacOS/" 2>/dev/null || true
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
# No codesign: the copied debug binary keeps its own valid ad-hoc signature, and
# sealing the bundle fails on the frameworks and resource bundles beside it.
test_pid=""
cleanup() {
    if [ -n "$test_pid" ] && kill -0 "$test_pid" 2>/dev/null; then kill "$test_pid" 2>/dev/null || true; fi
    defaults delete "$bundle_id" >/dev/null 2>&1 || true
    defaults delete Commandem-harness >/dev/null 2>&1 || true   # the harness domain both launches share
}
trap cleanup EXIT
# Tab must reach buttons and pickers, not only text fields. The guest is a
# throwaway VM; this is full keyboard access, scoped to it.
[ "${COMMANDEM_IN_VM:-}" = "1" ] && defaults write -g AppleKeyboardUIMode -int 3 || true

launch() {
    local phase="$1"
    COMMANDEM_HOME="$run_dir/support" COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
    COMMANDEM_INTERACTION_ONLY=1 COMMANDEM_INTERACTION_PHASE="$phase" \
    COMMANDEM_HARNESS_KEEP_PREFS="$([ "$phase" = 2 ] && echo 1 || echo 0)" \
    COMMANDEM_INTERACTION_PLANT="${COMMANDEM_INTERACTION_PLANT:-}" COMMANDEM_LIVE_COMPOSITE=0 \
    COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
        "$app/Contents/MacOS/Commandem" > "$run_dir/phase$phase.log" 2>&1 &
    test_pid=$!
    for _ in $(seq 1 180); do
        kill -0 "$test_pid" 2>/dev/null || break
        sleep 1
    done
    if kill -0 "$test_pid" 2>/dev/null; then
        kill "$test_pid" 2>/dev/null || true
        echo "mac-interaction phase $phase timed out; evidence: $run_dir" >&2
        return 124
    fi
    local code=0
    wait "$test_pid" || code=$?
    test_pid=""
    echo "--- phase $phase (exit $code) ---"
    grep -E 'commandem-interaction:' "$run_dir/phase$phase.log" || true
    # A crash (exit 134) prints nothing above; show what the process said.
    if [ "$code" != 0 ]; then echo "--- tail of phase $phase log ---"; grep -v renderwatch "$run_dir/phase$phase.log" | tail -25; fi
    return "$code"
}

p1=0; p2=0
launch 1 || p1=$?
launch 2 || p2=$?
echo "--- mac-interaction: phase1 exit $p1, phase2 exit $p2; evidence: $run_dir ---"
[ "$p1" = 0 ] && [ "$p2" = 0 ]
