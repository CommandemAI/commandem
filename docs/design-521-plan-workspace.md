---
mission_id: m-483ae1f7
---
# Mission 522 design: Plan workspace

Status: read model, Table, shared fields, Dependencies, Timeline, account capacity,
and the first local Scenario overlay shipped; guarded dispatch remains pending

## Trigger and evidence

Commandem has three useful but separate planning surfaces:

- a project roadmap records durable phases, tasks, designs, and evidence;
- the fleet roadmap board finds and moves phases across projects; and
- Week commits a small set of phases for near-term work and joins them to
  provider capacity and completed-run evidence.

Those surfaces do not provide a complete planning loop. A person cannot shape
outcomes across projects, place work into horizons, inspect dependencies and
capacity together, compare a draft plan with the current plan, or apply a set
of changes as one reviewable operation. The fleet already contains more than
1,600 phases, so opening each roadmap separately is also the wrong interaction
for portfolio planning.

The existing RoadmapView performance history supplies a hard constraint: do
not mount a full phase editor for every row. The first Plan view must use a
compact, lazy read model and mount one inspector only for the selected phase.

## Product boundary

### Plan inbox coverage and measured PR review cost

The separately approved host timing on the Go timing candidate measured
29,461 ms in the PR review aggregate out of 29,996 ms in inbox collection;
remote runs took 16 ms and local runs 514 ms. The command joined naturally in
30.095 seconds. The near-30-second context and collectors that swallow errors
leave cancellation and result completeness unknown. An empty `needs_you`
array therefore does not establish that no work needs attention. This sample
attributes the delay to the PR aggregate, not to a particular repository,
network request, search, decoding step or join.

Plan now requests the existing `noPRs` inbox policy. It retains remote runs,
reminders and the other inbox collectors, while the authoritative
`commandem inbox` still requests PR reviews by default. Schema 1 adds
`inbox_coverage: {"partial": true, "omitted": ["prs"]}` and the fixed
`source_errors.inbox` message: "PR reviews omitted from Plan; use commandem
inbox to request PR reviews." Text output and help also name coverage. An
omitted PR leg has no `source_ms["inbox.prs"]` entry; it is not reported as
a measured zero. Existing collectors, their ordering, errors, maintenance and
deadlines otherwise retain their behavior. This is an explicit coverage
tradeoff, not a complete attention or provider-health claim.

The private control first proved that the actual full inbox entered a fake
gh search, stayed held until release, and returned a synthetic PR and a real
due reminder. The original Plan failed the three intended policy assertions;
the candidate made no gh calls and retained the reminder and coverage ledger.
A misleading-ledger control restored PR collection while retaining the partial
label: it failed the actual-call and measured-PR checks, while both full inbox
and `noPRs` opposites passed. The candidate was restored exactly. An earlier
sample was invalid because a no-writer FIFO reader did not join on close;
its cleanup-only sentinel repair and original negative receipt are retained.
Focused normal/race regression, help golden and vet receipts remain required
before this source unit is admitted. No second host measurement or installed
latency improvement is claimed here.

**Roadmap is the canonical work inventory. Plan is the cross-project decision
layer over it.** Plan must reference stable `Project#phase` identities and
write accepted changes back to the owning roadmap. It must not create a second
task database whose titles and completion state can drift from the roadmap.

Week remains the commitment and review view for the current week. It becomes
one saved horizon inside Plan rather than being renamed or duplicated.
Loadouts describe reusable agent behavior; a Plan may select a Loadout for
execution without absorbing Loadout configuration. Mission is reserved for a
bounded roadmap phase rather than a bag of runtime preferences.

This is not a generic document/database builder. It is an execution-aware
planner for people coordinating their own work and coding agents across
projects, providers, accounts, and machines.

## Questions Plan must answer

