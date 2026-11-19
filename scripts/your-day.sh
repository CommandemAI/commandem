#!/usr/bin/env bash
# `make your-day`: drive the REAL assembled app through the owner's everyday
# flows with fake agents (test/fakeagents; no provider calls, no spend).
#
#   scripts/your-day.sh                      run every YourDayTests flow
#   scripts/your-day.sh --filter CLASS[/m]   run a subset (XCTest filter)
#   scripts/your-day.sh --control NAME       red control: break the build or a
#                                            fake as scripts/your-day-controls/
#                                            NAME.conf says, run the flow, and
#                                            require it to FAIL
#   scripts/your-day.sh --no-build           reuse the existing debug build
#
# Output: menubar/.build/your-day/report-<timestamp>.json
#   {flows:[{name,pass,evidence,failure}], build, signed_identity, screen_recording}
# Exit 0 only when every flow passed (or, for --control, the flow failed).
#
# Isolation: the app runs from a per-run directory (private HOME, support dir
# seeded with fixture projects, throwaway prefs domain via the live-harness
# marker, Midnight theme). It never reads the owner's support dir or prefs and
# never talks to the owner's running app (no URL routing; a file hook inside
# the run dir).
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
repo="$(cd "${here}/.." && pwd)"
cd "${repo}"

filter="YourDayTests"
control=""
build=1
while [ $# -gt 0 ]; do
  case "$1" in
    --filter) filter="$2"; shift 2 ;;
    --control) control="$2"; shift 2 ;;
    --no-build) build=0; shift ;;
    *) echo "usage: your-day.sh [--filter F] [--control NAME] [--no-build]" >&2; exit 2 ;;
  esac
done

heavy="${HOME}/Library/Application Support/commandem/orchestration/heavy.sh"
run() { # run a heavy command through the shared lock when it exists
  if [ -x "${heavy}" ]; then "${heavy}" "${COMMANDEM_HEAVY_LABEL:-claude1}" -- "$@"; else "$@"; fi
}
export COMMANDEM_SWIFT_JOBS="${COMMANDEM_SWIFT_JOBS:-4}"

stamp="$(date +%Y%m%d-%H%M%S)"
out="${repo}/menubar/.build/your-day"
rundir="$(mktemp -d /tmp/commandem-your-day.XXXXXX)"
parts="${rundir}/report-parts"
mkdir -p "${out}" "${parts}"
report="${out}/report-${stamp}${control:+-control-${control}}.json"

restore_paths=""
restore() {
  if [ -n "${restore_paths}" ]; then
    # shellcheck disable=SC2086
    git -C "${repo}" checkout -- ${restore_paths} >/dev/null 2>&1 || true
    restore_paths=""
  fi
}
trap restore EXIT
trap "exit 130" INT TERM HUP

# --- red control: break the thing the flow guards -----------------------------
env_overrides=""
if [ -n "${control}" ]; then
  conf="${here}/your-day-controls/${control}.conf"
  [ -f "${conf}" ] || { echo "your-day: no control named ${control} (${conf})" >&2; exit 2; }
  FLOW_FILTER=""; REVERT_COMMIT=""; REVERT_PATHS=""; ENV_OVERRIDES=""; DESCRIPTION=""; SED_FILE=""; SED_EXPR=""
  # shellcheck disable=SC1090
  source "${conf}"
  [ -n "${FLOW_FILTER}" ] && filter="${FLOW_FILTER}"
  env_overrides="${ENV_OVERRIDES}"
  if [ -n "${REVERT_COMMIT}" ]; then
    # In-place reverts are only safe in a workbench with a clean tree.
    case "$(cd "${repo}" && pwd -P)" in
      /Users/*/Code/Commandem) echo "your-day: refusing an in-place --control revert in the primary checkout" >&2; exit 2 ;;
    esac
    git diff --quiet && git diff --cached --quiet || { echo "your-day: refusing an in-place --control revert with a dirty tree" >&2; exit 2; }
    git diff --quiet -- ${REVERT_PATHS} || { echo "your-day: ${REVERT_PATHS} has uncommitted edits; commit first so the control can restore them" >&2; exit 2; }
    git diff "${REVERT_COMMIT}^" "${REVERT_COMMIT}" -- ${REVERT_PATHS} | git apply -R
    restore_paths="${REVERT_PATHS}"
    build=1
  fi
  if [ -n "${SED_FILE}" ]; then
    # A one-line sabotage of the build (restored by the trap), same guards as a revert.
    case "$(cd "${repo}" && pwd -P)" in
      /Users/*/Code/Commandem) echo "your-day: refusing an in-place --control patch in the primary checkout" >&2; exit 2 ;;
    esac
    git diff --quiet && git diff --cached --quiet || { echo "your-day: refusing an in-place --control patch with a dirty tree" >&2; exit 2; }
    restore_paths="${restore_paths} ${SED_FILE}"
    sed -i.ydbak -E "${SED_EXPR}" "${SED_FILE}"; rm -f "${SED_FILE}.ydbak"
    git diff --quiet -- "${SED_FILE}" && { echo "your-day: control patch changed nothing in ${SED_FILE}" >&2; exit 2; }
    build=1
  fi
  echo "your-day: CONTROL ${control}: ${DESCRIPTION}"
