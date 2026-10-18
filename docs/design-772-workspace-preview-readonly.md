---
mission_id: m-7aaf3a41
---
# Workspace membership for zero-write Swarm previews

Bounded task `t-bfe57554` supports the still-open S8 CLI task. Source audit
found that the existing workspace membership resolver deliberately quarantines
corrupt state and returns an empty state. A new template preview cannot reuse
that repair behavior while promising no writes or silent target expansion.

Criteria were frozen before source/tests in the private workspace-readonly study
on 2026-10-18 (SHA-256
`c6201fc07620c04dc8a9e96461e4d3c6bd95e4982925c9c32aca2071d2f9eb7e`).
The initial new API deliberately delegates to the legacy reader, to discriminate
real corrupt-file renaming and unresolved-scope fallback from safe preview
behavior. This is a new-feature instrument, not a defect in the intentional
legacy repair policy. The actual first variant failed seven test nodes while
seven healthy/opposite nodes passed. Independent review then added top-level
null and explicit override on a missing store as pre-treatment criteria; the
expanded unchanged delegate failed eight nodes with seven healthy/opposites.
Malformed fixtures were actually renamed, and unresolved/ambiguous selections
were silently unscoped. These failed runs remain recorded separately.

The proposed additive API shares the existing workspace JSON model and decoder.
It returns only explicit members; no facts-based smartgroup evaluation or
execution readiness is inferred. No active workspace means unscoped; an active
workspace with no explicit members is an empty set. Unresolved or ambiguous
active names and unreadable/corrupt state are errors, never unscoped success.
Explicit bypass remains available without reading the state file. Unknown
additive fields/future schema are read without rewriting, projecting only known
members rather than certifying future semantics. Existing APIs retain repair.

Tests use synthetic private stores and preserve bytes, membership, modes and
mtimes; no access-time, concurrent-snapshot, containment or real fleet claim is
made. Matching complete workspace tests passed 19 nodes normally and 19 under
race, with no failures/skips; scoped vet and the CLI build passed. The legacy
quarantine opposite still passes. Exact source reversal recovers the original
reader and every existing writer/selector, and independent source review is
clear. JSON null is an invalid read-only shape; {} retains empty legacy
semantics. Unknown-state refusal is scoped to this additive API.

No provider, owner configuration, native app, full-suite, install or push
is involved. The public template CLI must propagate this API's error; that
public-path control is separate from this library prerequisite.
