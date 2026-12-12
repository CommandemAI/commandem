#!/usr/bin/env bash
# commandem pre-push: roadmap-commit binding.
#
# Why a HOOK and not a directive: the context-measurement data
# (docs/measure-analysis-2026-08.md) found instruction-shaped directives
# measure INERT -- "keep the roadmap current" as prose moved behavior at
# neither end of the model range. Deterministic enforcement is the lever
# that actually works. And it binds per-PUSH, not per-commit, so small
# atomic commits stay cheap and nobody is pushed toward mega-commits.
#
# Behavior: refuse a push whose OUTGOING commits include a feat/fix/perf
# subject unless (a) the outgoing diff changes the managed [[mission]] block
# in commandem.toml / polaris.toml, or (b) some outgoing commit message
# carries a trailer line `Mission: <n>` naming a Mission that exists in the
# manifest. chore/docs/test/style/refactor-only pushes pass untouched.
# A repo with NO manifest passes silently (the hook is fleet-distributable
# via `commandem health --apply` later; it must be safe to drop anywhere).
#
# Roadmap binding uses Git plumbing and grep/awk. The write-window gate calls
# a narrow Commandem entry that reads local state without running startup.
#
# Install with `make hooks`. Escape hatch, per the repo's escape-hatch
# doctrine (named, disclosed, opt-in):
#   COMMANDEM_SKIP_ROADMAP_CHECK=1 git push ...

set -uo pipefail

# SANITIZE THE HOOK ENVIRONMENT (git-metadata corruption postmortem,
# 2026-08-13). git exports GIT_DIR into hook environments -- ABSOLUTE, and
# for a push from a linked worktree it is that worktree's PRIVATE gitdir
# (.git/worktrees/<name>). Everything this hook spawns inherits it, and an
# absolute GIT_DIR OVERRIDES -C/cwd repo discovery. So any child down the
# delegate chain that shells git "in a fixture" -- a test's `git init
# --bare`, `git config user.*`, `git add -A`, however carefully pinned with
# -C -- silently operates on THIS repo instead: core.bare=true lands in the
# SHARED config (config resolves through commondir, so a worktree push
# corrupts every checkout; each repair was undone by the next push), a
# fixture identity replaces user.name/user.email (a day of commits authored
# "Test <test@test.com>"), and a fixture `git add` phantom-stages the
# pushing worktree's entire index as deleted. All three were reproduced
# end-to-end from these exact shapes; TestPrePushScrubsGitEnv pins this
# scrub. The hook's own git calls need no GIT_DIR: hooks run with cwd at
# the repo (or worktree) top level, where normal discovery is correct.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

# TRAILERS-ONLY MODE: the git PATH shim (internal/stashguard) runs this hook
# with COMMANDEM_TRAILERS_ONLY=1 BEFORE it contacts the remote, so a bad
# Mission trailer fails fast. In that mode only the trailer verification
# below runs (no push lock, audit line, write-window or wip checks: the real
# push runs the full hook right after) and a pass exits 0 right after it.
tro="${COMMANDEM_TRAILERS_ONLY:-}"

# PUSH SERIALIZATION: keep the claim until the owning git process exits,
# not merely until this hook finishes its checks.
if [ -n "$tro" ]; then
    :
elif command -v python3 >/dev/null 2>&1; then
python3 - "$(git rev-parse --git-common-dir)/commandem-push.lock" "$PPID" <<'PYLOCK'
import fcntl, json, os, subprocess, sys, time
path, owner = sys.argv[1], int(sys.argv[2])
# Direct hook probes have no owning Git push to serialize.
parent = subprocess.run(['ps', '-o', 'comm=', '-p', str(owner)], capture_output=True, text=True)
if parent.returncode == 0 and os.path.basename(parent.stdout.strip()) not in ('git', 'git.exe'):
    sys.exit(0)
def birth(pid):
    r = subprocess.run(['ps', '-o', 'lstart=', '-p', str(pid)], capture_output=True, text=True, env={**os.environ, 'LC_ALL': 'C', 'TZ': 'UTC'})
    return r.stdout.strip() if r.returncode == 0 else ''
stamp = birth(owner)
if not stamp:
    sys.exit('pre-push: cannot verify owning Git process')
started = time.monotonic()
announced = False
while True:
    with open(path, 'a+', encoding='utf8') as file:
        os.chmod(path, 0o600)
        fcntl.flock(file, fcntl.LOCK_EX)
        file.seek(0)
        raw = file.read()
        try:
            held = json.loads(raw) if raw else {}
        except ValueError:
            sys.exit('pre-push: corrupt push owner record; inspect ' + path)
        if held.get('pid') == owner and held.get('birth') == stamp:
            break  # Repeat checks by the same owning Git process are reentrant.
        if not held or not birth(held['pid']) or birth(held['pid']) != held['birth']:
            file.seek(0); file.truncate()
            json.dump({'pid': owner, 'birth': stamp}, file)
            file.flush(); os.fsync(file.fileno())
            break
        if not announced:
            print('pre-push: waiting for Git push pid ' + str(held['pid']), file=sys.stderr, flush=True)
            announced = True
    if time.monotonic() - started > 3600:
        sys.exit('pre-push: timed out waiting for concurrent push')
    time.sleep(0.2)
PYLOCK
[ "$?" -eq 0 ] || exit 1
else
    echo "pre-push: python3 unavailable; concurrent-push serialization skipped." >&2
fi
# END PUSH SERIALIZATION

