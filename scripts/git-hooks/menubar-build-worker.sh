#!/bin/sh
# launchd-owned worker for scripts/git-hooks/post-commit. Positional arguments
# keep paths out of a generated shell program and let launchctl detach the build
# from an agent harness that reaps its own process group.
set -u

[ "$#" -eq 10 ] || exit 2
root="$1"; lockdir="$2"; pending="$3"; log="$4"; shafile="$5"
failed="$6"; buildtree="$7"; appfailed="$8"; home_dir="$9"
label="${10}"

export HOME="$home_dir"
export PATH="/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin:${PATH:-}"
cd "$root" || exit 0
echo "$$" > "$lockdir/pid"
trap 'rm -rf "$lockdir" 2>/dev/null' EXIT

# hookstate is lockdir's parent ($hookstate/menubar-build.lock) -- derived,
# not a new positional arg, so the "$# -eq 10" contract above stays unchanged.
hookstate="$(dirname "$lockdir")"
hold="$hookstate/native-hold"

# LOG ROTATION (2026-10-20 audit): the log used to be truncated (`: > "$log"`)
# at the START of every single iteration, so the one surviving failure log
# ("load still 94%/core after 10m; building anyway") was the ONLY evidence
# that ever accumulated -- no build-duration history could survive past the
# very next commit, which is exactly the record this fix needs to exist. The
# log is now append-only, with a per-build header/footer (sha, start/end
# timestamp, wall seconds, exit status) so a build's duration is readable
# after the fact, and a size cap keeps it from growing forever: once it
# crosses $log_cap_bytes it rotates to "$log.1" (overwriting any older .1),
# so at most ~2x the cap survives on disk. COMMANDEM_BUILD_LOG_CAP_BYTES is a
# test seam (the default is real-world sized; a test wants to force a
# rotation without writing 2MB of fixture data).
log_cap_bytes="${COMMANDEM_BUILD_LOG_CAP_BYTES:-2097152}"
rotate_log_if_needed() {
    # Checked BEFORE writing a new header, never after, so a rotation can
    # never split one build's own header/footer across both files.
    [ -f "$log" ] || return 0
    size="$(/usr/bin/stat -f %z "$log" 2>/dev/null || echo 0)"
    [ "$size" -ge "$log_cap_bytes" ] 2>/dev/null && mv -f "$log" "${log}.1" 2>/dev/null
    return 0
}
log_footer() {
    # $1: exit label (a numeric exit status, or "skip"/"error" for a path
    # that never reaches an actual build.sh invocation).
    {
        echo "   end=$(date -u +%FT%TZ)"
        echo "   wall=$(( $(date -u +%s) - start_epoch ))s"
        echo "   exit=$1"
    } >> "$log"
}

# LOAD WAIT, NARROWED TO AN ACTUAL BUILD (2026-10-20 audit): this used to
# poll raw system load (`vm.loadavg`) for up to 10 MINUTES before building
# anyway. On this machine ambient load from unrelated agent sessions sits
# high most of the day -- the only surviving log line shows exactly that
# ("load still 94%/core after 10m; building anyway") -- so the wait almost
# always ran to its full cap on every single commit, adding up to 10 minutes
# of commit-to-installed latency, and then built anyway regardless: the wait
# bought nothing but latency. What the wait is actually FOR (this worker's
# own "nice -n" discipline just below says so) is not fighting another
# Swift/Xcode build for CPU -- it has nothing to do with load caused by a
# dozen unrelated claude/codex agent processes doing non-build work. So:
# wait only while another Swift/Xcode BUILD is LITERALLY running, and cap
# the wait far shorter (2 minutes, not 10) -- unlike ambient load, a real
# build in progress resolves on its own within minutes almost always, so a
# short cap rarely fires, and when it does it still never silently skips the
# requested build. COMMANDEM_BUILD_WAIT_CAP_SECONDS / _INTERVAL_SECONDS are
# test seams (production default: 120s cap, 10s poll).
build_wait_cap="${COMMANDEM_BUILD_WAIT_CAP_SECONDS:-120}"
build_wait_interval="${COMMANDEM_BUILD_WAIT_INTERVAL_SECONDS:-10}"
# COMMANDEM_BUILD_WORKER_PGREP is a test seam (point it at a fake that
# records calls and answers from a controllable state file); production
# always resolves the real `pgrep` off PATH.
pgrep_bin="${COMMANDEM_BUILD_WORKER_PGREP:-pgrep}"
swift_build_running() {
    # Match by process NAME (pgrep's default mode, not -f/full-command), so
    # this can never match our OWN pgrep invocation, or an unrelated process
    # that merely mentions "swift" somewhere on its command line -- only an
    # actual swift-frontend (the per-file compiler), swift-build (SwiftPM's
    # build-system driver), or xcodebuild (Xcode's own CLI build) process.
    "$pgrep_bin" -x 'swift-frontend|swift-build|xcodebuild' >/dev/null 2>&1
}

