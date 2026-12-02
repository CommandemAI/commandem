#!/usr/bin/env bash
# Background full Go suite on main (Mission m-8440db10).
#
# Owner decision 2026-12-02: pre-push runs only the tests a push can affect
# (scripts/git-hooks/push-scope.py), so the full suite moves to the nightly run
# and to a detached run after every N landings on main (default 3).
#
#   background-suite.sh landed [repo]   count one landing; on the Nth, start
#                                       the full suite detached on the exact
#                                       main commit (post-commit calls this)
#   background-suite.sh run <sha> [repo] run the full suite on <sha> now (the
#                                       detached child; also usable by hand)
#   background-suite.sh status          print the state file
#
# The run reuses scripts/nightly-suite.sh (fresh checkout of the exact commit,
# `make test`, durable log, owner step on failure) with a different label, log
# directory and Mission. State is additive JSON written by temp file + mv:
#   <support>/prepush-full-suite.json
#   {"schema":1,"landings_since_full":n,"last_green":{"sha","at","label"},
#    "last_run":{"sha","result","at","log"},"running":{"sha","pid","at"}}
#
# Knobs: COMMANDEM_BACKGROUND_SUITE_EVERY (N, default 3; 0 disables),
# COMMANDEM_BACKGROUND_SUITE_MISSION (default m-8440db10),
# COMMANDEM_BACKGROUND_SUITE_FOREGROUND=1 (run inline instead of detached, for
# tests), COMMANDEM_SUPPORT_DIR (state root), COMMANDEM_SKIP_BACKGROUND_SUITE=1.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
support="${COMMANDEM_SUPPORT_DIR:-$HOME/Library/Application Support/commandem}"
state="$support/prepush-full-suite.json"
every="${COMMANDEM_BACKGROUND_SUITE_EVERY:-3}"
mode="${1:-}"

# state_py <op> [args...]: read-modify-write of the state file, temp + mv.
state_py() {
    STATE="$state" python3 - "$@" <<'PY'
import json, os, sys, time
path = os.environ["STATE"]
op, args = sys.argv[1], sys.argv[2:]
try:
    d = json.load(open(path))
    if not isinstance(d, dict):
        raise ValueError
except FileNotFoundError:
    d = {}
except Exception:
    os.replace(path, path + ".corrupt")  # quarantine, read as empty
    d = {}
if d.get("schema", 1) > 1:
    sys.exit("prepush-full-suite.json has a newer schema; not rewriting")
d["schema"] = 1
now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
out = None
if op == "landed":
    every = int(args[0])
    n = int(d.get("landings_since_full", 0)) + 1
    if every > 0 and n >= every:
        d["landings_since_full"] = 0
        out = "trigger"
    else:
        d["landings_since_full"] = n
        out = "count %d" % n
elif op == "running":
    d["running"] = {"sha": args[0], "pid": int(args[1]), "at": now}
elif op == "result":
    sha, result, log, label = args
    d.pop("running", None)
    d["last_run"] = {"sha": sha, "result": result, "at": now, "log": log, "label": label}
    if result == "pass":
        d["last_green"] = {"sha": sha, "at": now, "label": label}
elif op == "get":
    out = (d.get(args[0]) or {}).get(args[1], "") if isinstance(d.get(args[0]), dict) else ""
if op != "get":
    os.makedirs(os.path.dirname(path), exist_ok=True)
    tmp = "%s.tmp.%d" % (path, os.getpid())
    with open(tmp, "w") as f:
        json.dump(d, f, indent=1, sort_keys=True)
        f.write("\n")
    os.replace(tmp, path)
if out is not None:
    print(out)
PY
}

case "$mode" in
landed)
    [ "${COMMANDEM_SKIP_BACKGROUND_SUITE:-}" = 1 ] && exit 0
    repo="${2:-$(git rev-parse --show-toplevel 2>/dev/null)}" || exit 0
    [ -n "$repo" ] || exit 0
    verdict="$(state_py landed "$every")" || exit 0
    [ "$verdict" = trigger ] || { echo "background-suite: landing counted ($verdict of $every)" >&2; exit 0; }
    sha="$(git -C "$repo" rev-parse --verify refs/heads/main 2>/dev/null)" || exit 0
    echo "background-suite: $every landings since the last full run; starting the full suite on $sha" >&2
    if [ "${COMMANDEM_BACKGROUND_SUITE_FOREGROUND:-}" = 1 ]; then
        exec bash "$0" run "$sha" "$repo"
    fi
    # Detached: survives the hook and its terminal; output goes to the log.
    mkdir -p "$support/background-suite"
    nohup bash "$0" run "$sha" "$repo" >"$support/background-suite/launcher.log" 2>&1 </dev/null &
    disown 2>/dev/null || true
    ;;
run)
    sha="${2:?usage: background-suite.sh run <sha> [repo]}"
    repo="${3:-$(git rev-parse --show-toplevel 2>/dev/null)}"
    [ -d "$repo" ] || { echo "background-suite: no repository at '$repo'" >&2; exit 2; }
    full="$(git -C "$repo" rev-parse --verify "$sha^{commit}" 2>/dev/null)" || {
        echo "background-suite: $sha is not a commit in $repo" >&2; exit 2; }
    mkdir -p "$support/background-suite"
    lock="$support/background-suite/run.lock"
    if ! mkdir "$lock" 2>/dev/null; then
        pid="$(cat "$lock/pid" 2>/dev/null || true)"
        if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
            echo "background-suite: a full run is already in progress (pid $pid); not starting another" >&2
            exit 0
        fi
        rm -rf -- "$lock"
        mkdir "$lock" || exit 1
    fi
    echo $$ > "$lock/pid"
    trap 'rm -rf -- "$lock"' EXIT
    state_py running "$full" $$ >/dev/null || true
    status=0
    COMMANDEM_SUITE_SHA="$full" COMMANDEM_SUITE_LABEL=background \
        COMMANDEM_NIGHTLY_LOG_DIR="$support/background-suite" \
        COMMANDEM_SUITE_MISSION="${COMMANDEM_BACKGROUND_SUITE_MISSION:-m-8440db10}" \
        bash "$script_dir/../nightly-suite.sh" "$repo" || status=$?
    exit "$status"
    ;;
status)
    cat "$state" 2>/dev/null || echo '{}'
    ;;
record)
    # record <sha> <pass|fail> <log> <label>: called by nightly-suite.sh.
    state_py result "${2:?}" "${3:?}" "${4:-}" "${5:-nightly}" >/dev/null
    ;;
last-green)
    state_py get last_green sha
    ;;
*)
    echo "usage: background-suite.sh landed|run|status" >&2
    exit 2
    ;;
esac