# HOOK TIMING (2026-11-12, build-optimization findings): commit-time and
# pre-push cost were estimates because no hook logged its own duration.
# Append tab-separated rows to <git common dir>/commandem-hook/hook-timing.log,
# shared by every worktree of the repository:
#   start(UTC) end(UTC) seconds hook exported-tree-or-dash exit-code worktree
# An export gets its own row so a multi-ref run never attributes time to HEAD.
_ct_start="$(date +%s)"
_ct_start_iso="$(date -u +%FT%TZ)"
_ct_tree=""
_ct_logged=0
_pp_tree=""
_pp_locked=0
_ct_common="$(cd "$(git rev-parse --git-common-dir)" && pwd -P)" || exit 1
_ct_dir="$_ct_common/commandem-hook"
_ct_write_timing() {
    (
        umask 077
        local end
        end="$(date +%s)"
        mkdir -p "$_ct_dir" &&
            printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$_ct_start_iso" "$(date -u +%FT%TZ)" \
                "$((end - _ct_start))" "pre-push" "${_ct_tree:--}" "$1" "$(pwd -P)" \
                >> "$_ct_dir/hook-timing.log"
    ) 2>/dev/null || true
}
_ct_finish() {
    local rc=$?
    if [ -n "$_ct_tree" ] || [ "$_ct_logged" = 0 ] || [ "$rc" != 0 ]; then
        _ct_write_timing "$rc"
    fi
    if [ -n "${_pp_tree:-}" ]; then
        rm -rf -- "$_pp_tree" 2>/dev/null
    fi
    return "$rc"
}
trap _ct_finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# Read the stdin ref list ONCE, up front, into a variable. git's pre-push
# protocol feeds the ref list over a pipe (fd 0), which can only be
# consumed once -- so both the push-audit line below (which now records
# which refs are moving) and the roadmap-binding loop further down read
# from this saved copy instead of fd 0 directly.
push_stdin="$(cat)"

# PUBLIC PRIVACY GUARD: active only for the public repo (see the script). Rejects a push whose
# commits touch a private-companion path or add a line matching the privacy patterns, which
# load from untracked files, never from this tree. It runs in EVERY mode, including
# COMMANDEM_TRAILERS_ONLY, so the shim's fast path cannot skip it. When the repo is public
# and python3 is missing while the guard script is present, the push is refused, not waved
# through. The guard script itself is private tooling and is not in the public tree: a public
# checkout without it prints one notice and goes on.
_pg=scripts/git-hooks/public-privacy-guard.py
_pg_public=0
_pg_urls="${2:-} $(git remote get-url origin 2>/dev/null) $(git remote get-url --push origin 2>/dev/null)"
case "$(printf '%s' "$_pg_urls" | tr '[:upper:]' '[:lower:]')" in
    *commandemai/commandem*) _pg_public=1 ;;
esac
[ "$(git config --get commandem.public-guard 2>/dev/null)" = "true" ] && _pg_public=1
if [ ! -f "$_pg" ]; then
    echo "pre-push: public-privacy-guard.py is not in this checkout (private tooling); skipping that check" >&2
elif command -v python3 >/dev/null 2>&1; then
    printf '%s\n' "$push_stdin" | python3 -I "$_pg" --push "${1:-}" "${2:-}" || exit 1
elif [ "$_pg_public" = 1 ]; then
    echo "pre-push: REFUSED: this is the public repo and python3 is missing, so public-privacy-guard.py cannot run" >&2
    exit 1
fi

# PUSH AUDIT (2026-10-20): origin/main twice advanced, seconds after one of
# this repo's own pushes, to a newer local main with NO "update by push" in
# the shared reflog, and the source is unknown. Every `git push` from this
# repo or any worktree runs this hook whatever remote or URL it targets, so
# one content-free line per push (time, remote, url, cwd, process chain,
# refs) names the pusher next time; a mystery push WITHOUT a line here
# bypassed local git entirely. The refs field (added once stdin capture
# landed, above) is what lets a later detector (internal/pushaudit,
# `commandem doctor`) tell "this sha was pushed from here" apart from "it
# only ever showed up via fetch" -- a bare remote/url/cwd/chain line names
# the PUSHER but not WHAT moved.
[ -n "$tro" ] || {
    audit_dir="$(git rev-parse --git-common-dir 2>/dev/null)/commandem-hook"
    mkdir -p "$audit_dir" 2>/dev/null
    chain="" p=$$ n=0
    while [ -n "$p" ] && [ "$p" != "1" ] && [ "$p" != "0" ] && [ $n -lt 8 ]; do
        chain="$chain | $p:$(ps -o comm= -p "$p" 2>/dev/null | tr -d '\n')"
        p="$(ps -o ppid= -p "$p" 2>/dev/null | tr -d ' ')"; n=$((n+1))
    done
    refs=""
    while IFS=' ' read -r rl_ref rl_sha rr_ref rr_sha; do
        [ -z "${rl_ref:-}" ] && continue
        [ -n "$refs" ] && refs="$refs,"
        refs="$refs$rl_sha:$rr_ref"
    done <<<"$push_stdin"
    printf '%s remote=%s url=%s cwd=%s chain=%s refs=%s\n' "$(date -u +%FT%TZ)" "${1:-}" "${2:-}" "$(pwd)" "$chain" "$refs" >> "$audit_dir/push-audit.log"
} 2>/dev/null || true

