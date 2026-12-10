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
# COMMANDEM_SUITE_SHA tests an exact commit instead of main (the background
# run after every N landings; scripts/git-hooks/background-suite.sh).
# COMMANDEM_SUITE_LABEL names the run in the failure step (default nightly).
sha=$(git rev-parse --verify "${COMMANDEM_SUITE_SHA:-refs/heads/main}^{commit}")
label=${COMMANDEM_SUITE_LABEL:-nightly}
umask 077
log_dir=${COMMANDEM_NIGHTLY_LOG_DIR:-$HOME/Library/Logs/Commandem/nightly}
mkdir -p -- "$log_dir"
log_dir=$(cd -- "$log_dir" && pwd -P)
log=$(mktemp "$log_dir/$sha.XXXXXX")
# The checkout lives under the home directory: the Tart guest
# (swift-test-batch-guest.sh) refuses a host checkout path outside
# /Users/*/*/*, so a TMPDIR checkout made the Swift phase a harness failure.
scratch_root=${COMMANDEM_NIGHTLY_SCRATCH_DIR:-$HOME/Library/Caches/commandem/nightly}
mkdir -p -- "$scratch_root"
scratch=$(mktemp -d "$scratch_root/run.XXXXXX")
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
# The gate requires web/node_modules (COMMANDEM_REQUIRE_WEB_NODE_MODULES=1 in
# go-test-capped.sh) so TestWebClientDistInSync can never skip; a fresh
# checkout has none, so reuse the primary checkout's gitignored install.
if [[ -d "$repo/web/node_modules/react" && ! -e "$checkout/web/node_modules" ]]; then
    ln -s "$repo/web/node_modules" "$checkout/web/node_modules"
fi
status=0
# Per-test durations for every package, next to the log (Mission m-b804d195).
export COMMANDEM_GO_TEST_JSON_OUT="$log.test.jsonl"
# The Mac slept 03:10 to 05:15 on 2026-12-01 and stalled the suite six times
# for 15 minutes each (Mission m-ac98476b). On macOS, caffeinate -i holds an
# idle-sleep assertion for the whole run; elsewhere run unwrapped and say so.
# Never a push scope inherited from a hook environment.
suite=(env -u COMMANDEM_GO_TEST_SCOPE_FILE commandem slot run --label "$label" -- make test)
if command -v caffeinate >/dev/null 2>&1; then
    suite=(caffeinate -i "${suite[@]}")
    echo "nightly-suite: running under caffeinate -i to prevent idle sleep" >> "$log"
else
    echo "nightly-suite: caffeinate not found; the machine may sleep during the run" >> "$log"
fi
(cd -- "$checkout" && "${suite[@]}") >> "$log" 2>&1 || status=$?
# The Swift half (Mission m-e0a9666c): the nightly used to be Go only, so a
# Swift break could sit green for days. nightly-swift.sh runs the ordinary
# cohort (no app launch) and writes its own result line and last_green; it runs
# whatever the Go result was, so one red never hides the other.
swift_status=0
if [[ -f "$repo/scripts/nightly-swift.sh" ]]; then
    bash "$repo/scripts/nightly-swift.sh" "$checkout" "$log" "$sha" "$label" || swift_status=$?
else
    printf 'nightly-swift: result=skipped sha=%s reason=script-missing\n' "$sha" >> "$log"
fi
# The cheap check (build, vet, gofmt) also runs nightly so the project's
# Checks tab, fed by its stored report, never goes stale while the suite
# passes. It runs after the suite whatever the suite's result.
check_status=0
commandem check Commandem >> "$log" 2>&1 || check_status=$?
what="make test"
if [[ "$swift_status" != 0 ]]; then
    if [[ "$status" == 0 ]]; then status=$swift_status; what="swift cohort"
    else what="make test and swift cohort"; fi
fi
if [[ "$status" == 0 && "$check_status" != 0 ]]; then
    status=$check_status
    what="commandem check Commandem"
