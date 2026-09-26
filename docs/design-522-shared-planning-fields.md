---
mission_id: m-483ae1f7
---
# Design: shared planning fields and stable cross-project dependency references

Mission `m-483ae1f7` (roadmap index 522 as of 2026-09-24, subject to
renumbering per mission 542's own trigger -- see mission 542's own id,
`m-91c364bc`, for a durable anchor). This mission depends on mission 542
(stable Mission identity) for the durable-id primitive this design builds
on.

Aside: this repository already has a `docs/design-522-monitor-workspace.md`
for an unrelated, shipped feature. The filename collision is itself a live
example of the identity fragility mission 542 exists to close -- this
document is anchored by mission id, not by number, for exactly that reason.

This is a design-only document. It proposes a shape for the next unchecked
task on mission 522 ("Add shared planning fields and stable cross-project
dependency references"); it does not change `commandem.toml`'s Mission
schema, `internal/registry`, `internal/roadmap`, or any Swift source.

## 1. Trigger and evidence

Mission 522 shipped a concurrent `commandem plan --json` read model, a
virtualized Table workspace, and (as of 2026-09-24, commits `d647f799` /
`905b2f9e`) a typed cross-project mutation engine that resolves title,
status, due, `--supports` (Campaign), and Week commitment writes by durable
mission id rather than manifest position. The next unchecked task asks for
shared planning fields (priority, estimate, planned dates, dependencies) and
a stable way to reference a Mission in another project.

Mission 542 shipped exactly the primitive this task was waiting on: every
Mission now carries an `Id string` (`m-<8hex>`, `internal/registry/
registry.go:93`), and `internal/roadmap/mission_ref.go` defines
`MissionRef{Project, N, ID}` with `String()` (emits `Project@m-xxxxxxxx`
when `ID` is set, else legacy `Project#N`), `ParseRef`, `Resolve` (id lookups
never fall back to position), and `CanonicalizeRef` (the writer-boundary
helper that turns either accepted form into the durable id form). Week
commitments, chat anchors, and gate contracts already write through
`CanonicalizeRef`; this design proposes reusing the same primitive for
cross-project dependencies rather than inventing a second one.

Mission 542's own comment thread also carries two directly load-bearing
facts for this design, not just background: a reproduced hazard where a
roadmap-writing binary older than the id-writer silently drops every `id`
key on rewrite (recovered once, 545/545 ids intact, flagged for a
pre-commit guard), and an **unreproduced, still-open** 2026-09-24 incident
where a plain `--set --add-comment` call on mission 506 silently dropped
that mission's `Note` field, with a concurrent-writer race (the
opportunistic GitHub roadmap auto-sync) as the leading, unconfirmed
hypothesis. Both are the same failure class -- silent field loss on a
roadmap write -- and both matter here because this design proposes adding
*more* shared, machine-written fields to the same manifest. More fields on
an unconvicted write path is directly more surface area for that bug class,
not a separate concern from it.

## 2. Shared vs. project-local planning fields