# An older/missing binary can still run this hook on a host that has never
# recorded a window. Once window state exists, a compatible reader is
# required. Check only possible support roots here, never parse lease files
# in the shell or assume an unrecognized lease is open.
_write_window_state_possible() {
    local root
    for root in "${COMMANDEM_SUPPORT_DIR:-}" "${POLARIS_SUPPORT_DIR:-}" "${COMMANDEM_HOME:-}" "${POLARIS_HOME:-}" \
        "${XDG_DATA_HOME:+$XDG_DATA_HOME/commandem}" "${LOCALAPPDATA:+$LOCALAPPDATA/commandem}" \
        "${HOME:+$HOME/Library/Application Support/commandem}" "${HOME:+$HOME/Library/Application Support/polaris}" \
        "${HOME:+$HOME/.local/share/commandem}"; do
        root="${root#"${root%%[![:space:]]*}"}"
        root="${root%"${root##*[![:space:]]}"}"
        case "$root" in
            '~/'*) root="${HOME:-}/${root:2}" ;;
            '~') root="${HOME:-}" ;;
        esac
        if [[ -n "$root" && ( -e "$root/write-windows" || -L "$root/write-windows" || ( -d "$root" && ! -r "$root" ) ) ]]; then
            return 0
        fi
    done
    return 1
}

_check_write_window() {
    local binary reply code mark="commandem-write-window-preflight-v1"
    binary="$(command -v commandem || true)"
    if [[ -z "$binary" && -n "${HOME:-}" && -x "$HOME/go/bin/commandem" ]]; then
        binary="$HOME/go/bin/commandem"
    fi
    if [[ -n "$binary" ]]; then
        reply="$("$binary" --internal-write-window-preflight </dev/null 2>&1)"
        code=$?
        if [[ "$reply" == "$mark" ]]; then
            return "$code"
        elif [[ "$reply" == "$mark"$'\n'* ]]; then
            printf '%s\n' "${reply#*$'\n'}" >&2
            return "$code"
        fi
    fi
    if _write_window_state_possible; then
        echo "pre-push REFUSED: cannot check write window with the available Commandem. Install a current Commandem before pushing." >&2
        return 1
    fi
    return 0
}

if [[ -n "$push_stdin" && -z "$tro" ]]; then
    _check_write_window || exit 1
fi

# NO WIP ON MAIN: `wip` checkpoints are allowed on agent branches (the
# commit-msg hook permits them off main) but must not reach GitHub through a
# merge into main. Refuse a push to refs/heads/main whose outgoing range holds
# any wip subject and name the commits. Not covered by the roadmap escape hatch.
[ -n "$tro" ] || {
    wip_zero=0000000000000000000000000000000000000000
    wip_fail=0
    while read -r w_lref w_lsha w_rref w_rsha; do
        [ -z "${w_lref:-}" ] && continue
        [ "$w_rref" = "refs/heads/main" ] || continue
        [ "$w_lsha" = "$wip_zero" ] && continue
        if [ "$w_rsha" = "$wip_zero" ]; then
            w_range=("$w_lsha" --not --remotes)
        else
            w_range=("$w_rsha..$w_lsha")
        fi
        # Exact full-sha allowlist (history is not rewritten): read from the
        # pushed commit so the file travels with the push. Prefixes never match.
        w_allow="$(git show "$w_lsha:scripts/git-hooks/prepush-wip-allowlist.txt" 2>/dev/null \
            | sed -e 's/#.*//' -e 's/[[:space:]]//g' | grep -E '^[0-9a-f]{40}$' || true)"
        w_bad=""
        while read -r w_full w_short w_subj; do
            [ -z "${w_full:-}" ] && continue
            if [ -n "$w_allow" ] && printf '%s\n' "$w_allow" | grep -qFx "$w_full"; then
                continue
            fi
            w_bad="${w_bad:+$w_bad$'\n'}$w_short $w_subj"
        done < <(git log --format='%H %h %s' "${w_range[@]}" 2>/dev/null \
            | grep -E '^[0-9a-f]+ [0-9a-f]+ wip(\([a-z0-9._/-]+\))?!?:' || true)
        if [ -n "$w_bad" ]; then
            wip_fail=1
            {
                echo "pre-push REFUSED ($w_lref): wip commits on main."
                echo "Checkpoint commits ('wip: ...') must not reach main. Offending commits:"
                echo "$w_bad" | sed 's/^/  /'
                echo ""
                echo "Fix: squash or reword them on your branch (git rebase -i is not available to agents:"
                echo "use git reset --soft <base> && git commit with a Conventional Commit subject), then land again."
            } >&2
        fi
    done <<<"$push_stdin"
    [ "$wip_fail" = 0 ]
} || exit 1

# FULL SUITE FRESHNESS IS ADVISORY (owner decision 2026-12-10: owner decision; supersedes Mission m-e0a9666c's refusal). Trigger: a push was
# refused on a 124 h stale full suite under load, though the pushed range had
# green scoped tests. The push is gated by its OWN scoped tests (below: the
# changed Go packages and their importers via push-scope.py, the focused Swift
# classes via the pre-push stage), and a recorded green of the exact tree
# covers them (tested-tree.sh). The nightly full suite is a separate health
# signal (`commandem health`, the Bridge), never a push block. A stale, failed
# or inconclusive full suite only prints a WARNING here.
# COMMANDEM_SKIP_FRESH_GREEN_CHECK=1 still works: it silences the warning
# (disclosed on stderr).
[ -n "$tro" ] || {
    fg_script="$(git rev-parse --show-toplevel 2>/dev/null)/scripts/git-hooks/background-suite.sh"
    fg_main=0
    while read -r f_lref f_lsha f_rref f_rsha; do
        [ "${f_rref:-}" = "refs/heads/main" ] && [ "${f_lsha:-}" != "0000000000000000000000000000000000000000" ] && fg_main=1
    done <<<"$push_stdin"
    if [ "$fg_main" = 1 ] && [ -f "$fg_script" ]; then
        if [ "${COMMANDEM_SKIP_FRESH_GREEN_CHECK:-}" = "1" ]; then
            echo "pre-push: full-suite freshness warning SKIPPED (COMMANDEM_SKIP_FRESH_GREEN_CHECK=1)." >&2
        elif ! fg_out="$(bash "$fg_script" freshness 2>&1)"; then
            {
                echo "pre-push WARNING (not a refusal): no recent green full-suite run."
                echo "  $fg_out"
                echo "This push is gated by its own scoped tests; the nightly full suite is a health signal (commandem health)."
            } >&2
        fi
    fi
    true
} || exit 1

