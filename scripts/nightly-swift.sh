#!/usr/bin/env bash
# nightly-swift.sh <checkout> <log> <sha> [label]
#
# The Swift half of the nightly (Mission m-e0a9666c "no false greens"). The
# nightly used to run `make test` (Go only), so a Swift break could sit green
# for days. This runs the whole Swift batch in the Tart VM (make
# swift-test-batch-vm; the host refuses swift-test-full because an xctest
# process can go frontmost on the owner's desktop) and appends its OWN result line
# to the nightly log:
#
#   nightly-swift: result=pass|fail|pass-by-memo|skipped sha=<sha> at=<utc>
#
# pass-by-memo: a recorded swift-full pass for this exact tree (the VM batch
#   records it, tested-tree.sh verifies it) covers the cohort, so it is not
#   re-run. It is reported as its own state, never as a fresh pass, and does
#   not move last_green.
# skipped: not macOS. Never reported as a pass.
#
# A real pass records last_green in <support>/nightly-swift.json (additive,
# schema 1, atomic; a corrupt file is quarantined, a newer schema is left
# alone). Exit status: 0 for pass, pass-by-memo and skipped, else the Swift
# command's status.
#
# COMMANDEM_NIGHTLY_SWIFT_CMD overrides the command (tests); the default is
# `make swift-test-batch-vm`, waiting up to COMMANDEM_VM_GATE_WAIT (default
# 1800 s) for the VM load gate. A VM gate refusal (exit 75) is a fail, never a
# pass.
set -uo pipefail
checkout=${1:?usage: nightly-swift.sh <checkout> <log> <sha> [label]}
log=${2:?}
sha=${3:?}
label=${4:-nightly}
support=${COMMANDEM_SUPPORT_DIR:-$HOME/Library/Application Support/commandem}
state=$support/nightly-swift.json

line() { printf 'nightly-swift: result=%s sha=%s at=%s%s\n' "$1" "$sha" "$(date -u +%FT%TZ)" "${2:+ $2}" >> "$log"; }

record() { # <pass|fail>
    mkdir -p -- "$support" 2>/dev/null || return 0
    python3 - "$state" "$sha" "$1" "$log" "$label" <<'PY' || true
import json, os, sys, time
path, sha, result, log, label = sys.argv[1:6]
d = {}
try:
    with open(path) as f:
        d = json.load(f)
    if not isinstance(d, dict):
        raise ValueError("not an object")
except FileNotFoundError:
    d = {}
except Exception:
    os.replace(path, path + ".corrupt")
    d = {}
if int(d.get("schema", 1)) > 1:
    sys.exit(0)
now = time.strftime("%Y-%m-%dT%H:%M:%SZ", time.gmtime())
d["schema"] = 1
d["last_run"] = {"sha": sha, "result": result, "at": now, "log": log, "label": label}
if result == "pass":
    d["last_green"] = {"sha": sha, "at": now, "label": label}
tmp = "%s.tmp.%d" % (path, os.getpid())
fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o600)
with os.fdopen(fd, "w") as f:
    json.dump(d, f, indent=1, sort_keys=True)
    f.write("\n")
os.replace(tmp, path)
PY
}

if [[ -z "${COMMANDEM_NIGHTLY_SWIFT_CMD:-}" && "$(uname -s)" != Darwin ]]; then
    line skipped "reason=not-macos"
    exit 0
fi

if (cd -- "$checkout" && bash scripts/git-hooks/tested-tree.sh check swift-full) >> "$log" 2>&1; then
    line pass-by-memo "reason=swift-full-memo"
    exit 0
fi

if [[ -n "${COMMANDEM_NIGHTLY_SWIFT_CMD:-}" ]]; then
    read -r -a cmd <<< "$COMMANDEM_NIGHTLY_SWIFT_CMD"
else
    export COMMANDEM_VM_GATE_WAIT=${COMMANDEM_VM_GATE_WAIT:-1800}
    cmd=(make swift-test-batch-vm)
fi
echo "nightly-swift: running ${cmd[*]}" >> "$log"
status=0
(cd -- "$checkout" && commandem slot run --label "$label-swift" -- "${cmd[@]}") >> "$log" 2>&1 || status=$?
if [[ "$status" == 0 ]]; then
    record pass
    line pass
    exit 0
fi
record fail
line fail "exit=$status"
exit "$status"