1. Which outcomes matter now, next, later, or in a dated horizon?
2. Which phases are committed, candidates, blocked, or waiting on a person?
3. What depends on what, and what is on the critical path?
4. Does the plan fit available human time, agent concurrency, account quota,
   API budget, and local compute?
5. Which agent, model, effort, Loadout, or remote node should perform the work?
6. What changed between the draft and the published roadmaps?
7. Which chat, branch, run, test, or receipt proves that planned work finished?
8. Before dispatch, what concrete claims define done, what evidence will prove
   them, and is that gate reviewed and preflighted?

## Information architecture

Plan is a full workspace, reachable from Home, the command palette, and the
existing roadmap-board entry. Opening it preserves the current project and pane
state so planning does not disrupt an active chat.

### Scope rail

The left rail contains saved plans and scopes: All projects, Week, Needs me,
Blocked, Unscheduled, a project, a milestone/outcome, and user-created filters.
The rail displays counts and capacity warnings, not another copy of every
phase.

### Main canvas

The canvas supports five views over the same phase references:

- **Table** is the default power view: virtualized rows, keyboard navigation,
  sortable columns, inline edits, multi-select, and bulk changes.
- **Board** groups by status, horizon, project, owner, or Mission.
- **Timeline** places only work with real dates or estimates; undated work stays
  visible in an unscheduled tray.
- **Dependencies** shows phase-to-phase edges and blocked chains without
  replacing the existing chat/run graph.
- **Week / Review** embeds the existing commitments and receipt-backed review.

The first release ships Table. The remaining views reuse its query, selection,
and mutation contracts rather than defining separate stores.

### Inspector

One persistent right inspector opens for the selected `Project#phase`. It shows
the phase note and editable design, tasks, milestone/outcome, planning fields,
dependencies, recent comments, linked chats/runs/branches/receipts, and the
chosen execution route. Actions open the exact underlying object or stage the
phase for an agent. The inspector uses the existing phase detail and roadmap
mutation paths where possible.

## Data contract

### Canonical shared state

The owning project's roadmap manifest remains authoritative for phase title,
status, tasks, design, due date, milestone, and comments. Planning fields that
team members or other machines must share belong on the phase and are additive:

- priority: integer or unset;
- estimate: a deliberately coarse size or duration;
- planned start and planned end;
- dependency references using canonical project and phase identity;
- optional execution preference: Loadout/role, agent, model, effort, account,
  or fleet node.

An optional gate-contract reference is also shared execution state because it
changes the phase's definition of done. The reference identifies an exact,
immutable revision of the contract defined by
`design-525-evidence-backed-gate-composer.md`; drafts and personal editor state
remain local until attached. Changing the attached revision is a roadmap
mutation, not a view preference.

The CLI must decode older manifests unchanged and preserve unknown fields.
Cross-project dependency references must fail visibly when their target no
longer resolves; they must never silently retarget after phase reordering.

### Personal planning state

Saved filters, column layouts, collapsed groups, selections, and unpublished
scenarios are user-owned local state. Store them in a mode-0600 Plan file keyed
by stable phase references. This state is exportable but does not dirty every
project repository when a person changes a view.

Week commitments continue to use the existing Week store. Plan reads them as a
horizon; it does not copy them.

### Computed evidence

Blockers, needs-you state, provider/account capacity, queued/running agents,
linked chats, git branches, and verified receipts are computed joins. They are
never persisted as hand-maintained duplicate phase fields.

## Editing and safety

Edits in the normal Table view write through the existing roadmap CLI to the
owning project. The UI updates optimistically, then rolls back with a causal
error naming the project, field, command, and failure. Mutations to the same
project serialize; independent projects may update concurrently.

Scenario mode stages changes in the local Plan file. **Apply** opens a review
showing every affected `Project#phase`, old value, and new value. A successful
apply writes each project separately and records partial failure honestly; it
does not claim an atomic fleet-wide transaction. Undo is available until the
scenario is discarded or another source changes the same field.