fi

# --- build ---------------------------------------------------------------------
cli="${rundir}/commandem"
if [ "${build}" = 1 ] || [ ! -x "${repo}/menubar/.build/debug/CommandemMenuBar" ]; then
  (cd menubar && GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.bareRepository GIT_CONFIG_VALUE_0=all run ./swiftpm.sh build -c debug --jobs "${COMMANDEM_SWIFT_JOBS}")
fi
run go build -o "${cli}" ./cmd/commandem

signed="persistent"
sign_out="$(./scripts/sign-debug.sh menubar/.build/debug/CommandemMenuBar 2>&1)" || { echo "${sign_out}" >&2; echo "your-day: signing failed" >&2; exit 1; }
echo "${sign_out}"
case "${sign_out}" in *"ad-hoc"*) signed="adhoc" ;; esac

# --- run -----------------------------------------------------------------------
export YOUR_DAY_RUN=1
export YOUR_DAY_RUN_DIR="${rundir}"
export YOUR_DAY_REPORT_PARTS="${parts}"
export YOUR_DAY_APP="${repo}/menubar/.build/debug/CommandemMenuBar"
export YOUR_DAY_CLI="${cli}"
export YOUR_DAY_SEED="${repo}/scripts/soak-seed-registry.sh"
export YOUR_DAY_FAKEAGENTS="${repo}/test/fakeagents"
for kv in ${env_overrides}; do export "${kv}"; done

test_status=0
(cd menubar/Tests/YourDay && run swift test --disable-sandbox --filter "${filter}" -j "${COMMANDEM_SWIFT_JOBS}") \
  >"${rundir}/swift-test.log" 2>&1 || test_status=$?
tail -5 "${rundir}/swift-test.log"

# --- report ----------------------------------------------------------------------
build_id="$(git rev-parse --short HEAD)$(git diff --quiet && echo '' || echo '+dirty')"
python3 - "${parts}" "${report}" "${build_id}" "${signed}" "${control}" "${test_status}" "${rundir}" <<'PY'
import glob, json, os, sys
parts, report, build, signed, control, status, rundir = sys.argv[1:8]
flows, meta = [], {}
for path in sorted(glob.glob(os.path.join(parts, "*.json"))):
    data = json.load(open(path))
    if os.path.basename(path) == "_meta.json":
        meta = data
    else:
        flows.append(data)
doc = {"flows": flows, "build": build, "signed_identity": signed,
       "screen_recording": meta.get("screen_recording", "unknown"),
       "control": control or None, "swift_test_exit": int(status), "run_dir": rundir}
json.dump(doc, open(report, "w"), indent=2, sort_keys=True)
print("your-day: report", report)
for f in flows:
    print("  %-28s %s%s" % (f["name"], "PASS" if f["pass"] else "FAIL", ("  " + f["failure"][:160]) if f["failure"] else ""))
if not flows:
    print("  no flows recorded (build or launch failed); see %s/swift-test.log" % rundir)
PY

python3 - "${report}" "${control}" <<'PY'
import json, sys
doc = json.load(open(sys.argv[1])); control = sys.argv[2]
flows = doc["flows"]
all_pass = bool(flows) and all(f["pass"] for f in flows)
if control:
    # A red control must be SEEN failing: at least one flow recorded and failed.
    ok = bool(flows) and any(not f["pass"] for f in flows)
    print("your-day: control %s: %s" % (control, "SEEN FAILING (good)" if ok else "DID NOT FAIL (the flow cannot catch this)"))
    sys.exit(0 if ok else 1)
sys.exit(0 if all_pass and doc["swift_test_exit"] == 0 else 1)
PY
