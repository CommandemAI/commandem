#!/usr/bin/env bash
# Background full Go suite on main (Mission m-8440db10).
#
# Owner decision 2026-12-02: pre-push runs only the tests a push can affect
# (scripts/git-hooks/push-scope.py), so the full suite moves to the nightly run
# and to a detached run after every N landings on main (default 3).
#
#   background-suite.sh landed [repo]   count one landing; on the Nth, mark a full
#                                       run PENDING for the nightly quiet window
#                                       (post-commit calls this). It never starts
#                                       a run: a daytime full suite loaded the
#                                       machine (Mission m-a7a462a7).
#   background-suite.sh run <sha> [repo] run the full suite on <sha> now (by hand)
#   background-suite.sh status          print the state file
#
# The run reuses scripts/nightly-suite.sh (fresh checkout of the exact commit,
# `make test`, durable log, owner step on failure) with a different label, log
# directory and Mission. State is additive JSON written by temp file + mv:
#   <support>/prepush-full-suite.json
#   {"schema":1,"landings_since_full":n,"last_green":{"sha","at","label"},
#    "last_run":{"sha","result","at","log"},"running":{"sha","pid","at"},
#    "pending":{"sha","at"}}
# "pending" is cleared when a conclusive run covers the pending commit
# (the nightly run at the hour in scripts/launchd/*nightly-suite.plist).
# Every count, deferral and start is appended to
#   <support>/background-suite/decisions.log   (one line: time event reason)
#
# Knobs: COMMANDEM_BACKGROUND_SUITE_EVERY (N, default 3; 0 disables),
# COMMANDEM_BACKGROUND_SUITE_MISSION (default m-8440db10),
# COMMANDEM_SUPPORT_DIR (state root), COMMANDEM_SKIP_BACKGROUND_SUITE=1.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

script_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
support="${COMMANDEM_SUPPORT_DIR:-$HOME/Library/Application Support/commandem}"
state="$support/prepush-full-suite.json"
every="${COMMANDEM_BACKGROUND_SUITE_EVERY:-3}"
mode="${1:-}"
decisions="$support/background-suite/decisions.log"

# decide <event> <reason>: append-only log of each count, deferral and start.
decide() {
    mkdir -p "$support/background-suite" 2>/dev/null || return 0
    printf '%s %s %s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)" "$1" "$2" >> "$decisions" 2>/dev/null || true
}

# nightly_time: HH:MM of the checked-in nightly schedule, read from the launchd
# plist (not a copy of the hour here). Empty when the plist is not found.
nightly_time() {
    python3 - "$script_dir/../launchd" <<'PY' 2>/dev/null
import glob, plistlib, sys
for f in sorted(glob.glob(sys.argv[1] + "/*nightly-suite*.plist")):
    c = plistlib.load(open(f, "rb")).get("StartCalendarInterval") or {}
    if isinstance(c, list):
        c = c[0] if c else {}
    if "Hour" in c:
        print("%02d:%02d" % (c["Hour"], c.get("Minute", 0)))
        break
PY
}

