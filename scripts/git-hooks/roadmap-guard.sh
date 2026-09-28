#!/bin/sh
# Roadmap guard: the STAGED commandem.toml must parse as TOML, every Mission must
# name a defined Campaign, neither the Campaign nor the Mission count may
# SHRINK relative to HEAD, and no Campaign or Mission id present at HEAD may be DROPPED
# (checked independently of count -- a same-count id swap is still a silent
# identity loss) unless the change is a named act (COMMANDEM_ALLOW_ROADMAP_SHRINK=1).
# Trigger (owner, 2026-09-17): "multiple milestones disappeared... it's happened
# more than once" -- that time it was a view cap, not data, but nothing here
# would have caught real loss either; the manifest is rewritten by several
# agents and the roadmap verb, so a silent drop must be impossible to land.
# The id-loss check closes mission 542's 2026-09-23 hazard class: a stale
# binary rewriting the roadmap can silently drop every mission's id via an
# unknown-TOML-key rewrite (see internal/registry.WriteRoadmap's unknown-key
# round-trip fix for the writer-side half of the same fix).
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
def canonical_or_legacy(value, canonical, legacy):
    current = value.get(canonical, []) or []
    return current if current else (value.get(legacy, []) or [])

ms = canonical_or_legacy(doc, "campaign", "milestone")
ph = canonical_or_legacy(doc, "mission", "phase")
titles = {m.get("title") for m in ms}
dangling = sorted({(p.get("campaign") or p.get("milestone")) for p in ph
                   if (p.get("campaign") or p.get("milestone"))
                   and (p.get("campaign") or p.get("milestone")) not in titles})
if dangling:
    sys.exit("roadmap guard: Missions reference Campaigns that do not exist: " + ", ".join(dangling))
try:
    prev = load(head_p)
except tomllib.TOMLDecodeError:
    prev = None
if prev is not None:
    prev_ms = canonical_or_legacy(prev, "campaign", "milestone")
    prev_ph = canonical_or_legacy(prev, "mission", "phase")
    pm, pp = len(prev_ms), len(prev_ph)
    if (len(ms) < pm or len(ph) < pp) and os.environ.get("COMMANDEM_ALLOW_ROADMAP_SHRINK") != "1":
        lost = sorted({m.get("title") for m in prev_ms} - titles)
        sys.exit(f"roadmap guard: the roadmap would SHRINK (Campaigns {pm}->{len(ms)}, Missions {pp}->{len(ph)})"
                 + (f"; missing Campaigns: {lost}" if lost else "")
                 + ". If this removal is deliberate, re-run with COMMANDEM_ALLOW_ROADMAP_SHRINK=1.")

    def id_set(items):
        return {p.get("id") for p in items if p.get("id")}

    for kind, prior_items, current_items in (("Campaign", prev_ms, ms), ("Mission", prev_ph, ph)):
        lost_ids = sorted(id_set(prior_items) - id_set(current_items))
        if lost_ids and os.environ.get("COMMANDEM_ALLOW_ROADMAP_SHRINK") != "1":
            sys.exit(f"roadmap guard: the roadmap would DROP {kind} id(s) present at HEAD: " + ", ".join(lost_ids)
                     + f". Checked independently of {kind} count (a same-count id swap/loss is still a silent"
                     + " identity loss). If deliberate, re-run with COMMANDEM_ALLOW_ROADMAP_SHRINK=1.")
print(f"roadmap guard: ok ({len(ms)} Campaigns, {len(ph)} Missions, no dangling refs, no dropped ids)")
PY
