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
# subject unless (a) the outgoing diff changes the managed [[phase]] block
# in commandem.toml / polaris.toml, or (b) some outgoing commit message
# carries a trailer line `Phase: <n>` naming a phase that exists in the
# manifest. chore/docs/test/style/refactor-only pushes pass untouched.
# A repo with NO manifest passes silently (the hook is fleet-distributable
# via `commandem health --apply` later; it must be safe to drop anywhere).
#
# Deliberately dependency-free: git plumbing + grep/awk only, never shells
# `commandem` (a push must not pay a snapshot fan-out; budget <100ms).
#
# Install with `make hooks`. Escape hatch, per the repo's escape-hatch
# doctrine (named, disclosed, opt-in):
#   COMMANDEM_SKIP_ROADMAP_CHECK=1 git push ...

set -uo pipefail

if [ "${COMMANDEM_SKIP_ROADMAP_CHECK:-}" = "1" ]; then
    echo "pre-push: roadmap-commit binding SKIPPED (COMMANDEM_SKIP_ROADMAP_CHECK=1)." >&2
    exit 0
fi

zero=0000000000000000000000000000000000000000

# block_of prints the managed roadmap block ([[phase]] lives inside it) of
# <file> as committed at <sha>; empty when the file or block is absent.
# Recognizes the legacy pre-rename polaris markers too.
block_of() {
    git show "$1:$2" 2>/dev/null | awk '
        /^# >>> (commandem|polaris) roadmap/ { inb = 1 }
        inb { print }
        /^# <<< (commandem|polaris) roadmap <<</ { inb = 0 }'
}

fail=0

# stdin protocol: one line per ref being pushed.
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

    # (a) Does the outgoing diff touch the managed [[phase]] block?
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

    # (b) Does some outgoing commit carry a `Phase: <n>` trailer naming a
    # phase that exists? Phases are addressed by stored 1-based [[phase]]
    # index (the `commandem roadmap --set N` contract), so existence is
    # 1 <= n <= count of [[phase]] entries at the pushed tip.
    count="$(git show "$local_sha:$manifest" 2>/dev/null \
        | grep -cE '^[[:space:]]*\[\[phase\]\]' || true)"
    trailers="$(git log --format='%B' "${range[@]}" 2>/dev/null \
        | grep -E '^Phase:[[:space:]]*[0-9]+[[:space:]]*$' \
        | grep -oE '[0-9]+' || true)"
    valid=0
    invalid=""
    for n in $trailers; do
        if [ "$n" -ge 1 ] && [ "$n" -le "$count" ]; then
            valid=1
        else
            invalid="$invalid $n"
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
        echo "managed [[phase]] block in $manifest nor carries a 'Phase: <n>' trailer"
        echo "naming a real phase."
        for bad in $invalid; do
            echo "  trailer 'Phase: $bad' names no existing phase (valid: 1..$count)."
        done
        echo ""
        echo "Offending commits:"
        echo "$offending" | sed 's/^/  /'
        echo ""
        echo "Fix, any ONE of:"
        echo "  commandem roadmap $proj --set <N> --status now   # mark the phase this work advances (N: 1..$count)"
        echo "  commandem roadmap $proj --add \"<title>\"          # or record the work as a new phase"
        echo "  git commit --amend                              # add a trailer line: Phase: <N>"
        echo "  COMMANDEM_SKIP_ROADMAP_CHECK=1 git push ...     # escape hatch (disclosed on stderr)"
    } >&2
done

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
    pre-commit run --hook-stage pre-push --all-files || exit 1
fi

exit 0