if [ "${COMMANDEM_SKIP_ROADMAP_CHECK:-}" = "1" ]; then
    echo "pre-push: roadmap-commit binding SKIPPED (COMMANDEM_SKIP_ROADMAP_CHECK=1)." >&2
    exit 0
fi

zero=0000000000000000000000000000000000000000

# block_of prints the managed roadmap block ([[mission]] lives inside it) of
# <file> as committed at <sha>; empty when the file or block is absent.
# Recognizes the legacy pre-rename polaris markers too.
block_of() {
    git show "$1:$2" 2>/dev/null | awk '
        /^# >>> (commandem|polaris) roadmap/ { inb = 1 }
        inb { print }
        /^# <<< (commandem|polaris) roadmap <<</ { inb = 0 }'
}

# MISSION TRAILER VERIFICATION (m-0cadd58d). The binding below only needs
# SOME valid trailer on the push; it never asks whether a commit names the
# RIGHT Mission (9359319ff, a brief change, was tagged m-ee802714; 6b1a889fe,
# which created m-4a6e0068, was tagged m-92ecc379). Per outgoing commit, so
# only new commits are judged and history already on the remote never is:
#   (a) every `Mission: m-<id>` / `Mission-ID: m-<id>` names a Mission that
#       exists at that commit or in the pushed tip's tree (split file, or the
#       legacy managed block at the commit).
#       Numeric `Mission: N`, `Phase:` and `Ticket:` forms are legacy and
#       are left to the binding check below.
#   (b) a commit that adds or modifies .commandem/roadmap/missions/<id>.toml
#       lists <id> among its Mission trailers; every touched id must be named.
# Merge commits: only the merge's own trailer is read; diff-tree shows no
# files for a merge, so the parents' files are never inspected twice.
# Deterministic: git plumbing and grep only, no network, no model.
mt_root=.commandem/roadmap/missions
mt_fail=0
# Configured roadmap store (Mission m-a402af0f): `commandem roadmap store-path`
# prints the active store directory for THIS repository (the owner's roadmap_store
# pref, or COMMANDEM_ROADMAP_STORE outside an agent run or plugin; the entry must
# carry a stamp naming this repository). Mission ids are then also read from
# <store>/missions, but only when the file's own id field equals the trailer id,
# and each such id is announced on stderr: it exists nowhere in the pushed tree.
# The .store-id stamp is best-effort integrity (it stops accidents such as two
# repos sharing a folder name), not a security boundary against a writer who
# owns the store directory.
# This hook never reads COMMANDEM_ROADMAP_STORE itself. Nothing resolves means
# only the in-tree files count, exactly as before.
# The binary is a pinned install location, never whatever PATH finds first: a
# lookalike earlier on PATH must not be able to name a store of its own.
mt_store=""
mt_bin=""
for mt_cand in "${HOME:-/nonexistent}/go/bin/commandem" /opt/homebrew/bin/commandem /usr/local/bin/commandem; do
    if [ -x "$mt_cand" ]; then mt_bin="$mt_cand"; break; fi
done
if [ -n "$mt_bin" ]; then
    mt_store="$("$mt_bin" roadmap store-path 2>/dev/null || true)"
