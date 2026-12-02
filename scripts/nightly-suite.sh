#!/usr/bin/env bash
# Mission m-78043720. Test the captured local main in a fresh checkout and
# leave the full output at a durable path the owner step can cite.
set -euo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

if [[ $# -gt 1 ]]; then
    echo "usage: nightly-suite.sh [primary-checkout]" >&2
    exit 2
fi
script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
cd -- "${1:-$script_dir/..}"
cd -- "$(git rev-parse --show-toplevel)"
repo=$PWD
sha=$(git rev-parse --verify refs/heads/main)
umask 077
log_dir=${COMMANDEM_NIGHTLY_LOG_DIR:-$HOME/Library/Logs/Commandem/nightly}
mkdir -p -- "$log_dir"
log_dir=$(cd -- "$log_dir" && pwd -P)
log=$(mktemp "$log_dir/$sha.XXXXXX")
scratch=$(mktemp -d "${TMPDIR:-/tmp}/commandem-nightly.XXXXXX")
checkout=$scratch/main
added=0
cleanup() {
    local status=$?
    trap - EXIT
    if [[ "$added" == 1 ]] && ! git -C "$repo" worktree remove --force "$checkout"; then
        echo "nightly-suite: could not remove scratch worktree $checkout" >&2
        exit 1
    fi
    rm -rf -- "$scratch"
    exit "$status"
}
trap cleanup EXIT
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM

printf 'Nightly suite at %s\n' "$sha" > "$log"
echo "nightly-suite: testing $sha, log $log"
git worktree add --quiet --detach --no-checkout "$checkout" "$sha" >> "$log" 2>&1
added=1
git -C "$checkout" reset --quiet --hard "$sha" >> "$log" 2>&1
status=0
# Per-test durations for every package, next to the log (Mission m-b804d195).
export COMMANDEM_GO_TEST_JSON_OUT="$log.test.jsonl"
# The Mac slept 03:10 to 05:15 on 2026-12-01 and stalled the suite six times
# for 15 minutes each (Mission m-ac98476b). On macOS, caffeinate -i holds an
# idle-sleep assertion for the whole run; elsewhere run unwrapped and say so.
suite=(commandem slot run --label nightly -- make test)
if command -v caffeinate >/dev/null 2>&1; then
    suite=(caffeinate -i "${suite[@]}")
    echo "nightly-suite: running under caffeinate -i to prevent idle sleep" >> "$log"
else
    echo "nightly-suite: caffeinate not found; the machine may sleep during the run" >> "$log"
fi
(cd -- "$checkout" && "${suite[@]}") >> "$log" 2>&1 || status=$?
# The cheap check (build, vet, gofmt) also runs nightly so the project's
# Checks tab, fed by its stored report, never goes stale while the suite
# passes. It runs after the suite whatever the suite's result.
check_status=0
commandem check Commandem >> "$log" 2>&1 || check_status=$?
what="make test"
if [[ "$status" == 0 && "$check_status" != 0 ]]; then
    status=$check_status
    what="commandem check Commandem"
fi
# Durable result line: the Checks tab reads it (internal/gates). at= is the
# finish time of the run.
verdict=fail
[[ "$status" == 0 ]] && verdict=pass
printf 'nightly-suite: result=%s project=Commandem at=%s\n' "$verdict" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >> "$log"
if [[ "$status" == 0 ]]; then
    echo "nightly-suite: PASS at $sha"
    exit 0
fi

echo "nightly-suite: FAIL at $sha ($what exit $status), log $log" >&2
# Order matches the positional mutation. The expected ID makes a concurrent
# roadmap reorder refuse the write instead of attaching it to a different Mission.
export COMMANDEM_NO_ROADMAP_AUTOSYNC=1
if target=$(commandem roadmap --json --sort order Commandem | python3 -c '
import json, sys
missions = json.load(sys.stdin)["missions"]
for index, mission in enumerate(missions, 1):
    if mission["status"] == "now" and mission.get("id"):
        print(index, mission["id"])
        break
else:
    sys.exit("nightly-suite: no current Mission for the failure step")
'); then
    read -r index mission <<< "$target"
    if ! commandem roadmap --set "$index" --expect-id "$mission" \
        --add-task "Nightly suite failed at $sha" --task-state ask --step-kind task \
        --task-note "$what exited $status. Log: $log" Commandem; then
        echo "nightly-suite: could not file failure step for $mission" >&2
    fi
else
    echo "nightly-suite: could not resolve a current Mission; see $log" >&2
fi
exit "$status"
