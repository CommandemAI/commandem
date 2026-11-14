---
mission_id: m-fed79cd3
---
# Mission 2026-10-21 design: a derived Mission step track + quiet trust vocabulary

Status: design record; implementation and qualification addenda follow below.

## Trigger and evidence

Owner question (2026-10-21, relayed verbatim): "how opinionated is our app?
do we have a task/mission/milestone tracker that should be upgraded? how
about the general phases for a mission... is that visually reinforced
throughout the app? how do we emphasize our validation and receipt system
and other checks without making them in your face... it's like providing
info on mouseover or context menu only."

A same-day audit of the live tree found six concrete gaps:

1. `registry.Mission.Status` is a closed four-value enum --
   `now|next|later|done` (`internal/registry/registry.go:398`,
   `MissionStatuses`). It records *scheduling intent*, not *how far the
   work has actually gotten*. There is no field anywhere that says "a run
   started", "a gate ran", or "a commit landed."
2. Evidence that COULD answer that already exists, scattered: gate
   readiness (`missing|draft|needs_review|preflighted|stale|failed`,
   `internal/gatecontract/types.go:134-141`) is a contract-freshness state,
   not a run RESULT; a gate *result* status is a separate, richer enum
   (`passed|rejected|tampered|vacuous|inconclusive|infrastructure-error`,
   `types.go:117-122`); receipts carry `Gate`, `Evaluations`,
   `VacuousVerify`, `TestsRestored`, `Graded`
   (`internal/agents/receipt.go:71-137`); `operation.Lane` carries
   `MissionRef`, `GateContract`, `Branch`, `RunID`, `Reason`, `State`
   (`internal/operation/operation.go:263-297`); `sessiongraph.Anchor`
   already durably links a provider session to a Mission
   (`internal/sessiongraph/sessiongraph.go:46-52`); and 180 commits on
   this very branch already carry a `Mission: m-xxxxxxxx` trailer by the
   lane-rules commit convention (`git log --all --grep '^Mission: m-'`
   returns 180 hits today). None of this is joined into one read.
3. Where a trust signal is rendered today, it is inconsistent or wrong.
   `ReceiptsView.swift`'s `receiptReasonColor` (line ~415) maps BOTH
   `"done"` and `"verified"` to `StatusPalette.good` -- a plain finish and
   an evidenced finish render identically. `agentPhaseColor`
   (`CommandemDialogs.swift:37`) maps `.done` to the same green with no
   verification concept at all. Mission `now`/`next` colors are assigned
   ad hoc and inconsistently across five views (`RoadmapView`:
   now=accent/next=orange; `RoadmapBoardView` + `HomeRoadmapSummary`:
   now=warn/next=info; `RoadmapLanes`: now=info/next=warn; `WeekView`:
   now=good). Swift `ReceiptJSON` (`ReceiptsView.swift:455-470`) does not
   even decode `gate`/`evaluations`/`vacuous_verify`/`tests_restored`/
   `graded` from the wire -- the data that would fix this never reaches
   the view layer.
4. The one place commandem already does this join correctly is
   `cmd/commandem/week.go`'s `buildWeekReview` /
   `joinWeekReceiptRefs` (lines 157-199, 302-330): it grades each weekly
   commitment `verified|unverified|unfinished|missing` by joining
   `sessiongraph.Anchor` (keyed by project+session) against
   `agents.Receipt`, with NO stored Mission field on either side. This is
   the right pattern, under-generalized to one surface.
5. A Mission's own "work on it" draft carries no reference back to the
   Mission at all: `RoadmapView.sendToChat` (`RoadmapView.swift:3939-3948`)
   sets `ChatRegistry...chat(for:).pendingDraft` to a plain string with no
   `roadmap_ref`, even though the chat wire protocol already supports one
   (`userTurn.RoadmapRef`, `internal/agents/chat.go:654`) and the proxy
   already records a successful turn's anchor when it IS set
   (`agentproxy.go:70-106`). The chain exists end to end except for this
   one call site.
6. `docs/design-531-commandem-product-language.md` deliberately reserves
   the word **phase** for an agent run's execution state machine (queued,
   planning, executing, done, ...) and says renaming it to Mission
   vocabulary "would collapse two different concepts." Any new Mission
   progress indicator must use a different word.

## Mechanism (the shape of the fix)

Two independent, parallel-buildable halves, matching the owner's framing
exactly:

- **(a) A derived, Go-computed, never-stored Mission progress indicator**
  built from the evidence in point 2 above, reused as one compact widget
  on every surface that shows a Mission.
- **(b) A progressive trust-disclosure convention**: one always-visible
  glyph (shape, not prose), everything else behind hover or a context
  menu, reusing the hover-card and document-render machinery that already
  exists rather than inventing new per-row interactive state.

Both are additive. `registry.Mission.Status` is untouched -- it keeps
meaning "when should a human work on this" (scheduling intent). The new
field answers a different question -- "what has actually happened" -- and
the two are expected to disagree sometimes (a Mission marked `done` by
hand with no linked run is a real, visible gap this design is partly
built to surface, not paper over).

## Naming: "step", not "phase" or "stage"