fi
[ -n "$mt_store" ] && [ -f "$mt_store/roadmap.toml" ] || mt_store=""
while read -r mt_lref mt_lsha mt_rref mt_rsha; do
    [ -z "${mt_lref:-}" ] && continue
    [ "$mt_lsha" = "$zero" ] && continue
    if [ "$mt_rsha" = "$zero" ]; then
        mt_range=("$mt_lsha" --not --remotes)
    else
        mt_range=("$mt_rsha..$mt_lsha")
    fi
    for mt_sha in $(git rev-list "${mt_range[@]}" 2>/dev/null); do
        mt_msg="$(git show -s --format=%B "$mt_sha" 2>/dev/null || true)"
        mt_trailers="$(printf '%s\n' "$mt_msg" | grep -E '^(Mission|Mission-ID):' \
            | grep -oE 'm-[0-9a-f]+' | sort -u || true)"
        mt_touched="$(git diff-tree --root --no-commit-id --no-renames -r --name-only \
            --diff-filter=AM "$mt_sha" -- "$mt_root" 2>/dev/null \
            | sed -nE 's@^\.commandem/roadmap/missions/(m-[0-9a-f]+)\.toml$@\1@p' | sort -u || true)"
        mt_problems=""
        # (a) trailer ids must exist at this commit.
        if [ -n "$mt_trailers" ]; then
            mt_manifest=""
            for m in commandem.toml polaris.toml; do
                if git cat-file -e "$mt_sha:$m" 2>/dev/null; then mt_manifest="$m"; break; fi
            done
            mt_have_roadmap=0
            if git cat-file -e "$mt_sha:.commandem/roadmap/roadmap.toml" 2>/dev/null || [ -n "$mt_manifest" ]; then
                mt_have_roadmap=1
            fi
            if [ "$mt_have_roadmap" = 1 ]; then
                mt_legacy=""
                [ -n "$mt_manifest" ] && mt_legacy="$(git show "$mt_sha:$mt_manifest" 2>/dev/null \
                    | grep -oE '^[[:space:]]*id[[:space:]]*=[[:space:]]*"m-[0-9a-f]+"' | grep -oE 'm-[0-9a-f]+' || true)"
                for mt_id in $mt_trailers; do
                    if git cat-file -e "$mt_sha:$mt_root/$mt_id.toml" 2>/dev/null; then continue; fi
                    if printf '%s\n' "$mt_legacy" | grep -qx "$mt_id"; then continue; fi
                    # A Mission created on main after this branch's base is
                    # absent from the commit's own tree but present in the
                    # pushed tip once main is merged in (2026-12-04, twice).
                    if git cat-file -e "$mt_lsha:$mt_root/$mt_id.toml" 2>/dev/null; then continue; fi
                    if [ -n "$mt_store" ] && [ -f "$mt_store/missions/$mt_id.toml" ] && [ ! -L "$mt_store/missions/$mt_id.toml" ] \
                        && grep -qE "^id[[:space:]]*=[[:space:]]*\"$mt_id\"" "$mt_store/missions/$mt_id.toml"; then
                        echo "pre-push: Mission $mt_id resolved only through the roadmap store ($mt_store), not the pushed tree." >&2
                        continue
                    fi
                    mt_problems="$mt_problems
    trailer 'Mission: $mt_id' names no Mission at this commit ($mt_root/$mt_id.toml does not exist)."
                done
            fi
        fi
        # (b) every Mission file this commit adds or edits must be listed.
        for mt_id in $mt_touched; do
            if ! printf '%s\n' "$mt_trailers" | grep -qx "$mt_id"; then
                mt_problems="$mt_problems
    adds or edits $mt_root/$mt_id.toml but has no 'Mission: $mt_id' trailer (expected: Mission: $mt_id)."
            fi
        done
        if [ -n "$mt_problems" ]; then
            [ "$mt_fail" = 0 ] && echo "pre-push REFUSED ($mt_lref): Mission trailers name the wrong Mission." >&2
            mt_fail=1
            echo "  commit $(git log -1 --format='%h %s' "$mt_sha"):$mt_problems" >&2
        fi
    done
done <<<"$push_stdin"
if [ "$mt_fail" != 0 ]; then
    {
        echo ""
        echo "Fix: git commit --amend, with one 'Mission: m-<id>' line per Mission the commit"
        echo "creates or edits (a commit touching several Mission files lists all of them),"
        echo "and only ids that exist. COMMANDEM_SKIP_ROADMAP_CHECK=1 git push ... is the"
        echo "disclosed escape hatch."
    } >&2
    exit 1
fi
[ -z "$tro" ] || exit 0

fail=0

