#!/usr/bin/env bash
# commandem native-hold: a board-honored pause on the menubar/Swift build
# worker (scripts/git-hooks/post-commit + menubar-build-worker.sh).
#
# Trigger (2026-10-13 ~06:12): a Claude lane landed menubar/ changes while
# the board held the native slot for codex root25's full Swift gate.
# post-merge still spawned the launchd build worker, which deferred under
# LOAD but would have built anyway after its 10-minute load-defer timeout
# (menubar-build-worker.sh's "load still X%/core after 10m; building anyway"
# escape hatch) -- mid-gate. The coordinator had to `launchctl remove` it by
# hand. Board instructions are not enforcement; this file is.
#
# While a hold is set: post-commit/post-merge still record the requested sha
# in the worker's pending file (so nothing is lost) but refuse to SPAWN a
# new worker, and an already-running worker waits (no timeout, unlike the
# load-defer loop) before starting its NEXT build. Releasing the hold spawns
# the worker immediately if a build is still pending.
#
# Usage:
#   native-hold.sh set <holder> [--force]   write the hold (refuses if one
#                                            exists; --force overwrites)
#   native-hold.sh status                   print the current hold, or none
#   native-hold.sh release                  clear the hold; spawn the worker
#                                            if a build is pending
#
# `make native-hold HOLDER=x` / `make native-release` are thin wrappers.
# COMMANDEM_HOOK_DRYRUN=1 makes `release` print what it would spawn instead
# of actually spawning (the same contract post-commit's DRYRUN honors) --
# this is what makes the behavior testable without a real build.

set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

root="$(git rev-parse --show-toplevel 2>/dev/null)" || { echo "native-hold: not in a git repo" >&2; exit 1; }
cd "$root" || exit 1
common_dir="$(git rev-parse --git-common-dir 2>/dev/null)"
case "$common_dir" in /*) : ;; *) common_dir="$root/$common_dir" ;; esac
hookstate="$common_dir/commandem-hook"
mkdir -p "$hookstate" 2>/dev/null
hold="$hookstate/native-hold"
pending="$hookstate/menubar-build.pending"

warn_hours="${COMMANDEM_NATIVE_HOLD_WARN_HOURS:-8}"

# BSD/macOS date (this whole hook system is macOS-only already: sysctl,
# launchctl, osascript). Empty/non-zero on any parse failure -- a stale-hold
# warning that can't compute an age just stays silent, never crashes.
hold_age_hours() {
    since_epoch="$(date -u -j -f '%Y-%m-%dT%H:%M:%SZ' "$1" +%s 2>/dev/null)" || return 1
    now_epoch="$(date -u +%s)"
    echo $(( (now_epoch - since_epoch) / 3600 ))
}

read_hold() {
    hold_holder="$(sed -n 's/^holder=//p' "$hold" 2>/dev/null | head -1)"
    hold_since="$(sed -n 's/^since=//p' "$hold" 2>/dev/null | head -1)"
}

cmd="${1:-status}"
case "$cmd" in
    set)
        holder="${2:-}"
        [ -n "$holder" ] || { echo "usage: native-hold.sh set <holder> [--force]" >&2; exit 1; }
        if [ -e "$hold" ] && [ "${3:-}" != "--force" ]; then
            read_hold
            echo "native-hold: already held by ${hold_holder:-unknown} (since ${hold_since:-unknown}); use --force to override." >&2
            exit 1
        fi
        { echo "holder=$holder"; echo "since=$(date -u +%FT%TZ)"; } > "$hold"
        echo "native-hold: set by $holder. Swift build spawns are paused until 'native-hold.sh release' (or 'make native-release')."
        ;;
    status)
        if [ ! -e "$hold" ]; then
            echo "native-hold: none."
            exit 0
        fi
        read_hold
        echo "native-hold: held by ${hold_holder:-unknown} since ${hold_since:-unknown}."
        age="$(hold_age_hours "${hold_since:-}" 2>/dev/null || true)"
        if [ -n "$age" ] && [ "$age" -ge "$warn_hours" ] 2>/dev/null; then
            echo "native-hold: WARNING held for ${age}h (>= ${warn_hours}h) -- confirm it is still needed. It will NOT auto-release." >&2
        fi
        ;;
    release)
        if [ ! -e "$hold" ]; then
            echo "native-hold: none; nothing to release."
            exit 0
        fi
        read_hold
        rm -f "$hold"
        echo "native-hold: released (was held by ${hold_holder:-unknown})."
        if [ ! -e "$pending" ]; then
            exit 0
        fi
        sha="$(cat "$pending" 2>/dev/null)"
        if [ "${COMMANDEM_HOOK_DRYRUN:-}" = "1" ]; then
            echo "native-hold: DRYRUN would spawn the build worker for pending ${sha:-HEAD}."
            exit 0
        fi
        echo "native-hold: pending build ${sha:-HEAD} found; starting the worker."
        lockdir="$hookstate/menubar-build.lock"
        log="$hookstate/menubar-build.log"
        failed="$hookstate/menubar-build.failed"
        buildtree="$hookstate/build-tree"
        appfailed="$HOME/Library/Application Support/Commandem/hook_build_failed"
        label="com.commandem.menubar-build"
        if ! mkdir "$lockdir" 2>/dev/null; then
            echo "native-hold: a build worker is already running; it will pick up the pending build on release (it waits on this same hold file)." >&2
            exit 0
        fi
        worker="$hookstate/menubar-build-worker.sh"
        cp "$root/scripts/git-hooks/menubar-build-worker.sh" "$worker"
        chmod 700 "$worker"
        launchctl remove "$label" >/dev/null 2>&1 || true
        if command -v launchctl >/dev/null 2>&1 && \
           launchctl submit -l "$label" -o /dev/null -e /dev/null -- /bin/sh "$worker" \
             "$root" "$lockdir" "$pending" "$log" "$hookstate/last-installed-swift-sha" \
             "$failed" "$buildtree" "$appfailed" "$HOME" "$label"; then
            :
        else
            echo "native-hold: WARNING launchd submit failed; falling back to nohup (the harness may reap it)." >&2
            nohup /bin/sh "$worker" "$root" "$lockdir" "$pending" "$log" \
              "$hookstate/last-installed-swift-sha" "$failed" "$buildtree" "$appfailed" "$HOME" "$label" \
              >/dev/null 2>&1 &
        fi
        ;;
    *)
        echo "usage: native-hold.sh set <holder> [--force] | status | release" >&2
        exit 1
        ;;
esac
