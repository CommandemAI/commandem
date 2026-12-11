#!/usr/bin/env bash
# Mission m-78043720. Qualify both pinned parents and the exact merge tree.
set -euo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

if [[ $# -lt 1 || $# -gt 2 || ( $# -eq 2 && ${2:-} != --land ) ]]; then
    echo "usage: land-small.sh <branch> [--land]" >&2
    exit 2
fi
branch=${1#refs/heads/}
ref=refs/heads/$branch
die() { echo "land-small: $*" >&2; exit 1; }
git check-ref-format "$ref" && [[ "$branch" != main ]] || die "expected a local branch other than main"
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
cd -- "$(git rev-parse --show-toplevel)"
repo=$PWD
main=$(git rev-parse --verify refs/heads/main)
head=$(git rev-parse --verify "$ref")
base=$(git merge-base "$main" "$head")
scratch=$(mktemp -d "${TMPDIR:-/tmp}/commandem-land-small.XXXXXX")
checkout=$scratch/merged
added=0
hold_token=
release_window() {
    [[ -n "$hold_token" ]] || return 0
    if ! printf '%s\n' "$hold_token" | commandem window release Commandem --reason "land-small finished: $branch" --hold-token-stdin; then
        hold_token=
        echo "land-small: could not release the landing write window" >&2
        return 1
    fi
    hold_token=
}
cleanup() {
    local status=$?
    trap - EXIT
    release_window || { [[ "$status" != 0 ]] || status=1; }
    if [[ "$added" == 1 ]] && ! git -C "$repo" worktree remove --force "$checkout"; then
        echo "land-small: could not remove scratch worktree $checkout" >&2
        exit 1
    fi
    rm -rf -- "$scratch"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

git diff --no-renames --name-only -z "$main...$head" > "$scratch/paths"
git log --format=%b "$main..$head" > "$scratch/bodies"
git worktree list --porcelain -z > "$scratch/worktrees"

# Configured roadmap store (Mission m-a402af0f): with the roadmap outside the
# repository the merge message below carries Mission trailers from the commit
# bodies and no Mission file shows up in the diff, so each carried id is read
# from the store the way the pre-push hook reads it. `commandem roadmap
# store-path` names the store; the binary is a pinned install location, never
# whatever PATH finds first. No store resolves: nothing here runs (unchanged).
store=
store_bin=
for cand in "${HOME:-/nonexistent}/go/bin/commandem" /opt/homebrew/bin/commandem /usr/local/bin/commandem; do
    if [[ -x "$cand" ]]; then store_bin=$cand; break; fi
done
[[ -z "$store_bin" ]] || store=$("$store_bin" roadmap store-path 2>/dev/null || true)
[[ -n "$store" && -f "$store/roadmap.toml" ]] || store=
if [[ -n "$store" ]]; then
    via_store=0
    # Extracted the way commit-msg does, so trailing text or several ids on one
    # line are all checked.
    carried=$(grep -E '^(Mission|Mission-ID):' "$scratch/bodies" | grep -oE 'm-[0-9a-f]+' | LC_ALL=C sort -u || true)
    for id in $carried; do
        if git cat-file -e "$head:.commandem/roadmap/missions/$id.toml" 2>/dev/null ||
            git cat-file -e "$main:.commandem/roadmap/missions/$id.toml" 2>/dev/null; then
            continue
        fi
        if [[ -f "$store/missions/$id.toml" && ! -L "$store/missions/$id.toml" ]] &&
            grep -qE "^id[[:space:]]*=[[:space:]]*\"$id\"" "$store/missions/$id.toml"; then
            via_store=$((via_store + 1))
            continue
        fi
        die "Mission $id is in neither the branch, main nor the roadmap store ($store)"
    done
    printf 'PASS 8: carried Missions resolve (%s through the roadmap store %s)\n' "$via_store" "$store"
fi
: > "$scratch/go-paths"

failed=0
pass() { printf 'PASS %s: %s\n' "$1" "$2"; }
fail() { printf 'FAIL %s: %s\n' "$1" "$2"; failed=1; }
count=0
reserved=()
native=()
while IFS= read -r -d '' file; do
    count=$((count + 1))
    case "$file" in
        cmd/commandem/agentq.go|cmd/commandem/runner.go|cmd/commandem/autopilot.go|cmd/commandem/orchestrate.go|internal/agents/*)
            reserved+=("$file") ;;
    esac
    case "$file" in
        menubar/Tests/*) ;;
        menubar/*|ios/*) native+=("$file") ;;
    esac
    case "$file" in
        *.go) printf '%s\0' "$file" >> "$scratch/go-paths" ;;
    esac
done < "$scratch/paths"
if [[ "$count" -le 5 ]]; then pass 1 "$count changed files"; else fail 1 "$count changed files exceeds 5"; fi
if [[ -z "${reserved[*]:-}" ]]; then pass 2 "no reserved paths"; else fail 2 "reserved paths: ${reserved[*]}"; fi
if [[ -z "${native[*]:-}" ]]; then pass 3 "no paths requiring native window checks"; else fail 3 "native paths outside menubar/Tests: ${native[*]}"; fi

worktree=
path=
oid=
primary=
while IFS= read -r -d '' field; do
    case "$field" in
        'worktree '*) path=${field#worktree }; oid=; if [[ -z "$primary" ]]; then primary=$path; fi ;;
        'HEAD '*) oid=${field#HEAD } ;;
        "branch $ref") if [[ "$oid" == "$head" ]]; then worktree=$path; fi ;;
    esac
done < "$scratch/worktrees"
since=$(git show -s --format=%cI "$base")
if jobs=$(python3 "$script_dir/go_package_jobs.py") && evidence=$(commandem slot run --label land-small -- go -C "$script_dir/.." run -p "$jobs" ./scripts/land-small-evidence \
    "$worktree" "$branch" "$head" "$base" "$since" "$scratch/go-paths" "$scratch/bodies"); then
    printf '%s\n' "$evidence"
else
    printf '%s\n' "$evidence"
    [[ "$evidence" == *'PASS 4:'* || "$evidence" == *'FAIL 4:'* ]] || fail 4 "receipt check could not run"
    [[ "$evidence" == *'PASS 5:'* || "$evidence" == *'FAIL 5:'* ]] || fail 5 "red-first check could not run"
    failed=1
fi

if git merge-tree --write-tree "$main" "$head" > "$scratch/merge"; then
    IFS= read -r tree < "$scratch/merge"
    [[ "$(git cat-file -t "$tree")" == tree ]] || die "merge-tree returned an invalid tree"
    pass 6 "clean merge tree $tree"
else
    fail 6 "merge-tree could not merge the pinned commits"
    cat "$scratch/merge" >&2
fi

qualify() (
    cd -- "$checkout" || exit 1
    packages=()
    package_count=0
    while IFS= read -r -d '' path; do
        dir=.
        [[ "$path" != */* ]] || dir=./${path%/*}
        duplicate=0
        for pkg in "${packages[@]:-}"; do
            [[ "$dir" != "$pkg" ]] || duplicate=1
        done
        if [[ "$duplicate" == 0 ]]; then
            packages+=("$dir")
            package_count=$((package_count + 1))
        fi
    done < "$scratch/go-paths"
    set --
    if [[ "$package_count" != 0 ]]; then set -- "${packages[@]}"; fi
    export GOFLAGS="${GOFLAGS:-} -p=$jobs"
    commandem slot run --label land-small -- bash -c '
        test_entry=$1
        shift
        go build ./... && go vet ./... || exit "$?"
        if [[ $# -gt 0 ]]; then
            "$test_entry" -count=1 "$@"
        fi
    ' land-small "$script_dir/git-hooks/go-test-capped.sh" "$@"
)
if [[ "$failed" != 0 ]]; then
    fail 7 "merged-tree qualification skipped because a prerequisite failed"
else
    # A detached worktree needs a commit. The synthetic commit only represents
    # the pinned tree for testing and is never used as the landing commit.
    if snapshot=$(GIT_AUTHOR_NAME=Commandem GIT_AUTHOR_EMAIL=commandem@users.noreply.github.com \
        GIT_COMMITTER_NAME=Commandem GIT_COMMITTER_EMAIL=commandem@users.noreply.github.com \
        git -c commit.gpgSign=false commit-tree "$tree" -p "$main" -p "$head" -m 'Temporary merge qualification') &&
        git worktree add --quiet --detach --no-checkout "$checkout" "$snapshot"; then
        added=1
        if git -C "$checkout" reset --quiet --hard "$snapshot" &&
            [[ "$(git -C "$checkout" write-tree)" == "$tree" ]] && qualify; then
            pass 7 "build, vet, and applicable scoped tests passed on $tree"
        else
            fail 7 "scratch checkout or merged-tree build, vet, or scoped tests failed"
        fi
    else
        fail 7 "could not create the detached qualification checkout"
    fi
fi
[[ "$failed" == 0 ]] || exit 1
[[ ${2:-} == --land ]] || exit 0

cd -- "$primary"
[[ "$(git symbolic-ref -q HEAD)" == refs/heads/main ]] || die "primary checkout must be on main"
[[ -z "$(git status --porcelain)" ]] || die "primary checkout is dirty"
git merge-base --is-ancestor "$head" "$main" && die "branch is already in main"
# origin's explicit push URL is the configured deploy-key route.
git config --get remote.origin.pushurl >/dev/null || die "origin has no deploy-key push URL"
commandem window check Commandem || die "write window check refused landing"
[[ "$(git rev-parse HEAD)" == "$main" && "$(git rev-parse "$ref")" == "$head" ]] ||
    die "main or branch advanced during qualification; retry"
[[ "$(git merge-tree --write-tree "$main" "$head")" == "$tree" ]] ||
    die "merge tree changed during qualification; retry"

# Carry forward each distinct Mission named by the included commits. The
# commit-msg hook also requires a trailer for each added or edited Mission file.
{
    printf 'chore(merge): %s\n\n' "${branch:0:56}"
    {
        sed -nE 's/^(Mission|Mission-ID):[[:space:]]*(m-[0-9a-f]+|[0-9]+)[[:space:]]*$/Mission: \2/p' "$scratch/bodies"
        git diff --no-renames --name-only --diff-filter=AM "$main" "$tree" -- .commandem/roadmap/missions |
            sed -nE 's@^\.commandem/roadmap/missions/(m-[0-9a-f]+)\.toml$@Mission: \1@p'
    } | LC_ALL=C sort -u
} > "$scratch/message"

# Give this invocation its own session, including when started from a terminal.
# The merge and push hooks use the same session to check the active hold.
export COMMANDEM_SESSION_ID="${scratch##*/}"
landing_signal=0
# If Bash receives a signal while waiting for hold, record the outcome of
# acquisition before exiting so the EXIT trap knows whether to release.
trap 'landing_signal=129' HUP
trap 'landing_signal=130' INT
trap 'landing_signal=143' TERM
# Never trace the response or the token passed to the release pipe.
set +x
hold_token=$(commandem window hold Commandem --reason "land-small: $branch" --ttl 45m --tokenize --json |
    python3 -c 'import json,re,sys; token=json.load(sys.stdin)["hold_token"]; assert re.fullmatch(r"[0-9a-f]{64}",token); print(token)') ||
    die "could not acquire the landing write window"
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
[[ "$landing_signal" == 0 ]] || exit "$landing_signal"
# Another writer may have landed between the precheck and acquisition.
[[ "$(git symbolic-ref -q HEAD)" == refs/heads/main &&
    "$(git rev-parse HEAD)" == "$main" && "$(git rev-parse "$ref")" == "$head" ]] ||
    die "main or branch advanced before the landing write window; retry"
[[ -z "$(git status --porcelain)" ]] || die "primary checkout is dirty"
if ! git -c rerere.enabled=false merge --no-ff -F "$scratch/message" "$head"; then
    if git rev-parse --verify -q MERGE_HEAD >/dev/null; then
        git merge --abort || die "merge failed and could not be aborted"
    fi
    die "normal merge or a hook refused landing"
fi
landed=$(git rev-parse HEAD)
[[ "$(git show -s --format='%T %P' "$landed")" == "$tree $main $head" ]] ||
    die "local merge differs from the qualified parents or tree"
if [[ -s "$scratch/go-paths" ]]; then
    commandem slot run --label land-small -- make install-native
fi
git push origin "$landed:refs/heads/main"
release_window