fi
# Durable result line: the Checks tab reads it (internal/gates). at= is the
# finish time of the run.
verdict=fail
[[ "$status" == 0 ]] && verdict=pass
printf 'nightly-suite: result=%s project=Commandem at=%s\n' "$verdict" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" >> "$log"
# Remember the last green commit (additive state file under the support dir).
recorder=$repo/scripts/git-hooks/background-suite.sh
record() { [[ -f "$recorder" ]] && bash "$recorder" record "$sha" "$1" "$log" "$label" || true; }
last_green=
[[ -f "$recorder" ]] && last_green=$(bash "$recorder" last-green 2>/dev/null || true)
if [[ "$status" == 0 ]]; then
    record pass
    echo "nightly-suite: PASS at $sha"
    exit 0
fi
# A killed or verdict-less run (no Go test verdict line, or death by signal)
# proves nothing either way: record it as inconclusive, queued for rerun, and
# never as green or as a test failure (Mission m-e0a9666c).
if [[ "$what" == "make test" ]] && { [[ "$status" -ge 128 ]] || ! grep -qE '^(ok[[:space:]]|FAIL[[:space:]]|--- FAIL|PASS$)' "$log"; }; then
    record inconclusive
    echo "nightly-suite: INCONCLUSIVE at $sha ($what exit $status, no test verdict); queued for rerun, log $log" >&2
    exit "$status"
fi
record fail

echo "nightly-suite: FAIL at $sha ($what exit $status), log $log" >&2
# Order matches the positional mutation. The expected ID makes a concurrent
# roadmap reorder refuse the write instead of attaching it to a different Mission.
export COMMANDEM_NO_ROADMAP_AUTOSYNC=1
# Owner step note: what ran, the commits since the last green, the failing
# tests and the log, so the next reader needs no log archaeology.
since="no earlier green run recorded"
if [[ -n "$last_green" ]] && git -C "$repo" cat-file -e "$last_green^{commit}" 2>/dev/null; then
    n=$(git -C "$repo" rev-list --count "$last_green..$sha" 2>/dev/null || echo "?")
    since="$n commits since last green: ${last_green:0:9}..${sha:0:9}"
fi
failing=$(grep -E "^(--- FAIL|FAIL[[:space:]])|Test Case .* failed" "$log" 2>/dev/null | head -8 | tr '\n' ';' || true)
[[ -n "$failing" ]] || failing="see log"
# Flaky-test ledger (Mission m-e0a9666c): re-run each failed Go test once at
# -p 1 and say which failures passed on retry. A pass on retry is its own
# state, never green: the run stays red. Best effort; it never changes status.
if [[ -f "$repo/scripts/flaky-ledger.py" && -f "$log.test.jsonl" ]]; then
    ledger=$(python3 "$repo/scripts/flaky-ledger.py" --sha "$sha" --rerun --repo "$checkout" "$log_dir" 2>&1 | head -12 | tr '\n' ';' || true)
    if [[ -n "$ledger" ]]; then
        printf '%s\n' "$ledger" | tr ';' '\n' >> "$log"
        failing="$failing Ledger: $ledger"
    fi
fi
title="Nightly suite failed at $sha"
[[ "$label" == nightly ]] || title="Background full suite failed at ${sha:0:9}"
note="$label full suite: $what exited $status at $sha. $since. Failing: $failing Log: $log"
if target=$(commandem roadmap --json --sort order Commandem | MISSION="${COMMANDEM_SUITE_MISSION:-}" python3 -c '
import json, os, sys
missions = json.load(sys.stdin)["missions"]
want = os.environ.get("MISSION", "")
for index, mission in enumerate(missions, 1):
    if want and mission.get("id") == want:
        print(index, mission["id"])
        break
else:
    for index, mission in enumerate(missions, 1):
        if mission["status"] == "now" and mission.get("id"):
            print(index, mission["id"])
            break
    else:
        sys.exit("nightly-suite: no current Mission for the failure step")
'); then
    read -r index mission <<< "$target"
    if ! commandem roadmap --set "$index" --expect-id "$mission" \
        --add-task "$title" --task-state ask --step-kind task \
        --task-note "$note" Commandem; then
        echo "nightly-suite: could not file failure step for $mission" >&2
    fi
else
    echo "nightly-suite: could not resolve a current Mission; see $log" >&2
fi
exit "$status"
