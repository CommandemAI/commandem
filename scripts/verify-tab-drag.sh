#!/usr/bin/env bash
# Real-window verification of the chat-tab DRAG surface: same-pane reorder,
# the self-drop refusal (e85ea6e44), a cross-pane move of the first tab (the
# gap docs/design-pane-tab-transfer.md discloses as never separately
# re-driven live), and the first tab's close behavior (sole tab vs a
# sibling present). As of the AppKit drag port
# (docs/design-tab-strip-appkit-drag.md, Mission m-22f667f4), the strip it
# drives is a real NSDraggingSession per chip, not SwiftUI .draggable/
# .dropDestination -- the assertions (order, selection, namespace identity)
# are unchanged; only what's being driven underneath changed. Same isolated
# throwaway-bundle doctrine as verify-tab-click.sh / verify-chat-autoscroll.sh
# / verify-saved-views.sh -- never the already-running, actively-used
# /Applications/Commandem.app.
#
# Drives REAL CGEventPost(tap: .cghidEventTap) input, which moves the actual
# system mouse cursor for the duration of each drag burst. Run this only
# when you are at the machine and able to let the cursor move for a few
# seconds at a time (ChatTabDragLiveProbe prints a notice to stderr before
# each burst).
#
# NO ACCESSIBILITY GRANT IS NEEDED OR EXPECTED (corrected 2026-10-15; an
# earlier draft of this script's comments overclaimed one). HIDInput's own
# header (ChatTabDragLiveProbe.swift) already records that a
# `.cghidEventTap` post needs none -- AXIsProcessTrusted() stayed false on
# the machine that proved it -- and the owner's current Mac has no
# Accessibility category under Privacy & Security at all. The Swift harness
# preflights with CGPreflightPostEventAccess() before its first HID burst
# and fails LOUDLY, naming the denial, if event posting is ever actually
# blocked on some other machine's posture -- so a permission denial can
# never silently read as "the drag doesn't work."
set -euo pipefail
. "$(dirname "$0")/lib/refuse_host_activate.sh"
cd "$(dirname "$0")/.."
if [ "${1:-}" != "--skip-build" ]; then
    (cd menubar && GOMAXPROCS=2 ./swiftpm.sh build --jobs 2 -c debug)
fi
# STABLE path + bundle id (not a fresh mktemp/uuid per run): even though no
# grant is currently required (see the header above), a stable identity
# costs nothing and means this script keeps working unchanged if some future
# machine's posture DOES gate event posting -- any grant would be keyed to
# this app's identity (bundle id + path), and a fresh random identity every
# run could never hold one across invocations. support/ and captures/ are
# still wiped each run (fresh fixture state); only the .app bundle's PATH
# and bundle id persist.
# The bundle lives under the support dir, NOT /tmp: a reboot wiped the
# /tmp copy (2026-10) and with it the identity the grant was keyed to.
run_dir="${COMMANDEM_TABDRAG_DIR:-$HOME/Library/Application Support/commandem/test-harness/tabdrag}"
# Auto-source sign.env beside the harness bundle, if present, so a caller
# never has to remember the exact `set -a; . .../sign.env; set +a`
# incantation (and can't accidentally sign with a DIFFERENT identity than a
# prior run by forgetting it). An explicit COMMANDEM_TABDRAG_SIGN_ID already
# set in the environment still wins -- sign.env only fills the gap, it never
# overrides a value the caller deliberately set.
if [ -z "${COMMANDEM_TABDRAG_SIGN_ID:-}" ] && [ -f "$run_dir/sign.env" ]; then
    set -a
    # shellcheck disable=SC1091
    . "$run_dir/sign.env"
    set +a
fi
bundle_id="dev.commandem.tabdrag.fixed"
app="$run_dir/TabDrag.app"
rm -rf "$run_dir/support" "$run_dir/captures"
mkdir -p "$app/Contents/MacOS" "$run_dir/support" "$run_dir/captures"
bin="menubar/.build/debug/CommandemMenuBar"
[ -f "$bin" ] || bin="menubar/.build/arm64-apple-macosx/debug/CommandemMenuBar"
cp "$bin" "$app/Contents/MacOS/Commandem"
# The binary finds Sparkle through @loader_path, so the framework built
# beside it must sit beside the copy too (dyld aborted the copied binary
# with "Library not loaded: @rpath/Sparkle.framework" in the VM, 2026-12-10).
if [ -d "$(dirname "$bin")/Sparkle.framework" ]; then
    rm -rf "$app/Contents/MacOS/Sparkle.framework"
    cp -R "$(dirname "$bin")/Sparkle.framework" "$app/Contents/MacOS/"
fi
cp menubar/Resources/Info.plist "$app/Contents/Info.plist"
/usr/libexec/PlistBuddy -c "Set :CFBundleIdentifier $bundle_id" "$app/Contents/Info.plist"
# Ad-hoc signing (the default) changes the code hash on every rebuild, which
# could drop any identity-keyed permission grant were one ever required.
# COMMANDEM_TABDRAG_SIGN_ID names a stable local code-signing identity (e.g.
# a self-signed or Apple Development certificate) so a stable signature
# survives rebuilds regardless. Kept out of the script on purpose: identity
# names carry personal details. sign.env beside the harness bundle sets it.
codesign --force --timestamp=none --sign "${COMMANDEM_TABDRAG_SIGN_ID:--}" "$app" >/dev/null 2>&1
test_pid=""
cleanup() {
    if [ -n "$test_pid" ] && kill -0 "$test_pid" 2>/dev/null; then kill "$test_pid" 2>/dev/null || true; fi
    defaults delete "$bundle_id" >/dev/null 2>&1 || true
}
trap cleanup EXIT
COMMANDEM_HOME="$run_dir/support" COMMANDEM_SUPPORT_DIR="$run_dir/support" COMMANDEM_SOAK=1 \
COMMANDEM_TABDRAG_ONLY=1 COMMANDEM_LIVE_COMPOSITE=0 \
COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1 COMMANDEM_LIVE_SNAPSHOT="$run_dir/captures" \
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
