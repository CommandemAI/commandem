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

# Name the failures before nightly-suite.sh deletes the scratch checkout
# (2026-12-10: "3 failed" with no names). Reads the cohort logs and summary.txt
# the VM batch fetches into menubar/.swift-batch-vm (BATCHVM_OUT overrides),
# appends `nightly-swift: failed <Class>/<method>` per failed test case plus
# its first assertion line, and keeps a capped copy beside the log. Capped:
# NAMES 40 failures, 300 chars per line, 2 MB per copied file, 5 kept copies.
# Best effort; it never changes the result or the exit status.
keep_failures() {
    local out=${BATCHVM_OUT:-$checkout/menubar/.swift-batch-vm}
    [[ -d "$out" ]] || { echo "nightly-swift: no $out to read failing test names from" >> "$log"; return 0; }
    python3 - "$out" "$log" <<'PY' >> "$log" 2>&1 || true
import glob, os, re, shutil, sys
out, log = sys.argv[1:3]
MAXN, MAXC, MAXB, KEEP = 40, 300, 2 * 1024 * 1024, 5
def clip(x): return x.replace("\n", " ")[:MAXC]
try:
    for ln in open(os.path.join(out, "summary.txt"), errors="replace"):
        if ln.strip():
            print("nightly-swift: summary " + clip(ln.strip()))
except OSError:
    print("nightly-swift: no summary.txt in " + out)
case = re.compile(r"Test Case '-\[(\S+) (\S+)\]' failed")
err = re.compile(r"error: -\[(\S+) (\S+)\] : (.*)")
seen, first, n = set(), {}, 0
for path in sorted(glob.glob(os.path.join(out, "*.log"))):
    cohort = os.path.basename(path)[:-4]
    try:
        f = open(path, errors="replace")
    except OSError:
        continue
    for ln in f:
        m = err.search(ln)
        if m:
            first.setdefault((m.group(1), m.group(2)), m.group(3))
            continue
        m = case.search(ln)
        if m and (m.group(1), m.group(2)) not in seen:
            seen.add((m.group(1), m.group(2)))
            n += 1
            if n <= MAXN:
                k = "%s/%s" % m.groups()
                print(clip("nightly-swift: failed %s (cohort %s)" % (k, cohort)))
                if (m.group(1), m.group(2)) in first:
                    print(clip("nightly-swift: first-assertion %s: %s" % (k, first[(m.group(1), m.group(2))])))
if n > MAXN:
    print("nightly-swift: %d more failures not listed (cap %d)" % (n - MAXN, MAXN))
if n == 0:
    print("nightly-swift: no failed Test Case lines in the cohort logs (harness failure or timeout?)")
dest = log + ".swift-batch-vm"
try:
    os.makedirs(dest, mode=0o700, exist_ok=True)
    for name in os.listdir(out):
        src = os.path.join(out, name)
        if os.path.isfile(src) and (name.endswith(".log") or name.endswith(".txt") or name.endswith(".status")):
            with open(src, "rb") as a, open(os.path.join(dest, name), "wb") as b:
                b.write(a.read(MAXB))
    print("nightly-swift: batch output kept at " + dest)
    old = sorted(glob.glob(os.path.join(os.path.dirname(log), "*.swift-batch-vm")), key=os.path.getmtime, reverse=True)
    for d in old[KEEP:]:
        shutil.rmtree(d, ignore_errors=True)
except OSError as e:
    print("nightly-swift: could not keep batch output: %s" % e)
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
keep_failures
record fail
line fail "exit=$status"
exit "$status"
