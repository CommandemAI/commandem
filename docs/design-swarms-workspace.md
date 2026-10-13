# Design: the Swarms workspace

Status: phase 1 design, approved for build. Owner decision 2026-10-13 (tapped):
"Build the full Swarms workspace (record + templates + live view + report)."

## 1. Trigger and evidence (why this, why now)

**Trigger.** Owner decision 2026-10-13. Scope: phase 1 (this doc + the Go
record/store/CLI), phase 2 (Swarm Templates), phase 3 (the live Swift
workspace UI). This doc covers the design for all three; only phase 1 ships
code in this lane.

**Evidence of the gap, read off the actual code** (not asserted):

- `conduct` and `orchestrate --goal/--all/--group/--tag` and
  `recipe run --all/--group/--tag --execute` all dispatch a roster of
  workers through the SAME shared seam: `runAcrossProjects`
  (`cmd/commandem/orchestrate.go:969`) calling `registerFleetRun`
  (`orchestrate.go:1287`) once per worker. Every worker becomes its own
  `agents.AgentRun`, keyed by its own `RunID`, with `Kind` set to
  `"conduct"`, `"orchestrate"`, or `"recipe"` (`orchestrate.go:1291-1308`,
  `recipe.go:332-338`).
- `AgentRun` (`internal/agents/runs.go:159-243`) has **no field that groups
  sibling runs from one launch together**. `commandem queue`,
  `queue --receipts`, and `commandem evidence <run-id>` are all RunID- or
  flat-list-shaped. There is no swarm-level status, verdict, cost rollup,
  or report; grouping "the five workers conduct just launched" today means
  eyeballing timestamps and task text.
- There is no saved, reusable, edit-and-replay swarm design. `conduct
  --assign` replays one PREVIEWED plan verbatim, but nothing persists a
  named, parameterized design across invocations the way a Loadout
  persists a model/role/account bundle.
- There is no swarm-wide control. `commandem kill` today resolves
  `--all | <pattern> | --run ID`; there is no "stop just the five workers
  this conduct launch started" without hand-picking run ids.
- `docs/design-swarm-loadouts.md`, `docs/design-swarm-admission.md`, and
  `docs/design-swarm-lease-retirement.md` all use "Swarm" only as an
  adjective for existing fan-out/admission *mechanism* work (worker-count
  routing, turn-slot admission correctness). None of them define a
  first-class Swarm *record*. `grep -rn "type Swarm struct" internal
  cmd/commandem` returns nothing before this doc.

So the gap is real and precisely bounded: the **mechanism** that launches a
roster of workers together already exists and is shared; what's missing is
the **record** that remembers the roster was launched together, the
**template** that lets you save and replay the design, the **live view**
over the roster while it runs, and the **report** once it's done.

## 2. Swarm vs Fleet (owner question, settled)

Owner question: "should we integrate with the fleet manager or make a
distinction between swarms and fleets?" Settled: **distinct concepts, one
integrated surface.** The code itself argues for this split more strongly
than I expected going in -- the boundary I'd draw from first principles
lines up almost exactly with an existing package boundary.

**Fleet = the standing, long-lived capacity.** What already exists under
this name:

- `internal/fleet` (`nodes.json`): registered Outpost nodes -- name, base
  URL, bearer token (`fleet.Node`, `fleet.go:46-52`).
- `internal/execsurface`: the `Surface` interface
  (`Name()/Kind()/Runs()/Receipts()`, `execsurface.go:77-96`) that
  `LocalSurface` (the local `agents.Store`) and `NodeSurface` (a remote
  node) both implement, merged via `MergeRuns`/`MergeReceipts`
  (`merge.go:21,49`) into one queue/attention/activity view.
- the project registry, policy (`internal/policy`), accounts/Loadouts
  (Swift `WorkMode`, `menubar/Sources/CommandemMenuBar/WorkModes.swift:73`),
  health, and attention.