Per design-531, **phase** is taken (agent run execution state) and
collapsing it into Mission vocabulary was explicitly rejected as the
wrong fix once already. The coordinator's working name, **stage**, has
its own collision not yet documented anywhere: `internal/operation.Stage`
(`operation.go`) is already a concrete type -- one *dependency group*
inside a cross-project `op`, which can span several Missions. Introducing
a second, differently-scoped "stage" (one Mission's own progress) risks
exactly the kind of ambiguity design-531's own vocabulary audit flagged
for "Matrix" and "Gate" (`docs/design-531-commandem-product-language.md`,
status line + "Mission outcome gates" cross-reference). An `op status`
screen will legitimately need to show an operation's `Stage`s, each
containing `Lane`s, each pointing at a Mission with its own progress --
calling both "stage" in the same sentence is a bug waiting to be written.

**Decision: call the new field a Mission's `step`.** Grep-confirmed
unclaimed (`grep -rn '"step"' internal/ -- no hits` as of this audit).
JSON key `step`; Go type `roadmap.MissionStep` (new, in `internal/roadmap`
alongside `MissionRef`, since Plan/Week/the board already import that
package); rendered as a compact **step track**, never spoken as "phase"
or "stage" in UI copy. If a future surface needs to describe an
operation's `Stage` and a Mission's `step` in the same view (Plan's
Dependencies view plausibly will), the copy says "stage" for the
operation concept and "step" for the Mission concept -- never both for
one thing.

## The five steps and their derivation rules

`Shape -> Build -> Verify -> Land -> Done`, read as "how far is the real
work, independent of what the human marked." A Mission's step is the
**highest** step whose evidence condition holds; later conditions imply
earlier ones are also checked but a gap is possible and is itself
information (see "Honest gaps" below).

| Step | Evidence condition | Data source | What it does NOT prove |
|---|---|---|---|
| **Shape** | The Mission exists (title non-empty). Always true once a Mission is created -- this is the floor, not an achievement. | `registry.Mission` itself | Nothing about the work; a Mission can sit at Shape indefinitely. |
| **Build** | At least one `AgentRun` or chat turn is linked to this Mission: an `agents.AgentRun`/`agents.Receipt` whose session has a `sessiongraph.Anchor{MissionRef: this}`, OR (new, additive) a direct `AgentRun.MissionRef`/`Receipt.MissionRef` field set at dispatch time for a run that was started FROM a Mission (the `op` runner's `Lane.MissionRef` already does this; `autopilot`/`runner`/`enqueue` do not yet -- see Slice 2). | `internal/sessiongraph` (existing), `internal/agents` (new field), `internal/operation.Lane` (existing) | That the run succeeded, that it touched the right files, or that it's finished -- only that work was attempted under this Mission's name. |
| **Verify** | The linked run(s) produced a `gatecontract.GateResult` with `Status == passed`, OR (weaker, flagged distinctly, see "Honest gaps") a receipt with `Graded` set and `VacuousVerify == false`. A `GateResult` whose status is `vacuous`/`tampered`/`inconclusive`/`infrastructure-error` does **not** advance to Verify -- it is evidence of a *problem*, surfaced as the amber integrity signal (see Trust vocabulary) while the step stays at Build. | `agents.Receipt.Gate`/`.Evaluations`/`.Graded`/`.VacuousVerify`; `operation.LaneVerdict` (`design-op-mission-gates.md`'s typed BaseGate/BranchGate evidence) when the Mission was run under `op` | That the gate itself is non-vacuous in a deep sense -- only that commandem's own evaluator reported `passed`. A Mission with **no gate attached at all** (`gatecontract.ContractPaths` + the exact `Project@Mission` / Mission-ID catalog match `design-op-mission-gates.md` already defines returns nothing) can never reach Verify from gate evidence; it may still show `Graded` from the project's plain `check_command` fallback, which is explicitly **review-only** evidence per that same design doc and is rendered with the amber integrity cue, not the green check. |
| **Land** | A commit reachable from the project's default branch carries a `Mission: <this id>` trailer in its body (the existing lane-rules/CLAUDE.md commit convention; `git log <default-branch> --grep '^Mission: <id>$' -1`, already true for 180 commits in this repo today), OR an `operation.Lane` for this Mission has `State` at a post-merge terminal value with a non-empty `Branch` that the integrator's `git merge --ff-only` actually advanced trunk with. | `git log` on the project's own `working_dir` (new, bounded: one `--grep` call per Mission, cached like `push_audit`); `internal/operation` lane state (existing) | That the landed change is the FULL scope of the Mission (a Mission can land partially across several commits) -- Land means "something citing this Mission reached main," not "the Mission is complete." |
| **Done** | `registry.Mission.Status == "done"` AND the Mission reached at least Land. | `registry.Mission.Status` (existing, stored) + the computed Land condition | That the human's "done" and the evidence agree in SCOPE, only that they agree the work landed. A Mission marked `done` that never reached Land is the single most important disagreement this design surfaces -- see "Honest gaps." |

### Honest gaps (what the track is explicitly for exposing)

- **Declared-done, unevidenced**: `Status == "done"` but computed step is
  below Land. Rendered as Done-colored per the stored status (status is
  never overridden) but the step track itself stops short and the trust
  glyph is the hollow/unverified shape, not filled -- the one case where
  the two signals visibly diverge on purpose. This is deliberately the
  same shape of gap `week.go`'s `verified|unverified` grading already
  surfaces at the weekly-commitment level; this generalizes it to every
  Mission, everywhere, not just this week's commitments.
- **No gate attached**: Verify can never be reached from gate evidence.
  The step track shows Build with an amber dot rather than silently
  treating `check_command` health as proof (the exact trap
  `design-op-mission-gates.md`'s own `vacuous_gate` finding and
  `week.go`'s `RunID != ""`-only "verified" check both already warn
  against). The hover card states "no outcome gate attached" in plain
  words.
- **A run exists but nothing was ever evaluated**: Build with no amber or
  green marker at all -- plain neutral. This is the common case today
  (most Missions have never been run through `op` or an outcome gate) and
  must render as unremarkable, not as a problem; a step track that paints
  every ungated Mission amber would be exactly the "in your face" failure
  mode the owner is trying to avoid.

## Where it is computed

A new package, `internal/missionstep` (parallel to `internal/roadmap`,
imported by it the way `internal/health` and `internal/snapshot` sit
beside `internal/registry`): one pure function,
`missionstep.Derive(ctx, project registry.ProjectConfig, m registry.Mission, runs []agents.AgentRun, receipts []agents.Receipt, anchors []sessiongraph.Anchor, laneByMission map[string]operation.Lane) missionstep.Result`,
plus a thin git-log probe (`missionstep.LandEvidence(workingDir, missionID string) (bool, commitSHA string, err error)`)
that is the only part touching a subprocess, so the pure derivation stays
unit-testable without a repo on disk (mirrors the `rules.Bucket` /
`internal/rules` split the attention policy already uses, including its
own measured-precision discipline -- see "Measurement plan").

```go
type Result struct {
    Step       string   `json:"step"`        // shape|build|verify|land|done
    StepIndex  int      `json:"step_index"`  // 0-4, for a progress bar without string comparison
    Trust      string   `json:"trust"`       // verified|unverified|integrity_warning|failed|unknown
    Reasons    []string `json:"reasons,omitempty"` // short causal strings for the hover card
    RunRef     string   `json:"run_ref,omitempty"`
    ReceiptRef string   `json:"receipt_ref,omitempty"`
    LandedSHA  string   `json:"landed_sha,omitempty"`
    GateResult *gatecontract.GateResult `json:"gate_result,omitempty"` // full evidence, hover/context-menu only
}
```

Additive `--json` fields, following the state-file-evolution doctrine
(never bump schema, never rename):

- `roadmap --json` and `plan --json`: each Mission object gains
  `"step": {...Result...}`.
- `status --json` / `stream`'s `snapshot` event: each project's
  attention-relevant Mission (the one in `now`, if any) gains the same
  object under `current_mission_step`, so the sidebar/Home can show the
  glyph with zero extra round-trip.
- `queue --json` / `activity --json`: each `AgentRun`/receipt entry gains
  `mission_ref` (see Slice 2) so the client can look the step up without
  a second call.

Wire vocabulary additions to `contract/vocab.json` (asserted in lockstep
by `contract_test.go` and Swift `WireVocabTests`, per CLAUDE.md's
"Contract resilience" doctrine):

```json
"mission_steps": ["shape", "build", "verify", "land", "done"],
"mission_trust": ["verified", "unverified", "integrity_warning", "failed", "unknown"]
```

**Superseded 2026-10-21** (see "Coordinator real-output review amendments" below): the shipped vocabulary is `["verified", "unverified", "integrity_warning", "failed", "ungated", "unknown", "legacy"]` -- `ungated` per decision 4 above, `legacy` per decision 5 (both DOES render a dedicated, lowest-weight glyph -- "sure add the glyphs to legacy missions", owner, 2026-10-21).

Per the workbench lane rules, any type reachable from `internal/contract`
(`project.Project`, the stream snapshot, API payloads) triggers
`make generate-contract-schema generate-contract-ts generate-contract-kotlin
generate-contract-cs generate-contract-swift-news` and
`scripts/check_contract_clients.py` -- `mission_ref` on `AgentRun`/
`Receipt` and `step`/`trust` on the Mission payload both qualify; this is
scoped into the slice plan below, not left implicit.

## Trust vocabulary: one shared glyph, two independent channels

Single source: a new `TrustGlyph` helper beside `StatusPalette` (same
file, `AppTheme.swift`, since it composes `StatusPalette.State` rather
than replacing it) with one pure function:

```swift
enum TrustGlyph {
    enum Shape { case filledCheck, hollowRing, amberRing, xmark, questionMark }
    static func forTrust(_ trust: String) -> (shape: Shape, color: Color) {
        switch trust {
        case "verified":          return (.filledCheck, StatusPalette.good)
        case "unverified":        return (.hollowRing,  .secondary)
        case "integrity_warning": return (.amberRing,   StatusPalette.warn)
        case "failed":            return (.xmark,       StatusPalette.bad)
        default:                  return (.questionMark, .secondary)
        }
    }
}
```

**Refinement of the owner's one-line brief, stated explicitly rather than
silently narrowed:** the brief grouped "vacuous/failed/integrity warning"
under one amber bucket. This design splits a genuine `rejected` gate
result (the work was evaluated and found wanting -- a real failure) from
`vacuous`/`tampered`/`inconclusive`/`infrastructure-error` (the check
itself could not establish anything, which is a problem with the
*evidence*, not necessarily the work). Lumping both under amber would
teach the owner to read amber as "something broke" when half the time it
means "we don't actually know" -- the exact ambiguity `rules.Reason` and
`week.go`'s honest-grading precedent both already avoid by naming states
separately. The shape carries the primary signal (filled = proven good,
hollow = no proof either way, ring = a process problem, X = a real
failure) so it survives grayscale/CVD; color is the reinforcement, reusing
`StatusPalette`'s existing good/bad/warn/neutral mapping and its
color-blind-safe / stoplight swaps unchanged. This mirrors the existing
checkmark-vs-xmark CVD precedent already documented at
`AppTheme.swift:141` ("the pass/fail glyphs ... already help too") and
the inline `"✓check"` / `"✗check-FAILED"` colored glyph `RunTimelineDoc`
already draws into its `AttributedString` (see Render-doctrine below).

A Go-side mirror (`missionstep.Trust` -> the same five strings) means the
CLI's plain-text `roadmap`/`plan` output can render the identical glyph
with ASCII (`[x]` filled, `( )` hollow, `[!]` amber, `[X]` failed, `[?]`
unknown) -- one semantic source, two renderers, matching the project's
"the GUI is a view" positioning doctrine.

## Progressive disclosure: always-visible vs. hover vs. context menu

The glyph itself is the ONLY always-visible trust signal. Everything else
is layered, generalizing the sidebar hover card
(`docs/design-sidebar-hover-card.md`) rather than inventing a second
mechanism:

| Surface | Always visible | Hover (dwell card) | Context menu |
|---|---|---|---|
| Roadmap pane (`RoadmapView`) | 5-segment step track + glyph per Mission row | Full `Result` -- which run/receipt, gate claims, landed SHA, reasons | Show receipt / Replay / Re-run gate / Open landed commit |
| Plan board/Table (`design-521`) | Glyph in the existing computed "Gate readiness" column (already spec'd there as missing/draft/preflighted/stale/failed -- this reuses that column, does not add a new one) | Same card as Roadmap, via the existing persistent inspector rather than a second hover surface | Same as Roadmap |
| Home / Needs You | Glyph only on a Mission already shown for another reason (never a new row) | Same card | n/a (Home dispatches via existing actions) |
| Sidebar hover card (`SidebarHoverCardModel`) | n/a at the project-row level | New optional section: "Working on: `<title>` `<glyph>`" appended only when a project's `now` Mission exists -- reuses the existing 0.6s dwell, bounded ledger-read pattern, and `nil`-callback-means-no-card contract already documented | n/a (the card is click-through by design) |
| Chat header/transcript | A small receipt chip under an agent's completion message (reuses the existing bubble/tool-row machinery; no new per-message hover state) showing glyph + one word ("Verified") | Tapping the chip opens the Receipts detail for that run | Right-click the chip: Show receipt / Replay |
| Receipts (`ReceiptsView`) | Glyph replaces today's `receiptReasonColor` dot (fixes the done/verified collapse directly) | Existing row expansion gains the gate claims list | Existing actions, no change |
| Run timeline (`RunTimelineDoc`) | Glyph rendered as a colored Unicode character inline in the `AttributedString` document, exactly like the existing `"✓check"`/`"✗check-FAILED"` runs at `RunTimelineDoc.swift:167-172` -- this design extends that exact mechanism to all five trust states rather than adding a sixth ad hoc string | A link run (`AttributedString.Link`, already how `DiffDoc` makes ranges actionable) opens the receipt detail -- no new hover state in a document-rendered pane | n/a inside the document; the pane's existing toolbar gains "Show receipt" for the selected line |
| Swarms (`SwarmListDoc`/`SwarmLiveDoc`) | Same inline glyph-in-document treatment per worker row | Link run to the worker's receipt | Existing swarm actions (stop/steer/budget) unchanged |
| Web (`web/src`) | Glyph (an SVG icon + `aria-label`, not emoji, per the existing `labels.ts` plain-language discipline) in the row | **Tap** opens an expandable detail row (no hover on touch) | **Long-press** opens an action sheet with the same Show receipt / Replay options, mirroring the desktop context menu 1:1 so the contract stays one shape across clients |
| iOS | Same glyph | Tap -> detail sheet | Long-press -> the same action set via a native context menu (`UIContextMenuInteraction`) |

## Render-doctrine constraints (binding, not advisory)

- **Document-rendered panes stay documents.** Run timeline and Swarms are
  already `AttributedString`-over-one-`Text` per CLAUDE.md's "a scrolled
  region renders as a document, never as a stack of composed rows." The
  trust glyph in those panes is a colored character + a link run, exactly
  like the existing check/xmark glyph already is -- never a per-row
  SwiftUI view, never new per-row `@State` hover tracking. This is not a
  new rule; it is this design refusing to be the regression that violates
  an existing one.
- **No new per-row hover state outside the sidebar's existing card.** The
  Roadmap/Plan rows that DO render as SwiftUI views (not documents) get
  the glyph as a plain, static `Image(systemName:)` + color -- no new
  `.onHover`/`@State` per row. The one hover surface is the generalized
  sidebar card (already built, already measured for the equatable-row/
  dwell-debounce discipline); a second independent hover mechanism would
  duplicate `SidebarCardHoverIntent`'s tuning for no reason.
- **The chat receipt chip reuses the existing bubble row machinery**
  (`ChatMessageRow`/`MissionStageRow` family, equatable child structs,
  closures excluded from `==`) -- it is one more static leaf inside an
  already-equatable row, not a new live-state subscriber.
- **No AppStorage write on a per-render path.** The glyph/trust state is
  computed Go-side and arrives via the existing stream/snapshot; nothing
  about this design writes a preference on every message or poll tick.

## Slice plan (each gate fails if the work is absent)

1. **Go: `internal/missionstep` pure derivation + `LandEvidence` git
   probe.** Non-vacuous gate: a new fixture Mission with (a) no linked
   run, (b) a run but no gate, (c) a `passed` gate result, (d) a `done`
   status with no Land evidence must each produce a DIFFERENT `Result`
   (fails if any two collapse to the same step/trust pair). `go test
   ./internal/missionstep/...` must show all four cases red before the
   function exists and green after.
2. **Plumb `mission_ref` onto `AgentRun`/`Receipt` at dispatch time**
   (additive, `omitempty`) for `autopilot --worktree`/`conduct`/
   `orchestrate --goal`/`enqueue` runs started from a Mission's "work on
   it" action, alongside setting `userTurn.RoadmapRef` from
   `RoadmapView.sendToChat` (today's call site that sets none). Gate: a
   hermetic e2e case that dispatches a fixture Mission and asserts the
   resulting queued `AgentRun.MissionRef` is non-empty and round-trips
   through `queue --json` -- fails today (the field does not exist), must
   pass after.
3. **Wire `--json` additions + contract regen.** Gate:
   `scripts/check_contract_clients.py` plus `go test
   ./internal/contract/...` both fail on an intentionally stale generated
   client (prove the check bites) before the real regen, then pass.
4. **Swift: decode the new fields into `ReceiptJSON`/`RoadmapMission`,
   build `TrustGlyph`, fix `receiptReasonColor` and `agentPhaseColor` to
   route through it.** Gate: a golden-ish unit test asserting
   `receiptReasonColor("done") != receiptReasonColor("verified")` once a
   `Gate` with `Status: passed` is present -- fails on current code
   (verified by reading `ReceiptsView.swift:415-418` above), passes after.
5. **Roadmap pane step track + Receipts glyph swap.** Gate: `make
   snapshots` renders the Roadmap row and Receipts row with the new glyph
   present at a fixed pixel region (a snapshot-diff assertion, not just
   "it compiles").
6. **Sidebar hover-card "working on" section + chat receipt chip.** Gate:
   `SidebarHoverCardControllerTests`/`SidebarHoverCardTests` gain a case
   for a project WITH a `now` Mission vs. without, asserting the section
   is present/absent respectively (fails if the card always/never shows
   it).
7. **Run timeline / Swarms document glyph.** Gate: `RunTimelineDocTests`/
   `SwarmListDocTests` assert the rendered `AttributedString` contains the
   expected colored run for each of the five trust states (extends the
   existing check/xmark assertions rather than adding a parallel test
   file).
8. **Web + iOS tap/long-press parity.** Gate: `labels.test.ts` gains a
   `formatMissionTrust` case per state (mirroring `formatMissionStatus`'s
   existing pattern) asserting no raw enum string leaks to the label; an
   iOS `UIContextMenuInteraction` snapshot/unit test asserts the same
   three actions as the desktop context menu.
9. **Make the whole chain visible in `make live-snapshots`.** Gate: add
   one scripted state opening a Mission with a `verified` step and one
   with `integrity_warning`; the CAPTURE SUMMARY must show both at >=80%
   opaque fraction (per the existing completeness floor) -- this is the
   assembled-window check CLAUDE.md requires before any window-level
   change ships.

## Measurement plan: proving it is NOT "in your face"

The owner's ask was explicitly about restraint, not just coverage. Three
concrete, falsifiable checks, reusing the existing `internal/ownereye`
audit framework (`doctor --owner-eye`'s notification-budget /
truthful-status / render-sentinel checks, `internal/ownereye/ownereye.go`)
rather than inventing a parallel one:

1. **A new `ownereye.Check` ("mission_trust_budget")**: counts, per
   session, how many trust-related elements render ALWAYS-visible text
   (not glyph) vs. how many stay behind hover/context-menu. Fails the
   check if any surface in the per-surface table above shows gate claims,
   reasons, or evidence text without a hover/tap/long-press gesture --
   i.e., it mechanically enforces the table rather than trusting review.
2. **A render-storm regression check** (`RenderStormGuardTests`, already
   in the always-run smoke set per the lane rules): the new hover-card
   section and chat chip must not add a hot-read subscriber; the existing
   guard already fails on a reintroduced `chat.streaming`/`chat.thinking`
   read outside `StreamingTail.swift`, so this is enforcement, not a new
   instrument.
3. **A before/after glyph-density count**: `grep -c` the rendered Roadmap
   pane's accessibility tree (via the existing AX-verification harness,
   `reference_ax_verification_infra`) for always-visible trust STRINGS
   (not glyphs) before and after; the acceptance bar is zero new
   always-visible trust PROSE anywhere outside a hover card/context menu/
   detail sheet. A glyph (one character + color) is not prose and is
   exempt by design -- that is the entire point of using a glyph.

## Owner decisions

- **Step-track scope at launch.** (A) Ship the full five-step track
  everywhere in the per-surface table in Slice 5-8. (B) Ship it on
  Roadmap + Receipts only first (Slices 1-5), defer chat chip/Swarms/web/
  iOS to a follow-up Mission once the glyph semantics have been lived
  with. *Recommended: B -- the glyph vocabulary is new and cheap to
  revise before it is in six places at once.*
- **Verify threshold strictness.** (A) Verify requires a `passed`
  `GateResult` only (strict; most Missions today will sit at Build
  forever since few use outcome gates yet). (B) Verify also accepts a
  non-vacuous `Graded` check_command result as a WEAKER verified
  (distinguished by trust sub-state, not the step itself). *Recommended:
  A for the step calculation, with B surfaced only as a distinct trust
  value (e.g. `verified_weak`) so the strict/loose distinction is never
  hidden -- avoids exactly the `week.go` "`RunID != ""` == verified" trap
  this design is correcting.*
- **Land evidence cost.** The `git log --grep` probe is one subprocess
  call per Mission per render; for a project with thousands of commits
  this needs a cache (keyed by HEAD sha, invalidated on advance, mirroring
  `push_audit`'s own reflog-based incremental read). (A) Build the cache
  in Slice 1. (B) Ship uncached first, measure actual latency on the real
  registry (some projects run `commandem health`-style full scans
  already), add caching only if `doctor`'s existing timing instrumentation
  shows it matters. *Recommended: B -- avoid speculative caching the
  causal-design doctrine already discourages ("fix only what the evidence
  convicts").*
- **Mission-with-no-gate default trust.** (A) `unverified` (neutral
  hollow ring) -- today's overwhelming majority case, renders as quiet as
  possible. (B) A distinct `ungated` trust value with its own (still
  quiet, non-amber) glyph, so "no one ever attached a gate" is
  distinguishable from "a gate exists but hasn't run yet." *Recommended:
  B if Plan's gate-readiness column (design-521) ships before this lands
  (it already distinguishes `missing` from other readiness states, so
  reusing that exact distinction costs nothing); otherwise A for the
  first slice, revisit once Plan's gate composer exists.*

## Owner decisions, resolved (2026-10-21)

> **Superseded in part, 2026-11-13.** Decision 2 below made a passing
> project test render the filled `verified` glyph. The owner decision of
> 2026-11-13 ("Verified = fails on base, passes on work; approval optional";
> `docs/architecture/DECISIONS.md` decision 5, which wins over this file)
> changed that: "verified" means the check was seen to fail on the unchanged
> base and pass on the work, and approval of the check is an optional
> stronger mark. A passing project test or receipt gate still advances the
> step to Verify, but it ran with no base arm, so its trust is `unverified`
> with `trust_state: check_passed_unproven` ("Check passed, not shown to
> discriminate"). The word is decided by `internal/missiongrade` (`Trust`)
> for every surface. The source naming rule stands: the card still says
> which kind of check passed. The glyphs changed with it: the seal is
> verified, the seal with a small plus is verified with an approved check,
> and a half-filled ring is the unproven pass.

The owner accepted the recommendations with one change: "Accept, but make
Verify also count a passing project test as verified."

1. **Launch scope: B.** Roadmap + Receipts first (Slices 1-5). Chat chip,
   Swarms, web and iOS follow once the glyphs have been lived with.
2. **Verify threshold: owner override of the recommendation.** A
   non-vacuous passing project test (`Receipt.Graded` set and passed,
   `VacuousVerify == false`, `tests_restored` absent) advances the step to
   **Verify** and renders the same filled `verified` glyph as a passed
   outcome gate. Two guardrails keep this honest rather than loose:
   - A vacuous or tampered result (`VacuousVerify`, restored tests, a
     `vacuous`/`tampered`/`inconclusive`/`infrastructure-error` gate) still
     stays at Build with the amber `integrity_warning` glyph.
   - The hover card and context menu always name the SOURCE of the
     verification ("verified by project tests" vs. "verified by outcome
     gate"), so the distinction is one hover away, never hidden.
   Scope: this is the DISPLAY rule for the step track only. `op`
   auto-merge still requires a Mission outcome gate per
   `design-op-mission-gates.md`; `check_command` remains review-only
   evidence there. This supersedes the "rendered with the amber integrity
   cue" sentence in the Verify row and "No gate attached" honest-gap
   bullet above for the case where a non-vacuous project test passed.
3. **Land evidence cost: B.** Ship uncached, measure on the real
   registry, cache only if measured latency warrants it.
4. **No-gate default: B.** A distinct quiet `ungated` value (Plan's gate
   column already distinguishes `missing`). With decision 2, a Mission
   whose project tests passed is `verified` regardless; `ungated` applies
   when neither a gate nor a passing non-vacuous project test exists.
5. **`legacy` glyph visibility (2026-10-21, Slice 4): legacy DOES get a
   glyph.** The coordinator's real-output-review amendment (see
   "Coordinator real-output review amendments" below) had proposed
   rendering NO glyph at all for `legacy` -- a done Mission whose own
   activity predates this project's Mission-trailer convention entirely,
   measured at 621 of this repo's own 888 Missions. The owner reversed
   that on review: "sure add the glyphs to legacy missions." `legacy` now
   gets its OWN shape (`TrustGlyph.Shape.archive`, a small dimmed square --
   distinct from `ungated`'s dash and `unverified`'s open ring) rendered
   at the LOWEST visual weight of every trust state (`Color.secondary.
   opacity(0.55)` vs. plain `.secondary` elsewhere) -- informational, never
   painted with the weight of `unverified`'s genuinely-recent mismatch.
   Implemented in `TrustGlyph.forTrust`/`.systemImage`/`.character`
   (AppTheme.swift) and exercised in both the Roadmap document glyph
   (`RoadmapView.missionProgressRun`) and the off-screen snapshot fixtures
   (Snapshot.swift). This closes the "pending owner confirmation" note
   left in section 2 below and at this doc's vocabulary-table footnote.

## Coordinator real-output review amendments (2026-10-21)

Slice 1+3 landed (`e91eb3a2`), then a coordinator review of REAL output
(`roadmap Commandem --json` against this repo's own 888-Mission history)
found three correctness issues the fixture-level tests had not caught,
because the fixtures used synthetic evidence rather than this repo's
actual commit trailers. All three are fixed by a follow-up commit on the
same branch (see this Mission's commit log for the exact SHA); this
section records what changed and why, including a vocabulary amendment
that needs owner confirmation like every other value in this document.

### 1. Trailer parsing widened; ordinal resolution found UNSAFE

The original `missionTrailerRe` required a `Mission:` line to contain
EXACTLY one `m-xxxxxxxx` id and nothing else. A repo-wide survey of this
project's own history (`git log --format=%B | grep '^Mission:'`) found
808 total `Mission:` trailer commits, broken down:

| Form | Count | Example |
|---|---|---|
| Bare ordinal (one or more, comma-separated) | 624 | `Mission: 697`, `Mission: 415, 801` |
| Valid `m-xxxxxxxx` id (possibly with a trailing fragment) | 184 | `Mission: m-914cd4b5` |
| -- of which: semicolon-suffixed (Codex `; task:` convention) | 4 | `Mission: m-cbf4e861; task: t-af239b39` |
| -- of which: ordinal + parenthetical id | 1 | `Mission: 772 (m-7aaf3a41)` |
| -- of which: id + free-text parenthetical | 1 | `Mission: m-a83c107e (comment added via the claude-flakyperf workbench...)` |

(A separate, even older `Phase: N` trailer convention also exists, 272
commits -- left untouched; it predates "Mission" terminology entirely per
`docs/design-531-commandem-product-language.md` and there is no basis to
assume it shares today's roadmap's ordinal numbering.)

**Fix:** `extractMissionIDs` (land.go) now scans the WHOLE captured
`Mission:` line for any word-bounded `m-[0-9a-f]{8}` occurrence, rather
than requiring the line to contain nothing else. This accepts every real
form above with one id-shape pattern, no per-separator grammar needed.
Measured effect: 184 -> (184 of 808, i.e. every `m-id`-bearing commit,
including the 6 previously-dropped multi-form ones) now parse correctly;
see `internal/missionstep/land_test.go`'s `TestExtractMissionIDs*` cases,
each reproduced from a REAL commit in this repo.

**Ordinal resolution (`Mission: <N>`) is NOT implemented, and is UNSAFE
in general -- here is why, concretely, not by assumption.**
`roadmap.ParseRef`/`CanonicalizeRef` CAN resolve a legacy `Project#N`
reference, but only against the manifest's CURRENT 1-based positions.
`cmd/commandem/roadmap.go`'s own `--rm` and `--move` handlers splice/
reorder that slice in place: a removal shifts every LATER Mission's
position down by one, and a move reorders arbitrarily. Both handlers
ALREADY disclose this exact consequence back into the affected Missions'
own comments ("Forced Mission removal ...; later display positions
changed"), which is itself the project's own acknowledgment that a
position is not a stable identity over time. So a historical `Mission:
697` trailer resolved against TODAY's manifest can silently name the
WRONG Mission if any removal/move happened in the repo's history between
that commit and now -- the mapping is NOT safe, and this package
deliberately does not attempt it. (Whether a removal/move has ever
ACTUALLY happened in this specific repo was not exhaustively verified
across every historical commit -- that would need an O(commits) walk of
the manifest's own diff history -- but the mechanism existing, used, and
self-disclosing this exact failure mode is sufficient to treat the
mapping as unsafe rather than empirically clearing it case by case.) The
practical consequence is covered by amendment 2 below: a Mission whose
only historical evidence is an ordinal trailer reads as "no linkage
data" to this package, which is precisely the bucket the new `legacy`
trust value treats quietly rather than as a declared-done-without-
evidence mismatch.

### 2. Historical noise; new `legacy` trust value (DESIGN AMENDMENT; glyph visibility resolved by owner decision 5 above)

Measured distribution on this repo BEFORE this amendment (after the
Slice 1+3 trailer-parsing fix above, which only marginally changed the
numbers -- the bulk of the noise was never a parsing bug, it was 744 done
Missions predating ANY trailer convention):

| step | trust | count |
|---|---|---|
| shape | unverified | 735 |
| shape | unknown | 152 |
| land | unknown | 1 |
| land | done (n/a, step=done) | 9 |

735 of 888 Missions (83%) rendered the alarming "declared done,
unevidenced" hollow mark -- nearly every finished Mission in the repo,
because this project's `Mission: <id>` trailer convention itself only
began partway through its history (the earliest commit anywhere in
`main` carrying a durable-id trailer is from well after most of these
744 Missions were already marked done).

**Amendment:** a new quiet trust value, `legacy`, for a done, unlanded
Mission whose own evidence gives no reason to expect Land/run evidence
to exist:

- The PROJECT has no `Mission: m-xxxxxxxx` trailer convention at all
  (its `EarliestTrailerAt` -- the earliest such commit anywhere in the
  project's scanned history, computed in the SAME `git log` pass
  `LandCache`/`scanLand` already run -- is zero): never fair to call
  ANY Mission "recently declared done without evidence" when the
  convention itself was never used.
- The MISSION has no comments at all (no timestamp evidence to judge
  by -- "or have no linkage data at all").
- The Mission's own most recent comment predates the project's
  `EarliestTrailerAt`.

`unverified` is now reserved for the genuinely recent case: a Mission
whose own last-recorded activity is AT OR AFTER the convention existed,
still declared done, still with zero Land evidence -- the real,
actionable mismatch this design exists to surface.

This is a REAL CHANGE to the design's vocabulary beyond what the owner
resolved (decisions 1-4 above did not anticipate a time-based legacy
split), proposed in direct response to the coordinator's real-output
review. `contract/vocab.json`'s `mission_trust` array and
`missionstep.Trusts()` already carry it so the Go/JSON side is internally
consistent. **Resolved 2026-10-21 (owner decision 5, above):** `legacy`
DOES get a dedicated Swift glyph (`TrustGlyph.Shape.archive`), at the
lowest visual weight of every trust state -- not the "no glyph at all"
the coordinator had proposed pending this exact confirmation.

### 3. `ungated` reconciled: Land evidence alone now qualifies

Owner decision 4 reads "`ungated` applies when neither a gate nor a
passing non-vacuous project test exists" -- with NO requirement that a
run specifically exist. The shipped Slice-1 code read it more narrowly:
the base Trust switch only recognized `ev.buildHeld` (a linked
AgentRun/Receipt/op Lane), so a Mission that reached the Land step
PURELY via its git trailer -- no run ever dispatched, e.g. a hand-
authored commit, or one predating `AgentRun.MissionRef` existing --
fell through to `TrustUnknown` ("nothing is known at all"), which is
wrong: something DID happen (it landed on trunk), nothing evaluated it.
That is `ungated`'s exact definition, not `unknown`'s.

**Fix:** the base switch's Build case is now `case ev.buildHeld ||
in.Land.Landed:` -- `TrustUngated` fires whenever SOME evidence exists
(a run OR a landed commit) and nothing verified it; `TrustUnknown` is
reserved for the true floor, Step==Shape, nothing at all.
`TestDeriveLandViaGitTrailer` (missionstep_test.go) now asserts
Trust==Ungated for exactly this case, red-first verified (reverting the
`|| in.Land.Landed` clause reproduces `TrustUnknown` and fails the
assertion).

### Distribution after all three fixes

| step | trust | count |
|---|---|---|
| shape | legacy | (replaces the bulk of the 735 `unverified` rows above -- see the live report in this Mission's commit for the exact post-fix count on a real run) |
| shape | unverified | (the genuinely recent residue) |
| shape | unknown | 152 |
| land | ungated | (was `unknown`; now correctly distinguished) |
| done | (n/a) | 9 |

See this Mission's commit message / the agent's final report for the
EXACT counts from a live `roadmap Commandem --json` run -- this table
names the shape of the change; the commit is the source of the numbers.


## Orchestrate and conduct Mission dispatch (2026-10-21)

The remaining dispatch entry points omitted `--mission`, despite sharing the
existing `acrossRunOpts.missionRef` seam. A test-only baseline on `9cd2e627`
returned naturally with 62 identities: eight existing/no-flag controls passed
and 54 failed on the missing public flag. No future helper or compile failure
was used as the RED. The same 62 identities then passed after wiring task
fan-out, goal fan-out and conduct through the existing Mission resolver.

The optional reference is canonicalized against the selected project's current
roadmap; a legacy `Project#N` resolves to its durable ID. An explicit Mission
requires exactly one selected project. Malformed, dangling and other-project
references refuse before dispatch or conduct decomposition, including before a
detached child starts. No flag leaves cross-project dispatch and ordinary
no-Mission detach behavior intact. Later added workers cannot inherit a Mission
from another project. Operation lanes retain their own frozen route references.

Human and JSON plans name the canonical Mission. Each worker registration
carries it into the existing run/receipt seam. Fake-only actual-binary controls
check every expected run and matching receipt, not just parsed flags; supplied
simple conduct assignments avoid both model decomposition and synthesis. This
qualifies linkage, not task success, gate quality, provider access or merge
authority. No live provider, native app, installation or full suite is used.

The strengthened affected selection passed all 123 identities across 28
top-level groups under race detection, including parent-detach refusals, shared
core legacy normalization, existing conduct/operation dispatch, and exact
reference/design-ID guards (193.867 seconds). Help golden generation passed
31 identities, including the two new verb cases; scoped vet passed in 9.191
seconds and the private CLI build in 17.556 seconds. All recorded groups closed
naturally with unchanged source pins. Actual `man --json` stayed equal to the
frozen summaries, so its JSON snapshot was preserved; generated Markdown and
two authored HTML paragraphs document the flag. Ordinary commit hooks and
coordinator integration are separate receipts. Only bounded child
`t-39a96319` closes; the parent stays open for remaining trust rendering and
evidence joins.


## Operation verdict evidence join (2026-10-21)

Trigger and evidence: an operation could retain a frozen Mission gate and a
real baseline/branch evaluation, yet the Mission step stayed at Build/ungated
because the display joined lanes but omitted Stage.Integration.LaneVerdicts.
Five deterministic store-to-display controls exercised the existing APIs,
without receipts or provider calls. On the unchanged production source they
failed for the intended missing-join mechanism (29.301 seconds): an honest
verdict was not verified, vacuous/dishonest verdicts lacked the integrity cue,
and repeated lane IDs retained the same missing evidence. The authored-only
control remained unevaluated. The same five test IDs passed after treatment
(63.555 seconds). These elapsed times describe separate qualification runs,
not a performance comparison.

Mechanism and change: index verdicts once from the already-loaded operations,
joining LaneID strictly within its containing stage. Preserve frozen lane
binding and operation/stage provenance; orphan or ambiguous lane associations
cannot invent a Mission link. Duplicate verdicts for one lane remain an
integrity warning, regardless of their order. A modern baseline REJECTED and
branch PASSED pair establishes Verify/verified with source gate only when its
frozen contract binding, revision, eligibility, flags, claim/check identities,
hashes and recorded outcome aggregation agree. The display retains the branch
GateResult. Vacuous, dishonest, refused or contradictory records surface the
integrity cue. An authored contract or healthy stacked suite alone does not
establish verification.

Validation: all internal/missionstep race checks passed: 97 test IDs across
40 top-level tests in 11.543 seconds. Expanded controls cover malformed and
future metadata, duplicate verdicts in both orders, sibling isolation,
protected-input and exit-observation contradictions, actual evaluator output,
AggregateAny with a rejected claim, Mission-ID binding, and receipt/Land/Done
compatibility. The Land scan spy proves one scan for an uncached two-Mission
batch, one scan for a cold cached batch, and zero additional scans on a warm
cached batch (1/1/0). No new per-Mission operation-store or git reads are added.
Existing independently passing receipt evidence, declared-done/legacy overrides,
and independent Land/Done derivation remain intact.

The selected CLI/e2e race checks also passed all 17 identities across nine
top-level tests (97.046 seconds), including actual roadmap output and the
numbered-design Mission-ID guard. Scoped vet passed (5.952 seconds), and a
private Go 1.27.2 CLI build passed (13.380 seconds). No binary was installed.

Performance qualification is INCOMPLETE. The preregistered study compared a
pinned main `9cd2e627` binary against the candidate using identical private
copies of the actual registry/support metadata, with a cold validation pair
required before five alternating warm pairs. The first instrument stopped
before any CLI call: its 128 MiB manifest/gate fingerprint budget was too
small. A metadata-only admission found 197,804,914 bytes across 999 regular
observation files. A recorded instrument amendment used a 256 MiB aggregate
bound with unchanged per-file/time limits; three budget controls rejected the
old bound and an over-limit input while admitting that observed size.
The separate second attempt stopped during the first baseline invocation on
an output bound, killed/reaped that owned process group, and never ran the
candidate or warm pairs. The instrument did not preserve which stream hit its
limit (64 MiB stdout or 1 MiB stderr); that distinction is UNKNOWN. Both failed
reports are retained. There is no completed timing pair, median, regression
verdict, or performance acceptance. A reviewed output diagnostic is required
before another attempt. The point-in-time snapshot contained zero operation
records, so even a timing success would measure board overhead; deterministic
fixtures establish the verdict-join behavior separately.

Confidence and limits: this is consistency checking of recorded local
integrator evidence, not authentication, command reexecution, current
filesystem verification, or merge authorization. Evaluate legitimately records
declared check EvidenceIDs without corresponding artifact Evidence rows;
these remain accepted. AggregateAny retains its actual evaluator semantics.
An absent optional exit observation is not a new rejection policy; a present
contradictory observation is rejected. Historical readiness does not expire
for this display, and no new RunID formula is imposed. The strongest historical
independent evidence still wins; this is not a latest-attempt freshness policy.
A verdict does not itself establish that the Mission landed.


Coordinator follow-up (2026-10-21, independently reported by the host lane):
main's board emitted 103,647,235 stdout bytes and zero stderr bytes, with
54,027 cards across 120 projects. Of those, 52,291 cards were workbench-lane
copies of Commandem's roadmap. This explains why the bounded instrument
could not complete its first baseline: the board itself had not adopted
Mission 800's default workbench exclusion. Our original reports retain their
stream-unknown classification; the host measurement is separate evidence.
The coordinator accepted this Unit 2 source with performance explicitly
pending and assigned Unit 3: default aggregate-roadmap workbench exclusion,
an explicit opt-in, and before/after measurement. No third timing attempt or
performance claim is made in this unit.


## Aggregate roadmap workbench exclusion (2026-10-21)

Trigger and evidence: the coordinator independently measured main's board at
103,647,235 stdout bytes, with 54,027 Mission cards, including 52,291 workbench
copies. Aggregate roadmap readers had not adopted the existing status
workbench predicate: cloned lane manifests were counted and rendered as
separate project roadmaps. This host measurement is separate from Unit 2's
stream-unknown bounded failure; it does not retroactively change that report.

Mechanism and change: select registered projects with the existing tag-or-
worktrees-path predicate before loading their manifests and gate catalogs.
Default aggregate board/rollup APIs exclude lanes; existing function signatures
remain wrappers around scoped options. CLI, web, MCP and digest consumers use
that selection. Explicit project reads remain available. CLI
`--include-workbenches`, web `include_workbenches=true` and the MCP tool boolean
opt lanes back into aggregate rows/cards. The fixed aggregate MCP resource
keeps the default; allowed explicit-project resources remain accessible.
Additive `hidden_workbenches` counts excluded registered lane projects, not
Missions, and is zero on opt-in. CLI JSON keeps the count note on stderr; text
uses a footer. Workspace/allowlist selection precedes both exclusion counts
and manifest reads; nil scope means all projects and an empty scope selects
none. Plan/Week board collectors inherit the default without new flags.

The unchanged-source baseline closed with 46 identities: 41 intended failures
exposed clone pollution and missing public controls; five healthy controls
passed, including explicit lane access. A separate candidate control convicted
a scoping regression: dependencies into excluded projects were called missing
despite never being inspected. Its scoped/default cases failed while the
include-all case passed (2.605 seconds). The repair preserves invalid and
genuinely missing warnings and visible cycles; excluded/out-of-scope targets
explicitly say they were not inspected. For a reference outside an explicit
allowed-project set, classification is independent of whether its project is
registered. The public unscoped dependency helper keeps its original behavior.

Qualification: all original 46 controls and 21 strengthening identities passed
in the matching run (54.762 seconds). Expanded affected race checks passed
155 unique identities across 62 top-level tests (152 in 65.313 seconds plus
three disjoint core cases in 3.678 seconds), with no failures or skips. All
33 golden identities passed, including roadmap/digest help; generated Markdown
and reviewed JSON/HTML summaries were updated from the private candidate.
Scoped vet passed in 7.433 seconds, candidate build in 27.961 seconds, and the
private pre-join overlay control build in 45.858 seconds. Owned groups closed
naturally without signals and recorded Go/TOML pins remained exact. No binary
was installed. These are selected checks, not a full-suite claim.

Reference qualification: the initial CLI-reference parity and numbered-design
checks passed, but the reference-identity guard failed before its mutation
arms. Then-current HEAD and candidate had the same 547 exact identity tuples,
while that unchanged guard expected 545. The inherited additions were Fleet
and `commandem deployment`; Unit 3 changes no identity tuple. The coordinator
reviewed and repaired that guard separately as `9ccea01a`. After whole-main
adoption preserved all 20 owned path hashes, the same reference/design group
passed all eight identities in 59.879 seconds, including the four physical
identity mutation controls. Four scoped digest/roadmap rendered-summary checks
and the global static reference-quality checker passed. The static CLI
coverage suite retains two inherited index count failures (167 stated versus
168 declared). No unrelated inventory rebaseline or browser rendering
certification is included. An initial wrong Python import path was invalid;
a subsequent Python 3.14 traceback failed while formatting an assertion.
The Python 3.13 run reported the two concrete count failures; no global
interpreter settings or permissions were changed.

Performance acceptance remains PENDING and belongs to the coordinator at
landing. Seven fake-child controls qualified the private streaming runner and
four schema controls qualified its candidate validator. Final review caught
missing legacy manifest/validation semantics before actual work; 19 additional
normalization controls passed after a private revision. Its actual preparation
then stopped naturally with a categorical TOMLDecodeError, before producing
an admitted snapshot or invoking any board binary. No timing record or new
board invocation resulted. The parser stage/source was not retained by that
handler; this is not a claim that the Go product rejects the same input. The
partial private snapshot, preparation failure, earlier output-bound failure,
and original fingerprint refusal are all retained. Primary holds were released
at each stop. The coordinator explicitly stopped further private instrument
work and will record real-registry interleaved wall time, byte counts and
card/project counts at landing. No size reduction, latency acceptance or
completed Unit 2 timing comparison is claimed by this source unit.

Limits: opt-in restores lane rows/cards but preserves the existing omission
of expensive lane-step derivation; it does not repair the Mission-ID-only
aggregate step-map collision for cloned IDs. Hidden counts include selected
lane registrations even when their manifest is unreadable or empty. Excluded
dependency targets are uninspected, not asserted to exist. Registry metadata
is still loaded for selection; experiment projections retain their existing
collector and then filter output, so this is not an avoidance claim for every
fleet-wide read. No historical records or registry entries are removed. The
parent remains now for remaining trust work.


### Coordinator host acceptance after landing (2026-10-21)

Attribution: the coordinator reported these measurements after landing
`eda61384`, using separately built main `9ccea01a` and Unit 3 binaries on the
real registry. The method was simple interleaved A/B, three pairs, with
`/usr/bin/time`, `wc -c` and JSON card/project counts; reported ambient load
was approximately 38. These are host-reported observations, not output from
our private instrument or independently rerun measurements.

| Observation | Main 9ccea01a | Unit 3 eda61384 |
|---|---:|---:|
| Board JSON bytes, each of three repetitions | 101,912,220 | 2,645,242 |
| Wall seconds, pair 1 | 12.57 | 1.37 |
| Wall seconds, pair 2 | 15.57 | 2.23 |
| Wall seconds, pair 3 | 16.42 | 1.67 |
| Observed median wall seconds | 15.57 | 1.67 |

The coordinator reported approximately 54,000 baseline cards and 1,379
candidate cards across 48 projects. Candidate stderr contained only:
`133 agent-workbench lane(s) hidden (--include-workbenches to show).`
The coordinator accepted Unit 3 and confirmed focused roadmap/cmd/e2e checks
passed on main. No installation, running-app refresh or push status follows
from this source landing and host measurement.

Task `t-a47043ce` retains this timing evidence but remains pending: both host
arms already include Unit 2's operation-verdict join, so these pairs establish
Unit 3's aggregate-board acceptance, not the join's isolated overhead. The
original comparison against a pre-join main and the revised matched
join-off/join-on comparison did not complete. Closing that separate criterion
would need a matched comparison or an explicit criterion amendment. No new
run is started; the coordinator placed this lane on standby. All earlier
failed reports remain preserved.