Design 521 already drew this boundary in principle: "Planning fields that
team members or other machines must share belong on the phase and are
additive," while "saved filters, column layouts, collapsed groups,
selections, and unpublished scenarios are user-owned local state" stored in
a mode-0600 Plan file. (Design 521 predates the Mission/Campaign rename and
still says "phase"/"milestone" throughout; this design uses the current
terminology -- Mission, Campaign -- and treats 521's "phase" as "Mission.")
This section sharpens that boundary into concrete fields for this slice.

### Shared: new additive `registry.Mission` fields (git-tracked, per project)

- **`priority`** -- an optional integer rank; unset means unranked. Design
  521 leaves open "whether planning priority is one global value or may
  vary by saved Plan." This design does not force that decision, but it
  does have a structural consequence worth stating plainly: anything stored
  in `commandem.toml` is inherently shared, project-wide state, not
  view-scoped. If per-saved-Plan priority variance is ever wanted, it
  cannot live on `Mission` at all -- it would have to move to the local
  Plan file design 521 already defines, keyed by mission ref, the same way
  saved scopes are. That is a consequence of the shared/local split itself,
  not a new open question this design needs to resolve.
- **`estimate`** -- a coarse size string. Design 521 leaves "duration,
  story-point-like sizes, or a deliberately small T-shirt scale" as an
  editable decision; this design does not force-resolve it either, beyond
  recommending a small closed vocabulary (e.g. `XS/S/M/L/XL`) over a free
  duration, consistent with 521's own steer away from false-precision
  durations.
- **`planned_start` / `planned_end`** -- `YYYY-MM-DD` strings, mirroring the
  existing `Due string \`toml:"due,omitempty"\`` field's format precedent
  exactly (`internal/registry/registry.go:127`).
- **`depends_on`** -- see section 3.

**Explicitly descoped from this slice**, with reasons:

- **Execution preference** (Loadout/agent/model/effort/account/fleet node),
  named as shared state in design 521's list. It is meaningless to store
  before mission 522's own later task, "Integrate guarded dispatch," lands
  -- there is nothing yet to dispatch a preference *to*. Deferred to
  phase F below, not dropped.
- **A gate-contract reference field on Mission.** Design 521 calls the
  attached gate revision "shared execution state," but the link already
  exists as a *computed reverse lookup*: `internal/roadmap/roadmap.go`'s
  `attachedGate` (`roadmap.go:218-233`) matches a gate to a mission by
  `missionRef` or by `missionID`, and `MissionCard.GateID` /
  `GateReadiness` are populated from that join at read time
  (`roadmap.go:178-183`), not stored on the mission. Adding a forward
  `gate_id` field on `Mission` would duplicate state design 521's own
  "Computed evidence" principle explicitly argues against ("never
  persisted as hand-maintained duplicate phase fields"). Recommendation:
  keep gate attachment a computed join in both directions; do not add a
  field for it here.

### Local: the existing per-user Plan file (mode 0600, never touches `commandem.toml`)

Unchanged from design 521: saved filters/scopes, column layout, sort order,
collapsed groups, selection, and unpublished/draft scenario edits. Nothing
in this design adds new local-only fields; it only adds new *shared* ones
above.

### Load-bearing risk, named as a prerequisite, not a footnote

Before or alongside shipping new shared fields, the roadmap write path's
round-trip fidelity needs to be demonstrably closed against both known
failure modes cited above: the stale-binary unknown-key drop, and the
unreproduced 2026-09-24 concurrent-write note-loss incident. This is not a
generic "tests would be nice" caveat -- it is a specific, load-bearing
prerequisite this design calls out by name in the phased plan (section 5,
Phase A), because every new shared field is one more thing the same
unconvicted mechanism can silently lose.

## 3. Stable cross-project dependency references

**Core recommendation: reuse `roadmap.MissionRef` / the `Project@m-id`
string form as-is. No new reference type.**

`MissionRef` already carries an explicit `Project` field independent of
"the current project" (`internal/roadmap/mission_ref.go:13-17`), so it is
cross-project-capable by construction -- today's callers (Week, chat
anchors, gate contracts) simply all happen to reference missions in their
own project. A cross-project dependency is the same reference type used
across a project boundary, not a new concept.

Concretely:

- New field: `Mission.DependsOn []string` with
  `toml:"depends_on,omitempty" json:"depends_on,omitempty"` (a plain TOML
  string array, answering design 521's open "first-class roadmap syntax
  versus a namespaced additive table" question for this field in favor of
  the simplest additive form -- there is no need for a `[[mission.depends_on]]`
  sub-table when each entry is a single opaque string). Each entry is a
  canonical `Project@m-xxxxxxxx` string, normalized through the *existing*
  `roadmap.CanonicalizeRef` at write time -- the same discipline Week,
  chat-anchor, and gate writers already apply, not a new normalization
  path.
- **Direction: store only forward edges.** A mission's `depends_on` lists
  what it is blocked by. "Blocks" / "blocked by" and any other reverse
  index are **computed joins** in Plan at read time, never a second stored
  field. This avoids a dual-write drift class and follows both design
  521's "must not create a second task database" framing and the
  cautionary example already living in this codebase: `Mission.Campaign`
  stores the campaign's *title* directly (`internal/registry/
  registry.go:99-102`), with no id, so a campaign rename silently breaks
  every mission's link to it -- forward-only, id-based storage is exactly
  how this design avoids repeating that mistake for dependencies (see also
  section 4).
- **Resolution boundary.** Single-project `commandem roadmap <project>
  --json` keeps `depends_on` **opaque**: it emits the raw ref strings and
  does not attempt to resolve them, because a single-project read has no
  reason to load every other registered project's manifest just to answer
  "does this ref exist." Resolution belongs in `commandem plan --json`,
  because `roadmap.BoardData()` (`internal/roadmap/roadmap.go:132`
  onward) already walks every registered project's roadmap in one pass to
  build `MissionCard`s. This design proposes a `roadmap.ResolveCrossProject`
  helper that consumes that already-fetched all-projects data (missions +
  ids, keyed by project), rather than doing any new I/O of its own.
- **Visibility contract.** An unresolvable dependency target must surface
  as a **visible, never-silent** condition in the Plan snapshot -- design
  521's own acceptance criteria already state this in the abstract
  ("Dependency cycles, missing references... are visible conditions rather
  than inferred success"); this design makes it concrete by extending
  `planSnapshot` (`cmd/commandem/plan.go:24`) with a per-mission
  `DependencyIssues []string`-shaped field, following the same pattern
  `planSnapshot`'s existing `SourceErrors`-style fields already use for
  partial-source failure -- an unresolved dependency drops nothing from the
  Plan view, it is annotated on the mission that names it.
- **Cycle detection.** A DFS over the `depends_on` graph, computed once per
  `commandem plan --json` call (not per project, not per mission read),
  because Plan is the only place with the full fleet's dependency graph
  loaded at once -- a single-project `roadmap --json` cannot detect a cycle
  that spans two projects it has never opened. Detected cycles are
  reported the same visible way as an unresolvable reference.
- **Write-time validation is soft and best-effort, by design.** If the
  target project is locally registered, validate that the referenced id
  actually resolves in that project's current manifest and warn (not
  block) if it does not. If the target project is not locally known at
  all, accept the reference unvalidated -- this is the legitimate case of a
  multi-machine or Outpost-node fleet where not every machine has every
  project registered locally. The enforcement of "fail visibly" happens at
  *read* time, in Plan, which is the only place with full local
  visibility across the fleet; write time cannot promise more than it can
  see.
- **Implementation note for the next slice.** `MissionCard`
  (`internal/roadmap/roadmap.go:92-112`), the cross-project read shape
  `commandem plan --json` actually returns, is a **hand-mirrored flat
  struct** -- it does not embed `registry.Mission` the way the
  single-project `MissionView` does (`internal/roadmap/design.go:193-197`,
  `registry.Mission` embedded directly). This means the trick that makes
  new `Mission` fields show up in `roadmap --json` for free does **not**
  apply to `plan --json`: `priority`, `estimate`, `planned_start`,
  `planned_end`, and `depends_on` must each be added explicitly to both
  `registry.Mission` *and* `MissionCard`/the code in `BoardData()` that
  populates it. A future implementer should not assume adding the field to
  `Mission` alone is sufficient for Plan to see it.

## 4. Interaction with `--supports` (Campaign) and the Gate Composer

**Campaign and `depends_on` are orthogonal axes**, and no merge between
them is needed. Campaign (`roadmap --supports`) answers "what outcome does
this mission serve" -- a same-project grouping by goal. `depends_on`
answers "what must complete first" -- a cross-project ordering constraint.
A mission can support a Campaign and depend on missions in other projects
at the same time; neither implies or constrains the other.

**Cautionary cross-reference, stated explicitly:** `Mission.Campaign` is a
title-based, id-less link (`internal/registry/registry.go:99-102`,
`// Campaign is the title of the campaign/goal... The link is by title, not
index`) -- title-based, not even index-based, but still not an id. This is
the exact fragility class mission 542 fixed for cross-mission references
(`Project#N` silently retargeting on reorder) applied to a different field
(a plain string title, silently breaking on rename instead of on reorder).
This is precisely why `depends_on` must be id-based from day one, as
proposed in section 3 -- it must not repeat the Campaign mistake in a new
field. As a clearly out-of-scope, deferred note: Campaign itself could
eventually get the same stable-id treatment mission 542 gave Mission, if it
ever needs cross-project references of its own (e.g. "this Campaign in
project A depends on that Campaign in project B"). That is not this
mission's job and is not proposed here.

**Gate Composer: no coupling needed or introduced.**
`GateContract.MissionRef` (`internal/gatecontract/types.go:154`) is a
single scalar string, hashed into `ComputeRevision()`
(`internal/gatecontract/hash.go:35`). `depends_on` lives on the *mission*
manifest -- an entirely separate store (`.commandem/gates/<id>.json` vs
`commandem.toml`). Editing a mission's `depends_on` list never touches a
gate contract's `MissionRef` field, so it never changes a gate's frozen
revision hash. This is stated here explicitly as a boundary guarantee, not
left implicit.

As a clearly-labeled **future, deferred** extension, not core to this
slice: gate readiness/dispatch could eventually treat "a dependency is not
done" as a visible, Plan-level dispatch-blocking condition that *composes
with* (but is not folded into) a gate's own readiness -- mirroring the
pattern design 521 already specifies for a missing or stale gate ("refuses
a required gate that is missing or stale unless the operator explicitly
selects an allowed ungated or force path; any resulting receipt must remain
visibly unverified"), applied to an unmet dependency instead of gate
staleness. This is not proposed as part of this slice.

**Correction while here:** design 521 (line 156) lists gate readiness as
five states ("missing, draft, preflighted, stale, or failed"). The shipped
`internal/gatecontract/types.go:136-141` defines **six**:
`ReadinessMissing`, `ReadinessDraft`, `ReadinessNeedsReview`,
`ReadinessPreflighted`, `ReadinessStale`, `ReadinessFailed` -- `draft` and
`preflighted` are not adjacent; `needs_review` sits between them. Any
future document or UI text describing gate readiness should use the actual
six-state list.

## 5. Phased implementation plan

- **Phase A (prerequisite, blocks B).** Close or bound the roadmap
  write-path field-loss risk named in section 1: a round-trip test
  covering every current field *and* the fields proposed in Phase B, and a
  targeted attempt to reproduce mission 542's open 2026-09-24
  concurrent-write bug (two overlapping `commandem roadmap --set` calls
  against the same manifest, mirroring what actually happened in the
  primary checkout). Shipping more shared, machine-written fields on top
  of an unconvicted loss mechanism multiplies its blast radius; this phase
  either convicts and fixes the mechanism or proves it does not reproduce
  under direct concurrency (in which case the hypothesis in mission 542's
  comment thread needs a different candidate before this design's fields
  ship).
- **Phase B (schema).** Additive `registry.Mission` fields: `priority`,
  `estimate`, `planned_start`, `planned_end`, `depends_on`. Matching
  `roadmap --set` flags. CLI and `--json` only, no UI yet, per this
  project's CLI-is-the-product doctrine.
- **Phase C (reference plumbing).** Normalize `depends_on` entries through
  `CanonicalizeRef` at write time (soft validation per section 3). Extend
  `doctor --missions`' existing audit (`cmd/commandem/doctor.go`,
  `cmdDoctorMissions`) to also flag a `depends_on` entry that fails to
  resolve against a locally-registered target project -- reusing the
  existing audit surface rather than inventing a second one.
- **Phase D (Plan read model).** Add the new fields to `MissionCard` and
  the population code in `BoardData()` explicitly (per the section-3
  implementation note -- this does not happen automatically). Add
  `roadmap.ResolveCrossProject`, per-mission `DependencyIssues`, and
  fleet-wide cycle detection to `commandem plan --json`.
- **Phase E (Swift / UI).** New `PlanMutation` (`menubar/Sources/
  CommandemMenuBar/PlanMutation.swift`) cases for the new fields, following
  the exact existing pattern: resolve the durable mission id to a current
  manifest index via a fresh `roadmap --json --sort order` lookup at
  submission time, refuse when a mission has no durable id, serialize
  same-project writes, compare-and-restore on rollback. No new
  architecture. A dependency-graph view and Board/Timeline grouping by the
  new fields are explicitly mission 522's *next* task ("Add Board,
  Timeline, Dependencies, scenario diff/apply, and capacity overlays"), not
  this one -- Phase E only makes the underlying data available for that
  later task to consume.
- **Phase F (explicitly deferred, not part of this slice).** Execution
  preference fields (Loadout/agent/model/effort/account/fleet node); a
  gate-contract dependency-status check kind (per section 4's deferred
  note); Campaign id stabilization (per section 4's deferred note).

## 6. Acceptance evidence

Adapted from design 521's own acceptance-criteria style, specific to this
slice:

- New `Mission` fields round-trip unchanged through an older-schema
  fixture manifest that predates them (no field loss, no reordering of
  unrelated keys).
- A `depends_on` entry naming an unregistered project is accepted at write
  time and later visibly flagged (never silently dropped) once `commandem
  plan --json` cannot resolve it.
- A `depends_on` entry naming a real project and a real mission id resolves
  correctly, and continues to resolve to the same mission after the target
  mission's manifest *position* changes (insert, reorder, or removal of an
  unrelated mission) -- proving the durable id, not position, is what is
  actually stored and followed.
- A dependency cycle spanning two projects is detected and surfaced by
  `commandem plan --json`, not silently accepted.
- Editing a mission's `depends_on` list leaves every existing gate
  contract's `revision` hash unchanged (per section 4's boundary
  guarantee).
- Phase A's round-trip and concurrent-write tests pass (or, if the
  concurrent-write bug still does not reproduce under direct concurrency,
  the phase records that honestly rather than shipping Phase B on an
  unconvicted assumption -- per this project's causal-design directive).