# stdin protocol: one line per ref being pushed. Reads from the saved
# copy (push_stdin, captured once above) rather than fd 0 -- the pipe
# itself was already drained by the audit block.
while read -r local_ref local_sha remote_ref remote_sha; do
    [ -z "${local_ref:-}" ] && continue
    # Deletion: nothing outgoing to bind.
    [ "$local_sha" = "$zero" ] && continue

    if [ "$remote_sha" = "$zero" ]; then
        # New branch on this remote: the outgoing set is every commit not
        # already on ANY remote (best available approximation of "new work").
        range=("$local_sha" --not --remotes)
    else
        range=("$remote_sha..$local_sha")
    fi

    offending="$(git log --format='%h %s' "${range[@]}" 2>/dev/null \
        | grep -E '^[0-9a-f]+ (feat|fix|perf)([(!]|:)' || true)"
    [ -z "$offending" ] && continue

    # Which manifest carries the managed roadmap, as of the pushed tip.
    manifest=""
    for m in commandem.toml polaris.toml; do
        if git cat-file -e "$local_sha:$m" 2>/dev/null; then
            manifest="$m"
            break
        fi
    done
    # No manifest: pass silently. The hook must be droppable into any repo.
    [ -z "$manifest" ] && continue

    # (a) Does the outgoing diff touch the managed [[mission]] block?
    # Compare the block's content at the push base vs the pushed tip --
    # exact, and independent of hunk-context luck in a text diff.
    if [ "$remote_sha" != "$zero" ]; then
        base="$remote_sha"
    else
        oldest="$(git rev-list "${range[@]}" 2>/dev/null | tail -1)"
        base="$(git rev-parse -q --verify "$oldest^" 2>/dev/null || true)"
    fi
    tip_block="$(block_of "$local_sha" "$manifest")"
    base_block=""
    [ -n "$base" ] && base_block="$(block_of "$base" "$manifest")"
    if [ "$tip_block" != "$base_block" ]; then
        continue
    fi

    split_root=.commandem/roadmap
    split=false
    if git cat-file -e "$local_sha:$split_root/roadmap.toml" 2>/dev/null; then
        split=true
    fi
    if [ "$split" = true ]; then
        if [ -z "$base" ] || ! git diff --quiet "$base" "$local_sha" -- "$split_root"; then
            continue
        fi
    fi

    # (b) Does some outgoing commit carry a trailer binding it to the
    # roadmap? Two accepted forms:
    #   `Mission: <n>` -- stored 1-based [[mission]] index (the `commandem
    #                    roadmap --set N` contract): 1 <= n <= Mission count.
    #   `Phase: <n>`   -- deprecated trailer alias, accepted for old commits.
    #   `Ticket: <anything>#<n>` -- a GitHub issue number that some
    #                    promoted Mission carries (`issue = <n>`, written by
    #                    `roadmap --promote`); this is what a
    #                    prepare-commit-msg ticket stamp emits, so an
    #                    auto-stamped commit satisfies the gate.
    count="$(git show "$local_sha:$manifest" 2>/dev/null \
        | grep -cE '^[[:space:]]*\[\[mission\]\]' || true)"
    if [ "$count" -eq 0 ]; then
        count="$(git show "$local_sha:$manifest" 2>/dev/null \
            | grep -cE '^[[:space:]]*\[\[phase\]\]' || true)"
    fi
    issues="$(git show "$local_sha:$manifest" 2>/dev/null \
        | grep -E '^[[:space:]]*issue[[:space:]]*=[[:space:]]*[1-9][0-9]*[[:space:]]*$' \
        | grep -oE '[0-9]+' || true)"
    if [ "$split" = true ]; then
        issues="$(git grep -h -E '^issue[[:space:]]*=[[:space:]]*[1-9][0-9]*[[:space:]]*$'             "$local_sha" -- "$split_root/missions" | grep -oE '[0-9]+' || true)"
    fi
    if [ "$split" = true ]; then
        split_ids="$(git ls-tree -r --name-only "$local_sha" -- "$split_root/missions"             | sed -nE 's@^\.commandem/roadmap/missions/(m-[0-9a-f]{8})\.toml$@\1@p')"
        count="$(printf '%s\n' "$split_ids" | grep -c . || true)"
    fi
    body="$(git log --format='%B' "${range[@]}" 2>/dev/null || true)"
    trailers="$(printf '%s\n' "$body" \
        | grep -E '^(Mission|Phase):[[:space:]]*[0-9]+[[:space:]]*$' \
        | grep -oE '[0-9]+' || true)"
    tickets="$(printf '%s\n' "$body" \
        | grep -E '^Ticket:.*#[0-9]+[[:space:]]*$' \
        | grep -oE '#[0-9]+[[:space:]]*$' | grep -oE '[0-9]+' || true)"
    valid=0
    invalid=""
    for n in $trailers; do
        if [ "$n" -ge 1 ] && [ "$n" -le "$count" ]; then
            valid=1
        else
            invalid="$invalid $n"
        fi
    done
    # `Mission: m-<id>` / `Mission-ID: m-<id>` -- a STABLE Mission id that
    # exists in the managed block at the pushed tip. Positions shift when
    # Missions are added or moved; ids do not, so agents cite ids.
    ids="$(git show "$local_sha:$manifest" 2>/dev/null \
        | grep -oE '^[[:space:]]*id[[:space:]]*=[[:space:]]*"m-[0-9a-f]+"' \
        | grep -oE 'm-[0-9a-f]+' || true)"
    if [ "$split" = true ]; then
        ids="$split_ids"
    fi
    if [ -n "$mt_store" ]; then
        # Ids held in the configured roadmap store count as existing Missions.
        # Same rule as the per-commit check: a regular file (no symlink) whose
        # own id field equals its name.
        for mt_f in "$mt_store"/missions/m-*.toml; do
            [ -f "$mt_f" ] && [ ! -L "$mt_f" ] || continue
            mt_n="$(basename "$mt_f" .toml)"
            case "$mt_n" in m-[0-9a-f]*) ;; *) continue ;; esac
            if grep -qE "^id[[:space:]]*=[[:space:]]*\"$mt_n\"" "$mt_f"; then
                ids="$ids
$mt_n"
            fi
        done
    fi
    idtrailers="$(printf '%s\n' "$body" \
        | grep -E '^(Mission|Mission-ID):[[:space:]]*m-[0-9a-f]+[[:space:]]*$' \
        | grep -oE 'm-[0-9a-f]+' || true)"
    badids=""
    for id in $idtrailers; do
        hit=0
        for known in $ids; do
            [ "$id" = "$known" ] && hit=1 && break
        done
        if [ "$hit" = 1 ]; then
            valid=1
        else
            badids="$badids $id"
        fi
    done
    badtickets=""
    for n in $tickets; do
        hit=0
        for iss in $issues; do
            [ "$n" = "$iss" ] && hit=1 && break
        done
        if [ "$hit" = 1 ]; then
            valid=1
        else
            badtickets="$badtickets $n"
        fi
    done
    [ "$valid" = 1 ] && continue

    # REFUSE -- and per the no-dead-ends doctrine, every refusal names the
    # commits and prints the exact commands that fix it.
    proj="$(git show "$local_sha:$manifest" 2>/dev/null \
        | awk -F'"' '/^name[[:space:]]*=/ { print $2; exit }')"
    [ -z "$proj" ] && proj="$(basename "$(git rev-parse --show-toplevel 2>/dev/null || pwd)")"
    fail=1
    {
        echo "pre-push REFUSED ($local_ref): roadmap-commit binding."
        echo "feat/fix/perf commits are outgoing, but this push neither updates the"
        echo "managed [[mission]] block in $manifest nor carries a trailer binding it"
        echo "to the roadmap ('Mission: <n>' naming a real Mission, or 'Ticket: <repo>#<n>'"
        echo "naming a promoted Mission's issue number)."
        for bad in $invalid; do
            echo "  trailer 'Mission: $bad' names no existing Mission (valid: 1..$count)."
        done
        for bad in $badtickets; do
            echo "  trailer 'Ticket: ...#$bad' matches no promoted Mission's issue number."
        done
    for bad in $badids; do
        echo "  trailer 'Mission: $bad' names no Mission id in this roadmap."
    done
        echo ""
        echo "Offending commits:"
        echo "$offending" | sed 's/^/  /'
        echo ""
        echo "Fix, any ONE of:"
        echo "  commandem roadmap $proj --set <N> --status now   # mark the Mission this work advances (N: 1..$count)"
        echo "  commandem roadmap $proj --add \"<title>\"          # or record the work as a new Mission"
        echo "  git commit --amend                              # add a trailer: Mission: <N> or Mission: m-<id>, or Ticket: <repo>#<issue>"
        echo "  COMMANDEM_SKIP_ROADMAP_CHECK=1 git push ...     # escape hatch (disclosed on stderr)"
    } >&2