Moving a phase to done keeps the existing roadmap verification semantics.
Dispatching work uses the current guarded queue/policy path and never turns a
planning edit into silent agent execution.

### Gate-aware planning

Plan is the primary home of the Evidence-backed Gate Composer because the gate
is part of deciding what a phase means before work starts. Table exposes a
computed Gate readiness value: missing, draft, preflighted, stale, or failed.
The inspector shows the claims, required evidence, protected inputs, preflight
result, declared limits, and exact contract revision without duplicating them
into roadmap fields.

Attaching or revising a gate changes the definition of done, so scenario review
includes its old and new revision. Unattended dispatch refuses a required gate
that is missing or stale unless the operator explicitly selects an allowed
ungated or force path; any resulting receipt must remain visibly unverified.
Verifier cost and duration appear only when measured, and unknown values never
render as zero. Gate readiness and results are computed joins over the contract,
run, and receipt rather than hand-maintained phase status.

## First implementation slice

1. Add a single `commandem plan --json` read model that joins the existing
   board, roadmap tasks/milestones, Week commitments, needs-you state, and
   provider capacity concurrently. Include per-source timings and errors.
2. Add a Plan workspace with a virtualized Table, saved filters, keyboard
   navigation, multi-selection, and one selected-phase inspector.
3. Support title, status/horizon, priority, due date, milestone, and Week
   commitment edits through one typed mutation layer with rollback errors.
4. Add a hermetic fixture large enough to catch eager row/editor mounting and a
   snapshot that proves hierarchy, truncation, and selection at laptop size.
5. Replace the roadmap-board command with Plan while retaining Board as a view
   and keeping old deep links compatible.

## Later slices

1. Shared estimates, planned ranges, and stable dependency references.
2. Board grouping, Timeline, and dependency graph.
3. Draft scenarios with diff/apply/undo and conflict detection. The first
   release ships one private mode-0600 draft, baseline-aware partial apply,
   and guarded one-level undo; named/exportable scenario sets remain later.
4. Capacity overlays for human availability, concurrent runs, provider
   accounts, subscription windows, API budget, and local/remote compute.
5. Direct guarded dispatch with Loadout/agent/model/effort selection.
6. Gate Composer integration, preflight, frozen-revision dispatch, and
   claim-level receipt review.
7. Weekly Review that rolls unfinished commitments forward and links every
   completion claim to a receipt or marks it unverified.
8. Portable Plan export/import and optional external-system adapters without
   making a hosted service authoritative.

## Acceptance evidence

- A fixture with at least 2,000 phases across 50 projects loads into Table
  without mounting per-row roadmap editors; scrolling and selection remain
  responsive under the repository's UI timing harness.
- Editing phases from at least three projects changes the exact owning
  manifests, survives reload, and creates no duplicate phase object.
- A broken source or failed mutation leaves other projects usable and states
  its cause in the row/inspector and in the Plan source-error summary.
- Saved scopes and scenarios survive relaunch without modifying project repos.
- Dependency cycles, missing references, quota exhaustion, and partial scenario
  application are visible conditions rather than inferred success.
- Missing, draft, stale, and failed gates are not dispatch-ready; a preflighted
  gate names the exact revision, checks, protected inputs, and known limits.
- Scenario apply reports gate-revision conflicts and partial failures with the
  same honesty as other cross-project mutations.
- Week commitments and verified run evidence appear through their existing
  identifiers and open the exact phase/chat/run/receipt.
- The full Swift and Go gates pass, and the Plan snapshot is visually reviewed
  before the first slice is marked done.

## Decisions still editable

- Whether shared estimates should use duration, story-point-like sizes, or a
  deliberately small T-shirt scale.
- Whether planning priority is one global value or may vary by saved Plan.
- Which planning fields deserve first-class roadmap syntax versus a namespaced
  additive table.
- Whether Apply should create one review branch per affected repository when
  the user wants a shareable planning proposal.