Fleet answers: **where can work run, under what rules, and what needs me
right now.** It is config-shaped, long-lived state that exists whether or
not anything is currently running.

**Swarm = a bounded, time-boxed job.** One goal, one roster of worker runs
launched together, one report. This is exactly the shape `conduct` /
`orchestrate --goal` / `recipe run --all --execute` already have: dry-run
by default, confirm-once, bounded `--fanout`, one throwaway worktree per
worker, a receipt per worker, and the command blocks until the fan-out
joins (`orchestrate.go`'s comment: "receipts are written serially from the
main goroutine after the fan-out joins"). Swarm answers: **what did this
launch do, and what did it cost.** Cluster vs job -- the Fleet is where
jobs run, a Swarm is one job.

The package boundary already drawn in the code backs this up directly:
`internal/execsurface` (Fleet-shaped: capacity, surfaces, merge-and-read) is
a different concern from `internal/orchestrate` + `internal/conductor`
(Swarm-shaped: one goal, a roster, dispatch-and-join). I did not find
anything in the code that argues against the split -- if anything, trying
to fold Swarm INTO Fleet would mean teaching `internal/execsurface`
goal/roster/report semantics it has no reason to carry (a `Surface` is
asked "what's running on you," never "what did launch X do"), and trying
to fold Fleet INTO Swarm would mean a Swarm record owning node
registration and policy, which contradicts "a swarm runs ON the fleet, it
doesn't configure it." So: adopted as recommended.

**Integration rules, concretely:**

- The Swarm record **references** fleet entities and never duplicates
  them: `Project` is the registry name (a string key, not a copied
  config), `Account`/`Role` are read off each worker's own `AgentRun`
  (which already carries them), and a node-hosted worker is identified by
  its existing `Node` field on `AgentRun` (`runs.go:239-241`) -- no new
  surface-identity scheme.
- Each worker shows the surface it ran on: `local` when `AgentRun.Node ==
  ""`, else `node:<name>` -- literally the same distinction
  `execsurface.NodeSurface` already namespaces as `<node>:<run_id>`
  (`fleet.NamespaceRunID`). A swarm roster entry's RunID for a
  node-hosted worker IS that namespaced id; nothing new to invent.
- `queue` / `attention` / `inbox` stay single. `SwarmID` is an additive,
  `omitempty` facet on `AgentRun` (same pattern as the existing `Kind`
  field) -- old runs are simply ungrouped, nothing is forced through a
  swarm lens, and `queue --swarm <id>` becomes a filter, not a new view.
- Node-hosted workers group under the SAME swarm id as local workers in
  the same launch. A cross-project broadcast that happens to include a
  node-backed project stamps `SwarmID` at creation time exactly like it
  stamps `Kind`/`Role` today -- no new remote protocol, since the field
  rides the same `AgentRun` JSON a node already returns from
  `GET /api/queue`.
- In the app (phase 3): Swarms lives inside the Fleet area as a peer tab
  ("Fleet -> Swarms"), not a separate silo. The Fleet's own overview shows
  active swarms as capacity consumers (how many workers of the fan-out
  ceiling a running swarm currently occupies), not as a competing
  top-level concept.

**Data-model boundary** (expanded in detail in Section 4): `Swarm` owns
goal, origin, plan revision, caps, status, and a thin roster of
`(RunID, Project)` pairs. Everything else about a worker -- its phase, its
role, its cost, its branch -- is read live by joining the roster's RunIDs
against `agents.Store.ListRuns()` (local) and `execsurface.MergeRuns`
(fleet-wide, when a worker is node-hosted). The Swarm record is a grouping
+ provenance layer over existing AgentRun/Receipt data, not a second
source of truth for it.

## 3. The Swarm record

New package `internal/swarm`, mirroring the existing
`internal/agents`/`internal/orchestrate` split: `AgentRun` is per-worker,
`Swarm` is per-launch.

```go
type Origin string

const (
    OriginConduct     Origin = "conduct"
    OriginOrchestrate Origin = "orchestrate"
    OriginRecipe      Origin = "recipe"
    OriginTemplate    Origin = "template" // phase 2: launched via `swarm launch`
)

type Status string

const (
    StatusRunning Status = "running"
    StatusDone    Status = "done"    // every worker done, all grades pass (or ungated)
    StatusPartial Status = "partial" // mixed: some done, some failed/killed
    StatusFailed  Status = "failed"  // every worker failed
    StatusKilled  Status = "killed"  // stopped via swarm-wide kill before completion
)

// Swarm is the durable per-launch record: one goal, one roster, one
// report. It references fleet entities (project, node, account, role) by
// id and never duplicates their state -- see design doc section 2.
type Swarm struct {
    SwarmID      string    `json:"swarm_id"`
    Name         string    `json:"name,omitempty"`      // optional human label
    Origin       Origin    `json:"origin"`
    Goal         string    `json:"goal,omitempty"`       // conduct/orchestrate --goal
    PlanRevision string    `json:"plan_revision,omitempty"` // hash of the confirmed plan;
                                                             // lets a report assert the
                                                             // executed plan == previewed plan
    TemplateID   string    `json:"template_id,omitempty"`   // phase 2: if launched from a saved template
    RecipeName   string    `json:"recipe_name,omitempty"`   // origin=recipe only

    Roster []Worker `json:"roster,omitempty"`

    BudgetUSD float64 `json:"budget_usd,omitempty"`
    MaxTurns  int      `json:"max_turns,omitempty"`
    Fanout    int      `json:"fanout,omitempty"`

    Status    Status    `json:"status"`
    CreatedAt time.Time `json:"created_at"`
    StartedAt time.Time `json:"started_at,omitempty"`
    EndedAt   time.Time `json:"ended_at,omitempty"`

    Synthesis string `json:"synthesis,omitempty"` // origin=conduct: conductor.Integrate's output,
                                                    // recorded directly rather than re-derived
                                                    // from a board-message fuzzy match
}

// Worker is intentionally thin: everything about a worker beyond its
// identity is read live by joining RunID against agents.Store.ListRuns()
// / execsurface.MergeRuns, never duplicated here. This is the literal
// form of "references fleet entities, never duplicates them."
type Worker struct {
    RunID   string `json:"run_id"`
    Project string `json:"project"`
}
```

Why `Worker` carries only `RunID`+`Project` and nothing else: Role,
Account, Phase, Node/surface, cost, branch, and diffstat all already live
on `AgentRun` or `Receipt`, keyed by `RunID`. Copying them onto `Worker`
would create a second place those fields could drift (exactly the failure
mode the contract-resilience doctrine exists to prevent). `Project` is
kept redundantly (it's also on the joined `AgentRun`) only because it's
needed to render a roster row before the first join -- a cheap,
deliberate, single-field exception, not a pattern to extend.

**Status is a write-through cache, not a continuously reconciled value.**
There is no daemon watching a swarm (that would be the always-on swarm
door the doctrine keeps shut). `Status` is set at exactly three
checkpoints: `StatusRunning` when the launching command persists the
record right after confirm (before dispatch starts), a terminal status
once `runAcrossProjects` returns and the launching command calls
`swarm.Store.Finish`, and `StatusKilled` when `commandem swarm stop`
executes. Between checkpoints -- e.g. after a crash mid-launch -- the
persisted `Status` can go stale exactly the way `AgentRun.Phase` can; the
fix is the same one `ReconcileStaleRuns` already applies to runs: `swarm
show`/`swarm report` always recompute an ACTUAL status by joining the
roster's live `AgentRun` phases (`DeriveStatus(runs []agents.AgentRun)
Status`, a pure function), and that live-derived value -- not the cached
field -- is what's rendered. The cached field exists only so `swarm ls`
doesn't have to join every swarm's full roster just to show a list.

## 4. Stamping SwarmID onto every launch path

`AgentRun` gains one additive field:

```go
SwarmID string `json:"swarm_id,omitempty"` // internal/agents/runs.go
```

Old runs are simply ungrouped (empty string); no schema bump (same
reasoning as the existing `Kind` field's own comment at `runs.go:213`).

Threading, one line change per call site, no new mechanism:

- `registerFleetRun(store, project, task, o acrossRunOpts)`
  (`orchestrate.go:1287`) gains the swarm id off `o` and sets
  `r.SwarmID = o.swarmID` alongside the existing `r.Kind = o.kind` line.
- `acrossRunOpts` / `orchestrateAcrossOpts` (`orchestrate.go:696-724`)
  gain a `swarmID string` field, threaded from the top of
  `orchestrateAcross` (`orchestrate.go:735`) and the in-project fan-out
  entry in `cmdOrchestrate` (`orchestrate.go:349`) down to every
  `registerFleetRun` call (`orchestrate.go:371` and `:1032`).
- `conduct` (`cmd/commandem/conduct.go:271`) generates one `swarmID`
  right after the `--assign`-confirmed plan is accepted (same moment it
  starts calling `runAcrossProjects`) and passes it through
  `acrossRunOpts`.
- `orchestrate --goal --all/--group/--tag` and in-project `--task`
  fan-out generate one `swarmID` at the top of `cmdOrchestrate`'s
  `--execute` path, before the fan-out begins.
- `recipeBroadcast` (`recipe.go:309-339`) generates one `swarmID` and
  passes it into the `orchestrateAcrossOpts` it already builds
  (`recipe.go:332-338`), alongside the existing `kind: "recipe"`.
- Node-hosted workers: no new remote protocol. A broadcast that includes
  a node-backed project calls `registerFleetRun` for that worker with the
  same `swarmID` as every other worker in the launch -- the field rides
  the normal `AgentRun` JSON a node already returns via `GET /api/queue`.
  `NodeSurface.Runs()` (`internal/execsurface/node.go:41`) needs to carry
  `SwarmID` through its field copy the same way it already carries
  `Kind`/`Role`/`Account` -- a one-line addition per field it currently
  copies, flagged explicitly as a phase 1 build task, not assumed.

**When is the `Swarm` record itself created and finished?** Right after
confirm, before dispatch, so a swarm is visible and "running" from the
first worker's spawn rather than only after the whole batch joins:

1. `swarmID := swarm.NewID()` (same id-shape helper pattern as
   `agents.NewRunID()`).
2. `swarm.Store.Create(&swarm.Swarm{SwarmID: swarmID, Origin: ..., Goal:
   ..., PlanRevision: ..., BudgetUSD/MaxTurns/Fanout: <the caps the
   command was invoked with>, Status: swarm.StatusRunning, CreatedAt:
   now, StartedAt: now})` -- persisted with an EMPTY roster. `swarm ls`
   can see it mid-dispatch.
3. Each successful `registerFleetRun` call appends `swarm.Worker{RunID,
   Project}` to the swarm's roster via `swarm.Store.AppendWorker(swarmID,
   w)` -- a small additive mutate on `internal/swarm`'s OWN store file
   (its own flock, not sharing `agents.Store`'s lock; avoids any
   cross-store lock-ordering risk).
4. After `runAcrossProjects` returns (including the "stopped early via
   `commandem kill`" case), the launching command calls
   `swarm.Store.Finish(swarmID, deriveStatus(joined runs), synthesis)` to
   set `EndedAt` + the terminal `Status` (+ `Synthesis` for `conduct`).

**Dry-run previews never create a Swarm record.** Consistent with
`conduct`/`orchestrate`'s own "dry-run shows the decomposition... nothing
spends until `--execute`" doctrine: `swarm ls` only ever shows real
dispatches, never previews.

## 5. Swarm-wide stop

Reuses `commandem kill`'s existing mechanism unchanged -- no second kill
path. `agentkill.go`'s selector logic (`agentkill.go:113-126`) gains one
more case: `--swarm <id>` builds `sel := func(r *agents.AgentRun) bool {
return r.SwarmID == swarmID }`, then everything downstream (the
`inFlight`/`killShouldSignal` SIGTERM logic at `agentkill.go:139-159`, the
`ErrTerminalRun`-tolerant `PutRun`) runs exactly as it does for `--run
ID` today. `commandem swarm stop <id>` is a thin, discoverable alias for
`kill --swarm <id>` (same code path, not a reimplementation) -- `kill`
stays the one verb a human reaches for in an emergency across the whole
surface, per "Promptless destructive verbs are deliberate: kill (the
emergency brake must never block)."

A remote (node-hosted) worker already kills through `fleet.KillRemote`
(`fleet.go:492`) when its RunID is namespaced `<node>:<id>`; a
swarm-wide stop simply iterates the roster and applies the existing local
or remote kill per worker's `Node` field -- no new remote behavior, just
driving the existing per-run kill across a set instead of a single id.

## 6. Live view and controls

`commandem swarm show <id> [--json] [--watch]` joins the Swarm record
against its roster's live `AgentRun`s (local via `agents.Store.ListRuns()`
filtered by `SwarmID`, plus any node-hosted member via
`execsurface.MergeRuns` when `Worker.RunID` carries a node namespace) and
renders per-worker phase, role, elapsed time, and (once finished)
cost/grade from the matching `Receipt`. `--watch` reuses the existing
`queue --watch` re-render-every-2s loop (v2 conductor P6), scoped to one
swarm's roster instead of the whole queue -- no new polling mechanism.

**Controls, and why each stays inside the guardrail doctrine:**

- **Per-worker steer/kill**: `commandem steer --run <id>` and `commandem
  kill --run <id>` UNCHANGED. The live view is a filtered READ over
  existing primitives; it adds no new control plane. (User-invoked,
  already bounded, already disclosed.)
- **Swarm-wide stop**: `kill --swarm <id>` / `swarm stop <id>` -- Section
  5. Same SIGTERM/stop-sentinel mechanism as every other kill.
- **Budget raise/lower -- HONEST LIMIT, not fully solved in phase 1.**
  `autopilot.Run`'s turn/budget caps are read once at spawn and closed
  over by the running loop; there is no mutable, re-polled budget source
  an already-executing worker checks mid-flight. So phase 1's "budget
  raise/lower" applies ONLY to workers that have not yet been dispatched
  -- meaningful for a swarm launched through the queue-drain path (below),
  where a still-`Queued` `AgentRun`'s stored caps can simply be edited
  before the runner claims it. Raising or lowering the cap on an
  ALREADY-`Executing` worker would require teaching `autopilot.Run`'s
  loop to re-poll a mutable cap source every turn -- out of scope for
  phase 1, named here so it isn't silently assumed to work.
- **Add/remove a queued worker.** `orchestrate`/`conduct`'s own fan-out is
  synchronous: it dispatches up to `--fanout` workers concurrently and
  blocks until the whole batch joins -- there is no pending, addressable
  "queued but not yet started" slot inside that loop to add to or remove
  from. The honest home for this control is the OTHER existing launch
  path: `commandem enqueue` + `runner --workers N` (FIFO batch
  claiming, already bounded and already the queue-drain model). Phase 1
  gives `enqueue` an additive `--swarm <id>` flag so a new task attaches
  to an EXISTING swarm's roster instead of always starting an ungrouped
  run, and "remove a queued worker" is exactly today's `kill --run <id>`
  applied to a still-`Queued` run (build-phase task: confirm
  `agentkill.go`'s selector-match acts on `Queued` runs too, not only
  `inFlight` ones -- flagged as a thing to VERIFY against the real code,
  not assumed from the research pass). A synchronous `conduct`/
  `orchestrate` swarm therefore does not support add/remove mid-flight
  (there is nothing queued to add to); a `runner`-drained swarm does.

No control here starts anything on its own, merges anything on its own,
or lifts any guardrail floor -- every one is either a filtered read, an
existing kill/steer call reused verbatim, or a cap edit on work that has
not yet spent anything.

## 7. The Swarm Report

`commandem swarm report <id> [--json] [--md]`. Derived entirely from
EXISTING data -- no new data source, per the brief:

- **Per worker** (joined by `RunID` across the roster, `AgentRun`, and the
  matching `Receipt` from `agents.RecentReceipts`): `Project`, `RunID`,
  `Role`, `Phase`, `Graded`/`GradeDetail` (the phase-383
  `gradeBranch`/`commitWorktreeQuiet` grading, `orchestrate.go:617,639`,
  which already flows into `Receipt.Graded`/`GradeDetail`), `CostUSD`,
  `Turns`, `DurationS`, `InTokens`/`OutTokens`, `Branch`, `DiffStat`,
  `Reason`/`Err`.
- **Verdict** (new, derived, not stored independently): `"pass"` if every
  worker's `Graded` is `"pass"` or empty (no `check_command` configured);
  `"partial"` if mixed pass/fail; `"fail"` if every graded worker failed;
  `"incomplete"` if any worker has no receipt yet (still running) or was
  killed before finishing.
- **Totals**: sum of `CostUSD`, sum of `Turns`, counts by phase and by
  grade.
- **Failures with reasons**: workers where `Graded == "fail"` or `Phase in
  {Failed, Killed}`, each with its `Err`/`Reason`/`GradeDetail`.
- **Conduct synthesis**: read directly off `Swarm.Synthesis` (Section 3) --
  `conduct` already computes this string in-process via
  `conductor.Integrate` (`conductor.go:130`, call site `conduct.go:304`)
  before board-posting it; recording it onto the Swarm record at the same
  moment avoids a fuzzy board-message join by time window.
- **Branches to review**: the `Branch` list from every worker, exactly the
  set `conduct`/`orchestrate`'s own "review branches before trusting the
  receipt" operating policy already tells a human to check by hand.

**Export via evidence.** `commandem evidence <run-id>` already builds a
single-run bundle (`runEvidenceBundle`, `evidence.go:27-35`, joining
`AgentRun` + `Receipt` + gate + policy decisions + A2A ledger). Phase 1
adds `commandem evidence --swarm <id>`, which builds a
`swarmEvidenceBundle{Swarm swarm.Swarm; Workers []runEvidenceBundle}` by
calling the SAME per-run join (`evidenceDecisionsFor`/`busEventsFor`) once
per roster `RunID` and wrapping the Swarm record around the set -- no new
join logic, a loop over the existing one.

## 8. Storage

New file `swarms.json` under the support dir, mirroring `agents.json`'s
own shape (one file holding both durable records and a shallow secondary
list, per the "not a Store interface, each call site owns its schema"
decision CLAUDE.md already made):

```go
type swarmStoreFile struct {
    SchemaVersion int             `json:"schema_version"`
    Swarms        []*Swarm        `json:"swarms"`
    Templates     []*SwarmTemplate `json:"templates,omitempty"` // phase 2
}
```

- `internal/swarm.Store` owns its own `sync.RWMutex` + its own
  cross-process file lock (a sibling lock file next to `swarms.json`,
  same convention `agents.Store` uses for `agents.json`) -- a SEPARATE
  lock from `agents.Store`'s, so a swarm mutate and an agent-run mutate
  never nest or contend for the same flock.
- Schema ceiling: a `swarmSchemaVersion` const; a write-back refuses to
  rewrite a file stamped with a newer schema version than the binary
  knows (same refusal shape as `agents.go:405-408`).
- Quarantine: a read that fails to parse calls `store.QuarantineCorrupt`
  (renames to `swarms.json.corrupt`, logs, continues with an empty
  store) -- the same self-heal every other state file in this project
  uses, never a silent overwrite of recoverable bytes.
- All fields on `Swarm`/`Worker`/`SwarmTemplate` are `omitempty` except
  the required identity fields (`SwarmID`/`Origin`/`Status`/`CreatedAt`
  on `Swarm`; `RunID`/`Project` on `Worker`), so a future field is free
  to add without a version bump, matching every other store in this
  codebase.

## 9. CLI shape

Per the CLI conventions: positional `<pattern>` for project scoping
(not applicable here -- a swarm isn't project-scoped, it spans projects,
so its positional key is a `<swarm-id>`, the same shape `evidence
<run-id>` and `replay <run-id>` already use); `swarm` itself is a
registry-noun, so its sub-actions are positional subcommands
(`ls`/`show`/`report`/`stop`/`template`/`launch`), matching `tag add/rm`
and `group ls` rather than a pile of mode flags.

```
commandem swarm ls [--json] [--status <s>] [--project <p>]
commandem swarm show <id> [--json] [--watch]
commandem swarm report <id> [--json] [--md]
commandem swarm stop <id> [--yes]              # alias for `kill --swarm <id>`
commandem kill --swarm <id>                     # same code path, Section 5

commandem swarm template ls|show|new|rm         # phase 2, documented, not built
commandem swarm launch <template-id> [--execute] [--json]   # phase 2

commandem enqueue <pattern> "<task>" --swarm <id>   # attach a queued worker
                                                      # to an existing swarm
```

- `swarm launch` does not invent a new dry-run convention: it is
  dispatch-shaped exactly like the `orchestrate`/`conduct` launch it
  replays, so it inherits THEIR existing dry-run-first `--execute` gate
  rather than `swarm` re-deciding the question.
- `--json` always an object with a `schema_version` key:
  `{"schema_version":1,"swarms":[...]}` for `ls`,
  `{"schema_version":1,"swarm":{...}}` for `show`,
  `{"schema_version":1,"report":{...}}` for `report`.

## 10. App surfaces (phase 3) -- affordance ledger written before any Swift

Not built in this phase; specified now so a follow-on lane has a ledger to
build from, per the render-performance doctrine's "write the affordance
ledger BEFORE the code."

- **Location**: Fleet area, peer tab "Fleet -> Swarms" (Section 2's
  integration rule), not a separate top-level silo.
- **List**: a swarm list is naturally short and bounded -- swarms are
  user-invoked, time-boxed launches, not a continuous stream, so this is
  the doctrine's own named EXCEPTION ("a SHORT, SHALLOW list does not
  need converting... five flat rows are fine"). Plain SwiftUI `List` rows
  are appropriate here; do not pre-emptively convert to a document.
- **Per-worker rows inside a swarm's detail view**: reuse `AgentRunRow`
  directly -- a swarm worker IS an `AgentRun`, so this is the SAME
  Equatable-child-struct row the Agents pane already uses, not a new row
  type (the doctrine's own precedent: "ChatMessageRow/ChatTranscriptView +
  MissionStageRow/AgentRunRow/ReceiptRow").
- **The Report body**, by contrast, can embed long content per worker
  (full diffstat, branch names, failure detail, the conduct synthesis
  prose) -- if that content is long enough to scroll, it must render as
  ONE document (reuse `RunTimelineDoc.swift`'s established pattern from
  Mission 382, or `ReceiptsView.swift`'s from Mission 383), never a
  `ForEach` of composed report rows inside a `ScrollView`. This is not
  optional per the doctrine's own measured rule (Section "A SCROLLED
  REGION RENDERS AS A DOCUMENT" in CLAUDE.md); a new report pane that
  ignores it is exactly the class of regression the doctrine exists to
  prevent before it ships once, not after.
- **Controls**: plain buttons invoking the existing fire-and-forget
  dispatch subprocess pattern (`CommandemDispatch.swift`) against the CLI
  verbs in Section 9 -- no new Swift-side business logic, consistent with
  "the shell owns no business logic."
- **Content budget, not a loss ledger**: unlike the historical pane
  conversions (diff/roadmap/log/history), Swarms is net-new UI, so there
  is no prior affordance being traded away. The ledger here is a content
  BUDGET decision instead: per-row = project, phase badge, grade badge,
  cost; click-through = full task text, full diffstat, full failure
  detail (the document). Recorded now so phase 3 doesn't have to
  re-derive it from scratch.

## 11. Honest limits

- Mid-flight budget/turn-cap mutation for an already-`Executing` worker is
  not supported in phase 1 (Section 6) -- the cap is closed over at spawn.
- A dry-run swarm preview creates no durable record; `swarm ls` only ever
  shows real `--execute` dispatches.
- A synchronous `conduct`/`orchestrate` swarm has no addressable "queued"
  slot to add/remove a worker from mid-flight; that control is honest only
  for a `runner`-drained, `enqueue --swarm <id>`-attached swarm.
- Node-hosted swarm workers inherit `execsurface`'s existing
  offline-tolerance: an unreachable node is silently skipped THIS refresh
  (bounded `fanoutLimit=8` concurrent surface calls), so a `swarm report`
  taken while a node is down can show an incomplete roster for a worker
  that is in fact still running -- the same honesty gap `fleet`/`queue`
  already carry today, inherited here rather than newly introduced.
- `Swarm.Status` is a write-through cache set at three checkpoints
  (Section 3), not a continuously reconciled value; a crash mid-launch
  can leave a stale `"running"` status until the next `swarm show`/
  `report` call recomputes live state from the roster's actual `AgentRun`
  phases.
- Swarm Templates (phase 2) and the live Swift workspace (phase 3) are
  specified in this doc but not built in this lane.

## 12. Phase 2 and phase 3 task specs (for a follow-on lane)

**Phase 2 -- Swarm Templates.**

- `SwarmTemplate{TemplateID, Name, Origin, Goal-or-per-project-task-map,
  ProjectSelector (explicit list | group | tag), RecipeName (if
  origin=recipe), per-project Role/Loadout overrides, BudgetUSD/MaxTurns/
  Fanout caps, CreatedAt, UpdatedAt}`, stored in the SAME `swarms.json`'s
  `Templates` array (Section 8).
- `commandem swarm template ls|show|new|rm` -- registry-noun management,
  positional subcommands, mirrors `tag`/`group`.
- `commandem swarm launch <template-id> [--project overrides]
  [--dry-run|--execute]` replays the template through the EXACT existing
  confirmed-plan-replay path `conduct --assign` already offers (dry-run
  shows the resolved roster before anything spends; `--execute` dispatches
  it as `Origin: OriginTemplate`, `TemplateID` set on the resulting
  `Swarm`).
- No new guardrail surface: a template launch is subject to every cap/
  denylist/confirm a normal `conduct`/`orchestrate` launch already is --
  a template is a saved SET OF ARGUMENTS, not a new execution path.

**Phase 3 -- the live Swift workspace.**

- Build Section 10 as specified: the Fleet -> Swarms tab, `AgentRunRow`
  reuse for per-worker rows, a document-rendered report body (reusing the
  `RunTimelineDoc`/`ReceiptsView` pattern), plain dispatch-subprocess
  buttons for every control in Section 6.
- `make live-snapshots` must drive the new tab + report pane before
  shipping (window-level structure -- a new overlay/tab -- per the
  live-snapshot doctrine: "a change to window-level structure... gets
  driven + eyeballed here before shipping").
- Honest caveat to carry into that lane: if the swarm list or report ever
  stops being short/bounded in practice (observed, not assumed), the
  list/report rendering decision in Section 10 should be re-measured, not
  left on the short-list exception by default.