# state_py <op> [args...]: read-modify-write of the state file, temp + mv.
state_py() {
    STATE="$state" python3 - "$@" <<'PY'
import fcntl, json, os, subprocess, sys, time
path = os.environ["STATE"]
op, args = sys.argv[1], sys.argv[2:]
if op != "get":
    os.umask(0o077)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    lock = open(path + ".lock", "a")  # serialize concurrent landings
    fcntl.flock(lock, fcntl.LOCK_EX)
try:
    d = json.load(open(path))
    if not isinstance(d, dict):
        raise ValueError
except FileNotFoundError:
    d = {}
except Exception:
    if op == "fresh":
        sys.exit("cannot read the full-suite ledger")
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
    d["landings_since_green"] = int(d.get("landings_since_green", 0)) + 1
    d["landings_since_full"] = n
    if every > 0 and n >= every:
        d["pending"] = {"sha": args[1], "at": now}
        out = "deferred"
    else:
        out = "count %d" % n
elif op == "running":
    d["running"] = {"sha": args[0], "pid": int(args[1]), "at": now}
elif op == "result":
    sha, result, log, label = args
    d.pop("running", None)
    pending = (d.get("pending") or {}).get("sha")
    if result != "inconclusive" and pending and subprocess.run(["git", "merge-base", "--is-ancestor", pending, sha],
                                  stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
        d.pop("pending", None)  # this run covers the pending commit
        d["landings_since_full"] = 0
    d["last_run"] = {"sha": sha, "result": result, "at": now, "log": log, "label": label}
    if result == "inconclusive":
        # A killed or verdict-less run: queued for rerun, never green, never closed.
        d["inconclusive"] = {"sha": sha, "at": now, "log": log, "label": label}
        d.setdefault("pending", {"sha": sha, "at": now})
    if result == "pass":
        d["last_green"] = {"sha": sha, "at": now, "label": label}
        d["landings_since_green"] = 0
        d.pop("inconclusive", None)
elif op == "fresh":
    import calendar
    max_h, max_l = float(args[0]), int(args[1])
    lg = d.get("last_green")
    if not isinstance(lg, dict) or not lg.get("at"):
        out = "stale: no last_green recorded"
    else:
        try:
            green_at = calendar.timegm(time.strptime(lg["at"], "%Y-%m-%dT%H:%M:%SZ"))
        except (TypeError, ValueError):
            sys.exit("invalid last_green timestamp in the full-suite ledger")
        age_h = (time.time() - green_at) / 3600.0
        landings = int(d.get("landings_since_green", 0))
        why = []
        if age_h > max_h:
            why.append("last_green is %.0f hours old (limit %g)" % (age_h, max_h))
        if landings > max_l:
            why.append("%d landings since last_green (limit %d)" % (landings, max_l))
        lr = d.get("last_run")
        if isinstance(lr, dict) and lr.get("result") == "fail" and str(lr.get("at", "")) >= str(lg.get("at", "")):
            # A red full run after the last green blocks until a later pass
            # (audit 2026-12-06: a red nightly used to let pushes through).
            why.append("the latest full run failed (%s, log %s)" % (lr.get("sha", "?")[:9], lr.get("log", "?")))
        running = d.get("running")
        if running is not None:
            pid = running.get("pid") if isinstance(running, dict) else None
            if type(pid) is not int or pid <= 1:
                sys.exit("invalid runner PID in the full-suite ledger")
            try:
                os.kill(pid, 0)
            except ProcessLookupError:
                why.append("the full-suite runner exited without a verdict; rerun required")
            except PermissionError:
                pass  # The PID exists but belongs to another user.
        if d.get("inconclusive"):
            why.append("the latest full run was inconclusive (killed or no verdict) and is queued for rerun")
        out = ("stale: " + "; ".join(why)) if why else "ok"
elif op == "get":
    out = (d.get(args[0]) or {}).get(args[1], "") if isinstance(d.get(args[0]), dict) else ""
if op not in ("get", "fresh"):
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
    sha="$(git -C "$repo" rev-parse --verify refs/heads/main 2>/dev/null)" || exit 0
    verdict="$(state_py landed "$every" "$sha")" || exit 0
    if [ "$verdict" = deferred ]; then
        when="$(nightly_time)"
        reason="$every landings since the last full run; deferred to the nightly quiet window${when:+ ($when)} so a daytime suite does not load the machine; pending through $sha"
        decide defer "$reason"
        echo "background-suite: $reason" >&2
    else
        decide count "$verdict of $every"
        echo "background-suite: landing counted ($verdict of $every)" >&2
    fi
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
    decide start "full suite on $full (run verb, started by hand)"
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
    # record <sha> <pass|fail|inconclusive> <log> <label>: called by nightly-suite.sh.
    state_py result "${2:?}" "${3:?}" "${4:-}" "${5:-nightly}" >/dev/null
    ;;
freshness)
    # freshness: exit 1 when last_green is stale. Bounds: 36 hours = the 03:00
    # nightly plus one missed night and half a day; 24 landings = about two days
    # at the measured ~13 landings/day, so a daytime-deferred suite does not
    # block ordinary pushes. COMMANDEM_FRESH_GREEN_MAX_HOURS / _MAX_LANDINGS override.
    # Fail closed (audit 2026-12-06): with no state the full suite has never
    # been recorded here, so a push cannot claim a recent green.
    [ -f "$state" ] || { echo "background-suite: no state file; freshness cannot be judged, so the push is refused until a full run records green"; exit 1; }
    verdict="$(state_py fresh "${COMMANDEM_FRESH_GREEN_MAX_HOURS:-36}" "${COMMANDEM_FRESH_GREEN_MAX_LANDINGS:-24}")" || exit 1
    echo "background-suite: $verdict"
    case "$verdict" in ok) exit 0 ;; *) exit 1 ;; esac
    ;;
last-green)
    state_py get last_green sha
    ;;
*)
    echo "usage: background-suite.sh landed|run|status" >&2
    exit 2
    ;;
esac