done <<<"$push_stdin"

[ "$fail" != 0 ] && exit "$fail"

# Delegate to pre-push-staged pre-commit hooks (e.g. go-test-all, moved off
# the commit stage to shrink the parallel-session stash race -- see
# .pre-commit-config.yaml). WE own .git/hooks/pre-push (make hooks), the
# framework owns only pre-commit -- that documented invariant holds by this
# script calling the framework as a runner, not the framework claiming the
# hook. Guarded three ways so the fleet-distributed copy stays a no-op in
# repos without pre-push-staged hooks: config present, pre-commit on PATH,
# and the config actually names the pre-push stage.
if [ -f .pre-commit-config.yaml ] \
    && command -v pre-commit >/dev/null 2>&1 \
    && grep -q 'pre-push' .pre-commit-config.yaml; then
    # TEST THE PUSHED COMMIT, NOT THE LIVE CHECKOUT (2026-11-25 audit).
    # The suite used to run in the checkout while other lanes kept merging
    # into it, then record a pass for whatever HEAD was at the END: push 3
    # sent 23f82e546 but recorded tree 89ebb6d93 (merged 47 s earlier), and
    # push 4 then skipped the suite for seven untested commits. Any file
    # written in the checkout mid-run also failed the push ("files were
    # modified by this hook"). Now every pushed commit is exported to a
    # fresh shared clone checked out detached at that exact sha. Its private,
    # stable path lets path-sensitive Go build actions reuse GOCACHE entries.
    # The pre-push stage runs there with private test HOME/support and capped
    # jobs, and a pass is recorded for the tree captured at export time. The framework's "files were modified" check still applies inside
    # the export, where it is meaningful: a hook or test that dirties the
    # pushed tree both fails the push and blocks the record. Writes in the
    # live checkout can no longer affect the run.
    #
    # RECORDED PASS BY TREE HASH (2026-11-12, build-optimization findings).
    # When the exact tree being pushed already has a recorded full pass
    # (same suite, same Go toolchain), skip ONLY go-test-all and say so. Any
    # doubt runs the tests: no record, another toolchain, an ambiguous
    # export, a missing helper, or COMMANDEM_FORCE_TESTS=1. Fleet copies of
    # this hook have no helper script, so they behave exactly as before.
    tt="$(git rev-parse --show-toplevel 2>/dev/null)/scripts/git-hooks/tested-tree.sh"
    have_go_hook=0
    grep -q 'go-test-all' .pre-commit-config.yaml && have_go_hook=1
    src_repo="$(pwd -P)"
    pushed=0 seen_trees=" "
    if [ "$have_go_hook" = 1 ] && [ -f "$tt" ]; then
        while IFS=' ' read -r _l _sha _r _rsha; do
            [ -z "${_sha:-}" ] && continue
            [ "$_sha" = "$zero" ] && continue
            pushed=1
            full_sha="$(git rev-parse --verify -q "$_sha^{commit}" 2>/dev/null)"
            tree="$(git rev-parse --verify -q "$_sha^{tree}" 2>/dev/null)"
            if [ -z "$full_sha" ] || [ -z "$tree" ]; then
                echo "pre-push REFUSED: cannot resolve pushed commit $_sha to a tree; not testing a guess." >&2
                exit 1
            fi
            case "$seen_trees" in *" $tree "*) continue ;; esac
            seen_trees="$seen_trees$tree "
            if [ "$_pp_locked" = 0 ]; then
                export_root="$_ct_dir/commandem-prepush.export"
                (umask 077; mkdir -p "$export_root") && chmod 0700 "$export_root" || exit 1
                # Keep the lock inode and hold its open file description in
                # this shell through testing, memo recording, and cleanup.
                (umask 077; touch "$export_root/lock") || exit 1
                exec 9>>"$export_root/lock" || exit 1
                python3 -c 'import fcntl; fcntl.flock(9, fcntl.LOCK_EX)' || {
                    echo "pre-push REFUSED: could not lock the private export." >&2
                    exit 1
                }
                _pp_locked=1
            fi
            _pp_tree="$export_root/tree"
            export_start="$(date +%s)"
            if ! rm -rf -- "$_pp_tree" \
                || ! git clone -q --shared --no-checkout "$src_repo" "$_pp_tree" </dev/null \
                || ! git -C "$_pp_tree" checkout -q --detach "$full_sha" </dev/null; then
                echo "pre-push REFUSED: could not export $full_sha for testing." >&2
                exit 1
            fi
            if [ "$(git -C "$_pp_tree" rev-parse 'HEAD^{tree}' 2>/dev/null)" != "$tree" ]; then
                echo "pre-push REFUSED: exported tree differs from pushed tree $tree." >&2
                exit 1
            fi
            # The gate requires web/node_modules (COMMANDEM_REQUIRE_WEB_NODE_MODULES=1
            # in go-test-capped.sh) so TestWebClientDistInSync can never skip, but a
            # fresh export has none. Reuse the pushing checkout's install (gitignored,
            # one-time `npm ci` in web/) instead of downloading in a hook.
            if [ -d "$src_repo/web/node_modules/react" ] && [ ! -e "$_pp_tree/web/node_modules" ]; then
                ln -s "$src_repo/web/node_modules" "$_pp_tree/web/node_modules" || exit 1
            fi
            # Windows cross-check range logic (2026-12-02): tell the delegated
            # windows-cross-check hook whether this push touches Go build inputs.
            # Unknown (unresolvable base, diff failure) stays unset, which runs it.
            go_changed=""
            if [ "$_rsha" = "$zero" ]; then
                xc_range=("$full_sha" --not --remotes)
            else
                xc_range=("$_rsha..$full_sha")
            fi
            if [ "$_rsha" != "$zero" ] && ! git rev-parse --verify -q "${_rsha}^{commit}" >/dev/null 2>&1; then
                : # base commit not present locally: range unknown
            elif xc_files="$(git log --format= --name-only "${xc_range[@]}" 2>/dev/null)"; then
                if printf '%s\n' "$xc_files" | grep -Eq '(\.go$)|(^|/)go\.(mod|sum)$'; then
                    go_changed=1
                else
                    go_changed=0
                fi
            fi
            export COMMANDEM_PUSH_GO_CHANGED="$go_changed"
            skip_go=0
            # SCOPED TESTS (owner decision 2026-12-02, Mission m-8440db10): test
            # the changed Go packages and everything that imports them, not the
            # whole suite. The full suite runs nightly and in the background
            # every few landings (scripts/git-hooks/background-suite.sh). Any
            # doubt (new branch, unknown base, reserved/hook/policy/go.mod file
            # in the range, COMMANDEM_FULL_SUITE=1) is the full suite. A scoped
            # pass is memoized under its own suite name, scope included, so it
            # never satisfies a full requirement; a full pass satisfies both.
            ps="$(git rev-parse --show-toplevel 2>/dev/null)/scripts/git-hooks/push-scope.py"
            go_suite=go
            scope_file=""
            if [ -f "$ps" ] && scope_msg="$(python3 "$ps" --repo "$_pp_tree" --base "$_rsha" --head "$full_sha" --out "$export_root/scope" 2>&1)"; then
                case "$scope_msg" in
                    scoped:*)
                        scope_file="$export_root/scope.packages"
                        go_suite="go-scoped-$(shasum -a 256 "$scope_file" | cut -c1-16)"
                        ;;
                esac
                echo "pre-push: test scope: $scope_msg" >&2
            else
                echo "pre-push: test scope: full (scoping unavailable)" >&2
            fi
            if [ "$go_suite" != go ] && tt_msg="$(bash "$tt" check-tree go "$tree" "$_pp_tree" 2>&1)"; then
                # A recorded FULL pass of this exact tree covers a scoped need.
                skip_go=1
                echo "pre-push: skipping go tests -- $tt_msg" >&2
            elif tt_msg="$(bash "$tt" check-tree "$go_suite" "$tree" "$_pp_tree" 2>&1)"; then
                skip_go=1
                echo "pre-push: skipping go tests ($go_suite) -- $tt_msg" >&2
            else
                echo "pre-push: Go memo miss for tree $tree ($go_suite) -- $tt_msg" >&2
            fi
            echo "pre-push: testing exported $full_sha (tree $tree), export took $(( $(date +%s) - export_start ))s" >&2
            _ct_tree="$tree"
            if [ "$skip_go" = 1 ]; then
                (cd "$_pp_tree" && SKIP="${SKIP:+$SKIP,}go-test-all" pre-commit run --hook-stage pre-push --all-files </dev/null) || exit 1
            else
                (cd "$_pp_tree" && export COMMANDEM_GO_TEST_LOG_DIR="$_ct_dir" &&
                    if [ -n "$scope_file" ]; then export COMMANDEM_GO_TEST_SCOPE_FILE="$scope_file"; else unset COMMANDEM_GO_TEST_SCOPE_FILE; fi &&
                    pre-commit run --hook-stage pre-push --all-files </dev/null) || exit 1
                # The suite passed on exactly this tree: record it (refused
                # when the export was modified or its tree is not $tree).
                case ",${SKIP:-}," in
                    *,go-test-all,*) ;;
                    *)
                        if grep -q 'go-test-all' "$_pp_tree/.pre-commit-config.yaml" &&
                            grep -q 'pre-push' "$_pp_tree/.pre-commit-config.yaml"; then
                            _pp_runner=""
                            if [ "${COMMANDEM_GO_TESTS_ON:-}" = linux-host ] && [ -z "$scope_file" ]; then _pp_runner="linux-host+mac"; fi
                            COMMANDEM_TESTED_TREE_RUNNER="$_pp_runner" bash "$tt" record-export "$go_suite" "$tree" "$_pp_tree" >&2 || true
                        fi
                        ;;
                esac
            fi
            rm -rf -- "$_pp_tree" || exit 1
            _pp_tree=""
            _ct_write_timing 0
            _ct_logged=1
            _ct_tree=""
            _ct_start="$(date +%s)"
            _ct_start_iso="$(date -u +%FT%TZ)"
        done <<<"$push_stdin"
    fi
    if [ "$pushed" = 0 ]; then
        # No tested commit (delete-only push, fleet copy without the helper):
        # the delegated hooks run as before, in the checkout.
        pre-commit run --hook-stage pre-push --all-files || exit 1
    fi
fi

exit 0
