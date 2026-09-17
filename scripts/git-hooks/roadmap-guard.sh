#!/bin/sh
# Roadmap guard: the STAGED commandem.toml must parse as TOML, every phase must
# name a defined milestone, and neither the milestone nor the phase count may
# SHRINK relative to HEAD unless the shrink is a named act
# (COMMANDEM_ALLOW_ROADMAP_SHRINK=1). Trigger (owner, 2026-09-17): "multiple
# milestones disappeared... it's happened more than once" -- that time it was a
# view cap, not data, but nothing here would have caught real loss either; the
# manifest is rewritten by several agents and the roadmap verb, so a silent
# drop must be impossible to land.
set -eu
case " $* " in *" commandem.toml "*) ;; *) exit 0 ;; esac
staged=$(git show :commandem.toml 2>/dev/null) || exit 0
head_=$(git show HEAD:commandem.toml 2>/dev/null || true)
printf '%s' "$staged" > "${TMPDIR:-/tmp}/roadmap-guard-staged.toml"
printf '%s' "$head_"  > "${TMPDIR:-/tmp}/roadmap-guard-head.toml"
python3 - "${TMPDIR:-/tmp}/roadmap-guard-staged.toml" "${TMPDIR:-/tmp}/roadmap-guard-head.toml" <<'PY'
import sys, os, tomllib
staged_p, head_p = sys.argv[1], sys.argv[2]
def load(p):
    with open(p, "rb") as f:
        raw = f.read()
    if not raw.strip():
        return None
    return tomllib.load(open(p, "rb"))
try:
    doc = load(staged_p)
except tomllib.TOMLDecodeError as e:
    sys.exit(f"roadmap guard: commandem.toml is not valid TOML: {e}")
if doc is None:
    sys.exit(0)
ms = doc.get("milestone", []) or []
ph = doc.get("phase", []) or []
titles = {m.get("title") for m in ms}
dangling = sorted({p.get("milestone") for p in ph if p.get("milestone") and p.get("milestone") not in titles})
if dangling:
    sys.exit("roadmap guard: phases reference milestones that do not exist: " + ", ".join(dangling))
try:
    prev = load(head_p)
except tomllib.TOMLDecodeError:
    prev = None
if prev is not None:
    pm, pp = len(prev.get("milestone", []) or []), len(prev.get("phase", []) or [])
    if (len(ms) < pm or len(ph) < pp) and os.environ.get("COMMANDEM_ALLOW_ROADMAP_SHRINK") != "1":
        lost = sorted({m.get("title") for m in prev.get("milestone", [])} - titles)
        sys.exit(f"roadmap guard: the roadmap would SHRINK (milestones {pm}->{len(ms)}, phases {pp}->{len(ph)})"
                 + (f"; missing milestones: {lost}" if lost else "")
                 + ". If this removal is deliberate, re-run with COMMANDEM_ALLOW_ROADMAP_SHRINK=1.")
print(f"roadmap guard: ok ({len(ms)} milestones, {len(ph)} phases, no dangling refs)")
PY