rc=0; reason=""; sha=""
while [ -e "$pending" ]; do
    sha="$(cat "$pending" 2>/dev/null)"; rm -f "$pending"
    [ -n "$sha" ] || sha="$(git rev-parse HEAD)"
    rotate_log_if_needed
    start_epoch="$(date -u +%s)"
    {
        echo "== build $sha"
        echo "   start=$(date -u +%FT%TZ)"
    } >> "$log"

    # NATIVE HOLD (scripts/git-hooks/native-hold.sh): a board-declared pause
    # on the native build slot, set AFTER this worker was already spawned
    # (post-commit's own hold check only stops a NEW spawn). Wait here with
    # NO timeout -- unlike the load-defer loop below, a native hold must
    # never resolve into "building anyway". native-hold.sh release re-spawns
    # a worker if none is alive when it clears the hold, so this loop only
    # needs to cover the case where one already is.
    if [ -e "$hold" ]; then
        holder="$(sed -n 's/^holder=//p' "$hold" 2>/dev/null | head -1)"
        echo "native hold by ${holder:-unknown}; waiting before building $sha" >> "$log"
        while [ -e "$hold" ]; do
            sleep 30
        done
        echo "native hold released; resuming build of $sha" >> "$log"
    fi

    # Recheck monotonicity at build time: an earlier queued build may have
    # installed after the hook that submitted this worker returned.
    last="$(cat "$shafile" 2>/dev/null)"
    if [ -n "$last" ] && git cat-file -e "${last}^{commit}" 2>/dev/null \
       && ! git merge-base --is-ancestor "$last" "$sha" 2>/dev/null \
       && git cherry "$sha" "$last" 2>/dev/null | grep -q "^+"; then
        echo "skip: $sha does not contain last-installed $last (would regress the app)" >> "$log"
        log_footer skip
        continue
    fi

    # Build from the exact commit in the private persistent worktree.
    if [ ! -e "$buildtree/.git" ]; then
        rm -rf "$buildtree" 2>/dev/null
        git worktree prune 2>/dev/null
        if ! git worktree add --detach "$buildtree" "$sha" >>"$log" 2>&1; then
            log_footer error
            rc=1; reason="git worktree add failed"; break
        fi
    elif ! git -C "$buildtree" checkout --detach -q "$sha" >>"$log" 2>&1; then
        log_footer error
        rc=1; reason="checkout of $sha in build tree failed"; break
    fi

    # Defer only while another Swift/Xcode build is ACTUALLY running (see
    # the doctrine comment above); never silently skip the requested build.
    waited=0
    while swift_build_running; do
        if [ "$waited" -ge "$build_wait_cap" ]; then
            echo "another Swift build still running after ${build_wait_cap}s; building anyway" >> "$log"; break
        fi
        [ "$waited" -eq 0 ] && echo "deferring: another Swift build is running" >> "$log"
        sleep "$build_wait_interval"; waited=$((waited + build_wait_interval))
    done

    # no-kill install: the running app stays up until the owner relaunches.
    # nice -n 10 (not the old -n 19, the WORST/lowest scheduling priority a
    # process can request): -19 let an already-saturated machine starve this
    # build indefinitely behind everything else queued on the box, which
    # combined with the old 10-minute load wait above to make a
    # commit-to-installed latency measured in many minutes; -n 10 still
    # yields to interactive/foreground work without being parked behind the
    # entire machine.
    (cd "$buildtree" && COMMANDEM_INSTALL_FROM_WORKTREE=1 COMMANDEM_SWIFT_JOBS=2 nice -n 10 ./menubar/build.sh release install) >>"$log" 2>&1
    build_rc=$?
    log_footer "$build_rc"
    if [ "$build_rc" -eq 0 ]; then
        rc=0
        echo "$sha" > "$shafile"
        rm -f "$failed" "$appfailed"
    else
        rc=1; reason="build.sh failed (exit $build_rc)"; break
    fi
done

if [ "$rc" != 0 ]; then
    {
        echo "sha=$sha"; echo "at=$(date -u +%FT%TZ)"; echo "reason=$reason"; echo "log=$log"
        echo "---"; tail -20 "$log" 2>/dev/null
    } > "$failed"
    cp "$failed" "$appfailed" 2>/dev/null
    echo "$sha" > "$pending"
    osascript -e "display notification \"menubar build FAILED at $(echo "$sha" | cut -c1-8) — see commandem doctor\" with title \"commandem post-commit\"" >/dev/null 2>&1
fi

# `launchctl submit` creates an inferred KeepAlive job on current macOS.
# Without explicitly removing it, launchd restarts this already-drained worker
# every few seconds. Removing the submitted job makes this a true one-shot.
# The nohup fallback has no loaded job, so this is a harmless no-op there.
launchctl remove "$label" >/dev/null 2>&1 || true
