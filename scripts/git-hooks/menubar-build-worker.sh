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

rc=0; reason=""; sha=""
while [ -e "$pending" ]; do
    sha="$(cat "$pending" 2>/dev/null)"; rm -f "$pending"
    [ -n "$sha" ] || sha="$(git rev-parse HEAD)"
    : > "$log"
    echo "== build $sha at $(date -u +%FT%TZ)" >> "$log"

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
        continue
    fi

    # Build from the exact commit in the private persistent worktree.
    if [ ! -e "$buildtree/.git" ]; then
        rm -rf "$buildtree" 2>/dev/null
        git worktree prune 2>/dev/null
        if ! git worktree add --detach "$buildtree" "$sha" >>"$log" 2>&1; then
            rc=1; reason="git worktree add failed"; break
        fi
    elif ! git -C "$buildtree" checkout --detach -q "$sha" >>"$log" 2>&1; then
        rc=1; reason="checkout of $sha in build tree failed"; break
    fi

    # Defer under load, but never silently skip the requested build.
    waited=0
    while :; do
        cores="$(sysctl -n hw.ncpu 2>/dev/null || echo 8)"
        load="$(sysctl -n vm.loadavg 2>/dev/null | awk '{print $2}')"
        busy="$(echo "${load:-0} $cores" | awk '{printf "%d", ($1/$2)*100}')"
        [ "$busy" -lt 60 ] && break
        if [ "$waited" -ge 600 ]; then
            echo "load still ${busy}%/core after 10m; building anyway" >> "$log"; break
        fi
        [ "$waited" -eq 0 ] && echo "deferring: load ${busy}%/core (limit 60%)" >> "$log"
        sleep 30; waited=$((waited + 30))
    done

    # no-kill install: the running app stays up until the owner relaunches.
    if (cd "$buildtree" && COMMANDEM_INSTALL_FROM_WORKTREE=1 nice -n 19 ./menubar/build.sh release install) >>"$log" 2>&1; then
        rc=0
        echo "$sha" > "$shafile"
        rm -f "$failed" "$appfailed"
    else
        rc=1; reason="build.sh failed (exit $?)"; break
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
