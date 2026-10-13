# Swarms workspace: record, templates, live controls, report

Design, 2026-10-13. Canonical: this file supersedes the first draft that
landed at the same path in `6c48f5dc`. Section 13 records where the two
drafts differed and why. Owner decisions the same day: "Build the full Swarms
workspace (record + templates + live view + report)"; prioritize swarm
CONTROL; Swarm and Fleet are distinct concepts on ONE integrated surface.
Development was approved to start once this design, its work breakdown and
the roadmap Mission landed.

## Causal chain

- **Trigger.** Bounded fan-out already exists (`conduct`, `orchestrate`,
  recipe fleet-broadcast, the runner pool, Missions 306/668/670/671), but the
  owner cannot see, steer or grade one launch *as a unit*.
- **Evidence (source, at `873e1fff`).**
  - `agents.AgentRun` (`internal/agents/runs.go`) has no grouping field. A
    fan-out writes N independent runs. Only `Kind`, a shared parent `PID` and
    nearby timestamps relate them.
  - `queue --timeline` (`cmd/commandem/queuetimeline.go`) groups "lanes" by
    `Kind`, so two conducts launched an hour apart share one lane.
  - `receipts.jsonl` is capped at 500 lines (`AppendReceipt`). A report
    rebuilt later from receipts would silently lose old workers.
  - Conduct's integrate synthesis goes only to stdout and the board
    (`conduct.go` `postSynthesisToBoard`). No durable record keeps it.
  - **Defect A.** Fleet workers built by `runAcrossProjects` set only
    `ShouldStop` in `autopilot.Hooks` (`orchestrate.go`, `hooks :=
    autopilot.Hooks{ShouldStop: shouldStop}`). A `steer --run <id>` aimed at
    a conduct/orchestrate worker is therefore staged, never delivered, and
    expires after 2h.
  - **Defect B.** `killShouldSignal` (`agentkill.go`) spares the shared
    parent PID only for `Kind` `conduct`/`orchestrate`. Recipe broadcast
    workers are `Kind` `recipe` and share the parent PID. A *targeted* kill of
    one recipe worker therefore SIGTERMs the whole fan-out.
  - The per-run budget cap (`autopilot.Config.MaxBudgetUSD`) is fixed at
    launch. No mechanism changes it mid-run.
  - Loadouts are app-side (Swift `WorkMode`); the Go core has no Loadout
    store.
- **Mechanism.** Without a launch identity, every per-launch question
  ("is it done, what did it cost, which branches passed, stop all of it") has
  to be reconstructed by heuristics. The heuristics are wrong as soon as two
  launches overlap, and two of the control paths are broken (A, B).
- **Change.** A durable Swarm record, stamped at every launch seam, becomes
  the unit the CLI, the app and the report read. Controls reuse the existing
  kill/steer/cap semantics. A1/B are fixed in the stamping unit because swarm
  controls depend on them.
- **Confidence.** Everything above is source-observed, not measured. Each
  build unit below names the red-before/green-after test that converts a
  claim into evidence.

## 1. Swarm vs Fleet

| | Fleet | Swarm |
|---|---|---|
| What | Standing capacity | A bounded, time-boxed job |
| Contains | Projects, execution surfaces (local + Outpost nodes), policy, accounts/Profiles, Loadouts, health, attention | One goal, a roster of worker runs launched together, a report |
| Lifetime | Indefinite | Launch to report (minutes to hours) |
| Owner of truth | Registry, `nodes.json`, policy, `agents.json` | `swarms/<id>.json` |

**A swarm runs ON the fleet.** The record *references* fleet entities by
their stable names (project name, surface/node name, account Profile name,
role, run id). It never copies their state. A worker's live phase is read from
its `AgentRun`. Project health is read from the registry. Node reachability is
read from `fleet`.

The one deliberate exception is the **worker outcome snapshot** (§2.4). It
holds data the swarm *produced*, not fleet state, and it exists because the
receipt log rolls over.

**One surface, single queues.** `queue`, attention and `inbox` stay single.
Swarm id is a *facet* (`queue --swarm`, `swarm_id` on run/inbox JSON), never
a second queue. In the app, Swarms is a peer tab inside the Fleet area. The
Fleet overview shows active swarms consuming capacity per surface.

**Why distinct.** A swarm ends. Capacity does not. Merging the two makes
either the fleet view transient (it would forget idle capacity) or the swarm
eternal (no verdict, no report). Keeping them distinct while rendering them on
one surface answers both "what can I run on?" and "how did that job go?"
without duplicating either.

**Doctrine held.** A swarm is user-invoked and one-shot. Nothing self-starts
a swarm: templates have no schedule, triggers/automations keep their closed
action set (they cannot launch a swarm), and there is no always-on swarm.

## 2. The Swarm record (`internal/swarm`)

### 2.1 Shape

```go
type Swarm struct {
    SchemaVersion int        `json:"schema_version"`      // 1
    ID            string     `json:"id"`                  // "sw-<unix>-<12hex>"
    Name          string     `json:"name,omitempty"`      // --name; else derived from goal
    Origin        Origin     `json:"origin"`              // vocab swarm_origins
    Goal          string     `json:"goal"`                // capped 4 KiB
    Template      *TemplateRef `json:"template,omitempty"` // name, version, revision
    PlanRevision  string     `json:"plan_revision"`       // sha256 of the launch roster
    Status        Status     `json:"status"`              // last DERIVED value (cache)
    Caps          Caps       `json:"caps"`                // per-worker turns/budget, fanout
    Verify        string     `json:"verify,omitempty"`    // swarm default gate
    Workers       []Worker   `json:"workers"`
    Launcher      *Proc      `json:"launcher,omitempty"`  // pid + lstart of the launching process
    StopRequested *time.Time `json:"stop_requested,omitempty"`
    Synthesis     string     `json:"synthesis,omitempty"` // capped 16 KiB
    Events        []Event    `json:"events,omitempty"`    // capped 500, oldest dropped
    DroppedEvents int        `json:"dropped_events,omitempty"`
    CreatedAt     time.Time  `json:"created_at"`
    EndedAt       *time.Time `json:"ended_at,omitempty"`
}

type Worker struct {
    ID      string      `json:"id"`       // "w1", "w2"... stable, never reused
    Project string      `json:"project"`  // registry name (reference)
    Surface string      `json:"surface"`  // "local" or a fleet node name (reference)
    Role    string      `json:"role,omitempty"`
    Agent   string      `json:"agent,omitempty"`
    Model   string      `json:"model,omitempty"`
    Effort  string      `json:"effort,omitempty"`
    Account string      `json:"account,omitempty"` // Profile name (reference)
    Loadout string      `json:"loadout,omitempty"` // provenance label only (§4)
    Task    string      `json:"task"`              // capped 8 KiB
    Verify  string      `json:"verify,omitempty"`
    State   WorkerState `json:"state"`              // pending | launched | removed
    RunID   string      `json:"run_id,omitempty"`   // link to AgentRun
    Branch  string      `json:"branch,omitempty"`
    Outcome *Outcome    `json:"outcome,omitempty"`  // snapshot at finish (§2.4)
    AddedAt time.Time   `json:"added_at"`
}
```

`Caps` = `{max_turns, max_budget_usd (per worker), fanout}`. `Event` =
`{at, kind (vocab swarm_events), worker, detail (<=280 chars), actor}`, where
actor is `owner`, `launcher` or `plugin:<name>`.

### 2.2 Vocabulary (`contract/vocab.json`, Go consts asserted)

- `swarm_statuses`: `launching`, `running`, `stopping`, `finished`,
  `stopped`, `abandoned`
- `swarm_verdicts`: `pass`, `partial`, `fail`, `incomplete`
- `swarm_worker_states`: `pending`, `launched`, `removed`
- `swarm_origins`: `conduct`, `orchestrate`, `broadcast`, `recipe`,
  `template`
- `swarm_events`: `created`, `worker_launched`, `worker_finished`,
  `worker_added`, `worker_removed`, `steered`, `worker_killed`,
  `stop_requested`, `caps_changed`, `synthesized`, `merge_landed`,
  `merge_conflict`, `merge_assist`

Status (lifecycle) and verdict (outcome) are separate axes on purpose. A
stopped swarm can still have a `partial` verdict.

### 2.3 Status is derived, not trusted

`swarm.Derive(rec, runPhase func(runID) (phase, ok), launcherAlive bool)` is a
pure function. The persisted `status` is only a cache that readers recompute:

1. `StopRequested` set: `stopping` if any launched worker's run is
   non-terminal, else `stopped`.
2. Any launched worker non-terminal, or pending workers with a live launcher:
   `running` (or `launching` while no worker has launched yet and the launcher
   is alive).
3. All launched workers terminal, with pending workers and a dead launcher:
   `abandoned`. Those workers can never start, which is the honest name for
   that state.
4. Otherwise `finished`.

A run missing from `agents.json` but carrying an `Outcome` snapshot counts as
terminal.

Verdict (`swarm.Verdict`): `incomplete` while status is launching, running or
stopping. Otherwise, a worker *passed* when its run is `done`, a completion
was ACCEPTED (stop reason `verified` when the worker declared a verify gate,
else `verified`/`sentinel`/`until`; a turn or budget cap is "done" in the
AgentRun phase but never a pass), `outcome.graded` is not `fail`, and
`vacuous_verify` is false. The verdict is
`pass` if every non-removed launched worker passed, `fail` if none did, else
`partial`. Ungraded passes (no check_command) are counted and shown as
"ungraded", never silently promoted.

### 2.4 Worker outcome snapshot

When a worker finishes (`finishFleetRun`), the launcher writes `Outcome
{phase, reason, err, cost_usd, turns, duration_s, in/out tokens, graded,
grade_detail, diff_stat, verify_fails, vacuous_verify, finished_at}` into the
record. The report prefers this snapshot and falls back to live run/receipt
joins while running. Mechanism: receipts roll over at 500 lines, so a
receipt-only report of a week-old swarm would be wrong.

### 2.5 Storage

- One file per swarm, `<support>/swarms/<id>.json`, with a per-file flock
  (`store.WithLock` on `<id>.json.lock`) and `store.WriteAtomic` (mode 0600).
  This is the `internal/steer` per-record pattern. A corrupt record
  quarantines *itself* (`store.QuarantineCorrupt`, then `ErrNotFound`), never
  the others, and `List` skips it with a log line.
- **Schema ceiling.** `Update` reloads under the lock and REFUSES to rewrite a
  file whose `schema_version` exceeds `swarm.CurrentSchemaVersion`. Reads
  tolerate a future version. This is the `internal/links` pattern.
- **Additive evolution only.** `AgentRun` and `Receipt` each gain
  `swarm_id,omitempty` and `swarm_worker,omitempty`. No schema bump: old
  binaries ignore the fields. Remote runs folded in from nodes carry the
  fields through the existing `/api/queue` JSON if the node binary is new
  enough.
- Bounds: goal 4 KiB, task 8 KiB, synthesis 16 KiB (truncated with a marker),
  events 500 (oldest dropped, counted), roster 256 workers. These are
  write-side caps. The app ports its own render caps (§9).
- Retention: none in v1 (records are a few KB). `swarm ls` shows the newest
  20 by default.

### 2.6 Stamping at EVERY launch seam

| Seam | Today | With swarms |
|---|---|---|
| `runAcrossProjects` (conduct, `orchestrate --goal`, recipe broadcast) | N runs, `Kind` only | One record, origin `conduct`/`broadcast`/`recipe`; every worker stamped; outcome snapshot; synthesis persisted (conduct) |
| `cmdOrchestrate` per-project `--task` fan-out | N runs | One record, origin `orchestrate` |
| `swarm run <template>` | n/a | Renders, then dispatches through `runAcrossProjects` with origin `template` |
| `--detach` | Child mints run ids; parent JSON has none | Parent mints the swarm id, creates the record (`launching`), forwards a hidden `--swarm-id <id>` ARG (not env: env would leak into worker agents and stamp nested invocations), and adds `swarm_id` to the detached JSON reply so the app can open the live page immediately |
| `enqueue --all/--group/--tag`, `saturate --stage`, runner batches, single autopilot/enqueue/handoff/assist/retry/issue/design | Independent runs | **Not swarms.** They are staging or single runs. The runner is a persistent drain, not a bounded job. Left unstamped deliberately. |
| `fleet.EnqueueRemote` (node) | Stages remotely; returns no run id | Out of v1 (§12); the `Surface` field is ready for it |

A single bare `autopilot` is a run, not a swarm.

## 3. CLI surface

```
commandem swarm [ls]                       # newest first; -n, --all, --json
commandem swarm show <swarm>               # record + derived status + live worker rows; --json
commandem swarm report <swarm>             # verdict report; --json, --md
commandem swarm stop <swarm>               # swarm-wide brake (promptless)
commandem kill --swarm <swarm>             # the same brake from the kill verb
commandem swarm kill <swarm> --worker W    # one worker (promptless)
commandem swarm steer <swarm> [--worker W] "<msg>"
commandem swarm budget <swarm> [--worker W] [--max-budget-usd X] [--max-turns N]
commandem swarm add <swarm> <project> "<task>" [--verify CMD]
commandem swarm remove <swarm> --worker W  # pending workers only
commandem swarm merge <swarm> [--worker W] [--execute] [--assist]
commandem swarm run <template> [--param k=v ...] [--execute] [--detach --yes]
commandem swarm template ls|show|save|rm|history [<name>] [--from <swarm>] [--file F] [--version N]
commandem evidence --swarm <swarm> [--output PATH]
commandem queue --swarm <swarm>            # facet, not a second queue
```

`<swarm>` resolves exact id, then unique id prefix, then unique name
(case-insensitive), the `resolveProject` ladder applied to swarms. Ambiguity
lists candidates and exits 1.

Justification against the conventions:

- **Positional sub-actions.** The conventions reserve these for managed
  nouns, and a swarm is a durable record noun like `workbench`, `policy`,
  `fleet`, `a2a` and `provider`, which all use `<noun> <action>`. Launching
  stays on the existing verbs (`conduct`, `orchestrate`, `recipe run`). These
  only gain `--name`, so the predictable-verb doctrine holds. Templates are
  the one new launch path, and they route into the same core.
- **Dry-run-first.** `swarm run` and `swarm merge` default to a preview, and
  `--execute` acts (spend / land). `stop`, `kill` and `remove` are promptless
  like `kill`, because a brake must never block and removing pending work
  only reduces spend. `budget` (raise), `add` and broadcast `steer` to
  multiple workers confirm once unless `--yes`. Lowering a budget never
  prompts.
- **`--json` contract.** Responses are objects with a named payload:
  `{"swarms":[...]}`, `{"swarm":{...}}`, `{"report":{...}}`. On error the
  command prints a `commandem:` stderr line, exits non-zero and leaves stdout
  clean.
- **Self-gate.** Inside an unattended agent run (`agentSelfGate`) and for
  plugin invocations (`pluginFleetGate`), `run --execute`, `merge --execute`,
  `add`, `budget` and `steer` are refused. A run can never raise its own
  budget or add work to its own swarm. `ls`/`show`/`report` stay allowed,
  and so do `stop`/`kill`: a plugin may stop work, like `kill`.
- **Flag registration.** All flags above are registered once by the CLI unit
  (S3). Later units add actions through an `init()`-populated
  `swarmActions` table in their own files, so `cobracmd.go` is edited once.

## 4. Templates (`internal/swarmtemplate`)

A template is a saved, parameterized swarm design. It is TOML so it can carry
comments and be hand-edited, like `settings.toml`.

```toml
name = "dep-audit"
description = "Audit dependencies across a group and fix one high finding each"
[params]
group   = { required = true, description = "project group to target" }
budget  = { default = "8" }
[caps]
max_turns = 30
max_budget_usd = "{{budget}}"
fanout = 4
verify = "go build ./... && go test ./..."
[targets]
group = "{{group}}"            # or projects = [...], tag = "..."
[task]
recipe = "audit-deps"          # rendered per project via internal/recipe
# or: text = "..." ; or decompose = true (conduct's LLM decompose, previewed)
[routing]
role = "worker"                # resolves through `roles`, Go-side
agent = "claude"; model = "sonnet"; effort = "medium"; account = "work"
loadout = "High Throughput"    # provenance label only
```

- **Built on recipes and roles.** `task.recipe` renders through the existing
  recipe engine with each project's context (the recipe broadcast `taskFor`
  seam). Routing resolves through Go-side `roles` and account Profiles.
  Loadouts live in the app, so the app *expands* a Loadout into explicit
  `role/agent/model/effort/account` when it saves a template, and records
  the Loadout name as provenance. The Go core never guesses a Loadout.
- **Versioning.** Saved under `<support>/swarm_templates/<name>/v<N>.toml`.
  `save` always writes v<N+1> and never overwrites (the plugin per-version
  immutability rule). `show --version N` and `history` list versions. Each
  version's revision is the sha256 of its bytes, and a launched swarm pins
  `{name, version, revision}`.
- **Parameters.** `{{name}}` is textual substitution only, with no model
  call. A missing required parameter, or an unknown `{{param}}` left after
  render, fails before any spend.
- **Save from a swarm.** `template save <name> --from <swarm>` captures the
  roster (projects, tasks, routing, caps, verify) unparameterized for the
  owner to edit.
- **Run.** `swarm run <name>` renders the plan and previews it (writes
  nothing). `--execute` confirms once, creates the record (origin `template`)
  and dispatches through `runAcrossProjects`, using the conduct `--assign`
  verbatim path when the task is not `decompose`. Every guardrail is
  inherited unchanged.

## 5. Live controls

All controls are user-invoked, bounded and disclosed. Each appends an
`Event` with its actor, and each reuses an existing brake.

| Control | Mechanism (reused) | Effect boundary |
|---|---|---|
| Worker kill | Same path as `kill --run <id>`: mark `Killed`, no SIGTERM for shared-PID workers (Defect B fixed: any `swarm_id`-stamped or recipe run is spared the signal) | Worker halts at its next turn boundary (`runHalted`) |
| Swarm stop | `kill --swarm <id>` (built in S2) sets `StopRequested`, so the launcher starts no pending worker, then marks every in-flight member Killed through the same targeted path as `--run`, with no SIGTERM to the shared launcher PID. `swarm stop` is its alias. Remote members are reported and need `kill --run <node>:<id>` until S11. | Status goes `stopping`, then `stopped`. The global `kill --all` stays the machine-wide brake. |
| Steer worker / all | `steer.Write` with a `RunID` per live worker. The fleet worker hook gains `Steer` (Defect A fixed). | Delivered on the worker's next turn, marked `[operator]`; expires in 2h like steer |
| Budget raise/lower | NEW per-run caps override (`<support>/caps/<run_id>.json`) polled by a new `autopilot.Hooks.Caps` at the loop top, the same boundary the budget check already uses. It also updates `Caps` for pending workers. | Next turn boundary. Lowering below spend stops the worker with reason `budget`. An in-flight turn can still overshoot, as today. |
| Add worker | Append a `pending` worker. The roster-driven launcher pulls it between launches, within `fanout`. | Only while the launcher is alive and the swarm is not stopping or terminal. Otherwise refused with the reason. |
| Remove worker | `pending` becomes `removed` | Refused for `launched` workers (use kill) |

No control lifts the denylist floor, touches policy, or changes a worker's
account mid-run. A budget raise is the only spend-increasing control, so it
confirms and is disclosed on stderr and in the events.

**Launcher becomes roster-driven.** `orchestrate.Run` gains an injectable
`Next()` source. Between launches it reloads the record and launches the next
`pending` worker unless `StopRequested` is set. The fanout bound, the
serialized worktree creation and the race-tested stop behavior are unchanged.

## 6. Merge assistance (`swarm merge`)

Never an auto-merge. A swarm finishing never lands anything. `swarm merge` is
a separate owner-typed (or owner-clicked, after a confirmation sheet)
command.

1. **Plan (default, dry-run).** Eligible workers have run `done`, a branch,
   `graded != fail` and are not vacuous. Order: graded pass before
   ungraded, then smallest diffstat first. Print the order, each branch's
   gate and what would happen.
2. **`--execute`** confirms once, listing every branch, then lands them **one
   at a time**:
   - Rebase the worker branch onto trunk in a throwaway worktree. The primary
     checkout is never touched until the fast-forward.
   - Run the worker's gate (its verify, else the project's check_command)
     on the rebased branch.
   - On a pass, fast-forward trunk in the primary checkout through the
     workbench `DecideLand` safety rules: refuse a dirty primary, abort and
     leave the branch untouched on conflict, never force. **Never push.**
3. **Conflict + `--assist`.** Commandem itself runs `git rebase` and stops at
   the conflict (`git rebase` stays on the agent hard floor). A bounded
   assist autopilot run (stamped `swarm_id`, kind `merge-assist`, default
   $3 / 15 turns) edits only the conflicted files to resolve the markers.
   Commandem verifies no markers remain, stages, continues the rebase and
   runs the gate. A pass lands as above. A fail or exhausted caps aborts the
   rebase and becomes a report item.
4. Every unresolved branch (conflict without assist, assist failure, gate
   failure after rebase) becomes a **report item** with the files and the
   reason. Events record `merge_landed`, `merge_conflict` and
   `merge_assist`.

Honest limit: a resolution that passes the gate can still be semantically
wrong. The gate is the floor, and the owner reviews the trunk diff.

## 7. The Report

`swarm.BuildReport(rec, runs, receipts) Report` is pure:

- **Header:** name, id, origin, template pin, goal, status, **verdict**, wall
  time, plan revision, stop/abandon notes.
- **Totals:** workers by state and outcome; total cost, turns, tokens and
  duration (summed, so the cost is an estimate on flat plans and labeled
  that way); passed/failed/killed/pending/removed/ungraded counts.
- **Per worker:** id, project, surface, role, agent/model@effort, account,
  task (280-char slice), gate (verify cmd + verify_fails), grade, reason,
  cost, turns, diffstat, branch, failure reason, run id.
- **Items:** what needs the owner, such as a failed gate, a vacuous verify,
  an unresolved merge, an abandoned pending worker or a budget stop.
- **Synthesis:** conduct's integrate output when present, folded.
- **Events tail:** the last 50 events.
- **Formats:** text, `--md` (paste-ready) and `--json`. Export with
  `evidence --swarm <id>`, an atomic 0600 bundle of
  `{swarm, report, workers: [per-run evidence bundles]}` reusing the run
  evidence builder.

## 8. Fleet integration

- `queue --swarm <id>` filters. `queue --json` runs carry `swarm_id`
  automatically.
- `queue --timeline` (bare) groups lanes by swarm when stamped, falling back
  to `Kind` for unstamped history.
- `inbox` items gain an additive `swarm_id`, plus `inbox --swarm`.
- `fleet` shows an "Active swarms" section: per surface, executing workers
  per swarm. The capacity view reads stamped runs and never the swarm files'
  copies.
- The web `/api/swarms` and `/api/swarm` endpoints are read-only and
  token-gated. Stop rides the existing `--allow-dispatch` gate. There is also
  an MCP read tool `commandem_swarms` and a `commandem://swarms` resource.
  Neither the web nor MCP surface can launch a swarm (the read-only/dispatch
  boundary).

## 9. The app: Fleet area with a Swarms tab

The app has no Fleet area today. "Fleet" is a Home widget plus Monitor's
`runs`/`fleet` scopes. The first Swift unit adds a **Fleet** workspace with
two peer tabs. **Overview** hosts the existing fleet views (nodes, capacity)
plus an "active swarms" strip. **Swarms** holds the list, the live page and
the report. No business logic lives Swift-side: every view polls
`commandem swarm ... --json` in a `.task` loop, assigns only on change, and
stops polling once the swarm is terminal.

**Render doctrine.** Each scrolled region is ONE document (`NSTextView` /
`Text(AttributedString)`), never a `ForEach` of composed rows. The only
SwiftUI controls are a fixed, small control bar above the document.

### Affordance ledger (written before any Swift)

| Surface | Stays as SwiftUI | Moves to link runs in the document | Lost (accepted) |
|---|---|---|---|
| Swarm list | Filter field, "New from template" button | Swarm name opens the live/report page; status/verdict as colored text | Per-row hover highlight, row context menu (actions live on the page), keyboard row selection (Cmd-F filter and links instead) |
| Live page | Control bar: Stop swarm, Steer all..., Budget..., Add worker..., Export | Per worker: [steer] [kill] [budget] [remove] (pending only), [timeline] (opens `RunTimelineDoc`), [receipt]; worker id anchors | Inline editing of a worker's task; drag-reorder of pending workers (order is launch order); per-lane sparkline |
| Report | Control bar: Merge... (preview sheet, then confirm sheet), Export evidence, Save as template | [diff] (opens the project's Diff pane on the branch), [receipt], [evidence], item links jump to their worker | Sortable table columns (the report is a document; sorting is `--json` territory) |
| Templates | Editor (`CommandemSourceEditor`, TOML), Run (param form, then preview, then confirm) | Version history links | Visual roster builder (deferred) |

**Content caps ported into the document builders:** task 280-char slice,
activity line 200 chars, synthesis folded at chat's `contentFoldThreshold`
(6000) with an expand link, events tail 50, at most 256 worker blocks. A read
cap is not a render cap.

Each new document builder gets a probe test (the `RoadmapDocProbeTests`
pattern). The live page ships only after `make soak` passes with a running
fixture swarm (the soak harness's own throwaway support dir), and window-level
changes are eyeballed in `make live-snapshots`.

## 10. Honest limits

- **Not a new security boundary.** Workers inherit the existing floor, its
  per-agent asymmetries and its documented best-effort wrapper leaks.
- **Turn-boundary controls.** Steer, kill, budget and stop take effect at the
  next turn boundary. An in-flight turn completes and can overshoot a lowered
  budget.
- **No swarm-wide total budget enforcement in v1.** Caps are per worker. The
  report shows the total, and a total cap is a follow-up.
- **Add needs a live launcher.** Add and pending-worker launch depend on the
  launching process being alive. Stop and kill do not.
- **Local-model workers cannot deliver yet.** Unattended `local` turns are
  chat-only, so a free ollama swarm runs but cannot write files (measured by
  S17's live run). S18 closes it. codex/gemini workers execute under their
  native sandboxes today.
- **Local surface only in v1.** Node workers need `EnqueueRemote` to return a
  run id (a node API change). The `Surface` field and additive JSON are
  ready.
- **Loadouts are app-resolved.** Templates store explicit routing, and the
  Loadout name is provenance.
- **Merge assist resolves textual conflicts only.** The gate is the floor,
  and the owner still reviews.
- **Reports are estimates.** Cost on a flat-rate plan is list-price
  estimated, as in `tokens`/`cost`.
- **Unstamped history stays ungrouped.** Runs launched before this ships are
  not retro-grouped. The timeline falls back to `Kind`.

## 11. Work breakdown

Ownership is **disjoint within a phase**. A later phase may edit a file an
earlier phase owned, after that unit has landed. `cobracmd.go` is edited only
by S2 (`--name`/`--swarm-id` on the launch verbs) and S3 (the whole `swarm`
verb, all of its flags, and `queue`/`inbox --swarm`). The machine-readable
dispatch specs are in the roadmap Mission's tasks. Every test below must be
**red before** the unit (missing symbol, wrong value or failing assertion)
and **green after**. Run targeted packages only, with `nice`.

Owner types:

- `codex`: Go units with crisp specs. They need no `commandem` verbs and no
  loopback.
- `claude`: Swift, judgment-heavy work, `httptest`/loopback tests and e2e.

### Phase 1: core (critical path, sequential)

**S1. Record + store + vocab + run/receipt fields.** Owner: claude
(swarm-lead).

- Files: `internal/swarm/{swarm.go,store.go,derive.go}` + tests,
  `contract/vocab.json`, `cmd/commandem/contract_test.go`,
  `internal/agents/runs.go` (2 fields), `internal/agents/receipt.go`
  (2 fields), `internal/agents/swarmfields_test.go`.
- Tests:
  - `TestStoreCreateLoadRoundTrip`
  - `TestStoreCreateRefusesDuplicateID`
  - `TestStoreUpdateRefusesNewerSchema`
  - `TestStoreQuarantinesCorruptRecord`
  - `TestStoreUpdateSerializesConcurrentWriters`
  - `TestResolveByIDPrefixAndName`
  - `TestDeriveStatus` (table over all 6 statuses)
  - `TestVerdict` (table)
  - `TestAddRemoveWorkerRules`
  - `TestRecordBoundsTruncate`
  - `TestNewIDShape`
  - `TestSwarmVocabMatchesContract`
  - `TestAgentRunSwarmFieldsAreAdditive`
- Depends on: none.

**S2. Stamp every launch seam, plus Defects A/B.** Owner: claude
(swarm-lead).

- Files: `cmd/commandem/swarmlaunch.go` (new: begin/record-launch/finish/
  synthesis, roster), `cmd/commandem/swarmhooks.go` (new: `fleetWorkerHooks`
  incl. Steer), `orchestrate.go`, `conduct.go`, `recipe.go`, `detach.go`,
  `detach_unix.go`, `agentkill.go` (Defect B + the `kill --swarm`
  selector), `cobracmd.go` (`--name`, hidden `--swarm-id`, `kill --swarm`)
  + tests.
- Tests:
  - `TestKillShouldSignalSparesSharedPIDWorkers` (recipe + stamped; red today)
  - `TestKillSwarmSelectorTargetsMembersOnly`
  - `TestFleetWorkerHooksDeliverRunSteer` (red today)
  - `TestRegisterFleetRunStampsSwarm`
  - `TestBeginSwarmRecordsRosterAndPlanRevision`
  - `TestFinishFleetRunSnapshotsOutcome`
  - `TestDetachForwardsSwarmIDArgNotEnv`
  - `TestDetachJSONIncludesSwarmID`
  - `TestConductPersistsSynthesis`
- Depends on: S1.

**S17. Swarm smoke harness (the acceptance gate for every later unit).**
Owner: claude. Owner request 2026-10-13: "test the swarm with very simple
tasks".

- A throwaway scratch project: a temp git repo with `commandem.toml`,
  registered under an isolated `COMMANDEM_HOME`, never a real repo.
- A swarm of 5 workers, each told "write the answer to 17*23 into
  answer.txt and commit". The per-worker gate asserts the DELIVERABLE
  (`grep -qx 391 answer.txt`), never "the repo builds".
- **Controls**, required by the validate-before-scaling directive, because a
  harness that can only say PASS validates nothing:
  - (a) one worker's gate expects a WRONG answer and must come out failed;
  - (b) one worker stopped mid-run must come out killed, with the others
    unaffected;
  - (c) the report totals must equal the sum of the worker receipts.
- **Two modes:**
  - **Hermetic** (`test/e2e`, in `go test`, no tokens): the real binary,
    with a fake agent pinned via `COMMANDEM_CLAUDE_BIN` that does the
    arithmetic task and emits stream-json.
  - **Live** (opt-in, never in `go test`): a free real run on the local
    ollama model (`--agent local`). Fan-out workers are already
    agent-agnostic at the spawn seam (`roleWorkerTurn` routes non-claude
    agents through `agents.UnattendedTurnWithAccount`), so no prerequisite
    unit is needed. Claude haiku on the API-credits profile is optional
    once that profile lands.
- Files: `test/e2e/swarm_smoke_test.go`, `test/e2e/testdata/fake-agent`
  (or an in-test generated script), `scripts/swarm-smoke-live.sh`.
- Output: the swarm record and report for the run, showing the verdict,
  per-worker gate and grade, totals, and the three controls behaving as
  specified.
- Until S3 lands, the harness asserts on the swarm record and receipts
  directly. After S3 it asserts on `swarm report --json`, and each
  subsequent unit must keep it green.
- Depends on: S2. Every unit from S3 on lists S17 green as part of its
  acceptance.
- **Result (2026-10-13).** The hermetic harness passes: status finished,
  verdict partial, w1-w3 `verified` in 1 turn, w4 rejected for all 6 turns,
  w5 killed after 1 turn, and totals equal the receipts. It goes red with a
  vacuous `--verify true`. It also found a verdict hole, fixed in
  `swarm.WorkerPassed`: a run that hit its turn cap is "done" in the
  AgentRun phase, so without a check_command a gate-rejected worker would
  have counted as a pass. The live local run (`scripts/swarm-smoke-live.sh`,
  qwen3:8b, 2 workers) ran, but **no worker could deliver**: unattended
  `local` turns are chat-only, so nothing wrote `answer.txt` and no branch
  was produced. That is S18.

**S18. Unattended tool execution for the `local` agent (prerequisite for a
free live swarm).** Owner: claude, because it is a security-relevant design.

- **Evidence.** `internal/agents/localagent.go` ("Unwatched and plan turns
  remain chat-only") and `localchat.RunTurn` (unwatched callers advertise no
  tools). The S17 live run produced no file and no branch.
- **Recommended default.** Reuse the phase-413 `localtools` executor (where
  Commandem, not the model, executes every call) for unattended turns:
  - read, search, exact-edit and write, confined to the worker's
    run directory;
  - NO shell;
  - ask-tier folds to deny (no human is watching);
  - disclosed at spawn, the way codex's `workspace-write` is.
- **Owner decisions required.**
  1. Whether unattended local workers may run shell commands at all, or only
     an allowlisted gate command. The recommendation is no shell in v1.
  2. A confined `write_file` tool. The existing `edit_file` requires a
     non-empty `old_text` (`prepareLocalOperation` in `localtools.go`), so
     today the local agent cannot create a file even in a watched chat.
     Delivering `answer.txt` needs a new tool schema sent to the model,
     confined to the run directory and size-capped. This also changes
     watched chats, which is why it is the owner's call.
- Files: `internal/agents/localagent.go`, `internal/localchat/*`,
  `internal/agents/localtools*.go` + tests.
- Tests:
  - `TestUnattendedLocalTurnWritesConfinedFile`
  - `TestUnattendedLocalTurnRefusesPathEscape`
  - `TestUnattendedLocalTurnHasNoShell`
  - the S17 live script turns w1 to PASS on qwen3:8b
- Depends on: none (parallel with S3+).

### Phase 2: Go surfaces (parallel after S2)

**S3. `swarm` verb: ls/show/report + the action table + all flags.**
Owner: codex.

- Files: `cmd/commandem/swarm.go`, `cmd/commandem/swarm_test.go`,
  `internal/swarm/report.go`, `internal/swarm/report_test.go`, `cobracmd.go`
  (the `swarm` verb + category `agent` + `queue --swarm` + `inbox --swarm`
  flags), CLAUDE.md (Verb index line only).
- Tests:
  - `TestSwarmVerbRegistersAllFlags`
  - `TestSwarmLsJSONObjectNewestFirst`
  - `TestSwarmShowJSONDerivesStatus`
  - `TestSwarmReportVerdictAndTotals`
  - `TestSwarmReportPrefersOutcomeSnapshot`
  - `TestSwarmReportMarkdown`
  - `TestSwarmUnknownRefExits1CleanStdout`
  - `TestSwarmActionsTableExtensible`
  - existing `TestEveryVerbDocumented` and `TestFlagNamingConventions` stay
    green
- Depends on: S1, S2.

**S4. Facets: queue/timeline/inbox/fleet.** Owner: codex.

- Files: `cmd/commandem/{agentq.go,queuetimeline.go,inbox.go,fleet.go}` +
  their tests.
- Tests:
  - `TestQueueFilterBySwarm`
  - `TestTimelineGroupsLanesBySwarmThenKind`
  - `TestInboxItemsCarrySwarmID`
  - `TestFleetActiveSwarmsBySurface` (pure over runs)
- Depends on: S3 (flags).

**S5. Per-run caps override + `Hooks.Caps`.** Owner: codex.

- Files: `internal/agents/capsoverride.go`(+test),
  `internal/autopilot/autopilot.go`(+test), `cmd/commandem/autopilot.go`
  (wire), `cmd/commandem/swarmhooks.go` (wire).
- Tests:
  - `TestCapsOverrideRoundTripAndValidation`
  - `TestLoopHonorsRaisedBudget`
  - `TestLoopHonorsLoweredBudgetAtBoundary`
  - `TestLoopHonorsLoweredTurns`
  - `TestFleetWorkerHooksReadCapsOverride`
- Depends on: S2.

**S6. Roster-driven launcher.** Owner: codex.

- Files: `internal/orchestrate/orchestrate.go`(+test),
  `cmd/commandem/swarmlaunch.go`.
- Tests:
  - `TestRunPullsAddedWorker`
  - `TestRunSkipsRemovedWorker`
  - `TestRunStopsLaunchingOnSwarmStop`
  - existing orchestrate race tests stay green under `-race`
- Depends on: S2.

**S8. Templates.** Owner: codex.

- Files: `internal/swarmtemplate/*`(+tests),
  `cmd/commandem/swarm_template.go`(+test).
- Tests:
  - `TestTemplateParse`
  - `TestTemplateSaveNeverOverwrites`
  - `TestTemplateRenderParams`
  - `TestTemplateRejectsUnresolvedPlaceholder`
  - `TestTemplateRecipeRendersPerProject`
  - `TestTemplateSaveFromSwarm`
  - `TestSwarmRunDryRunWritesNothing`
  - `TestSwarmRunPinsTemplateRevision`
- Depends on: S3.

**S9. Evidence export.** Owner: codex.

- Files: `cmd/commandem/evidence.go`(+test).
- Tests: `TestEvidenceSwarmBundle` (swarm + report + per-worker bundles;
  0600; atomic).
- Depends on: S3.

### Phase 3: controls, merge, servers, e2e (after phase 2 deps)

**S7. Control actions.** Owner: codex.

- Files: `cmd/commandem/swarm_control.go`(+test).
- Tests:
  - `TestSwarmStopKillsMembersWithoutSignal`
  - `TestSwarmStopIsPromptless`
  - `TestSwarmKillTargetsOneRun`
  - `TestSwarmSteerWritesRunScopedNotes`
  - `TestSwarmBudgetRaiseRequiresYesNonInteractive`
  - `TestSwarmBudgetWritesOverridesAndEvent`
  - `TestSwarmAddRefusedWhenLauncherDeadOrTerminal`
  - `TestSwarmRemoveRefusesLaunched`
  - `TestSwarmControlsSelfGated`
- Depends on: S3, S5, S6.

**S10. Merge assistance.** Owner: claude.

- Files: `internal/swarmmerge/*`(+tests, real temp git repos),
  `cmd/commandem/swarm_merge.go`(+test).
- Tests:
  - `TestMergePlanOrdersAndFilters`
  - `TestMergeLandsCleanBranchesOneAtATime`
  - `TestMergeRefusesDirtyPrimary`
  - `TestMergeConflictBecomesReportItem`
  - `TestMergeAssistResolvesMarkersThenGates` (fake assist)
  - `TestMergeNeverPushes`
  - `TestMergeSelfGated`
- Depends on: S3, S7.

**S11. Web + MCP read surfaces.** Owner: claude.

- Files: `cmd/commandem/web_swarms.go`(+test), `web.go` (routes, and
  `swarm_id`/`swarm_worker` on `/api/queue` rows), `internal/fleet/fleet.go`
  (`RemoteRun` fields), `internal/execsurface/node.go` (copy them), `mcp.go`
  (tool + resource).
- Tests:
  - `TestWebSwarmsTokenGated`
  - `TestWebSwarmStopNeedsAllowDispatch`
  - `TestMCPSwarmsToolReadOnly`
  - `TestNodeRunsCarrySwarmID` (`NodeSurface.Runs` copies fields one by
    one from a reduced `/api/queue` row, so without this a remote worker
    silently loses its swarm)
- Depends on: S3, S7.
- Shipped (first slice): node runs carry `swarm_id`/`swarm_worker` (the id
  kept only when it has the swarm-id shape, since a node payload is
  untrusted); `/api/queue` and the MCP `commandem_queue` tool carry them for
  local and node runs (`TestWebQueueCarriesSwarmID`,
  `TestMCPQueueCarriesSwarmID`); and the read-only MCP `commandem_swarms`
  tool lists swarms or summarizes one report, bounded, redacted and labelled
  as data (`TestMCPSwarmsToolReadOnly`). Still open: `/api/swarms`,
  `/api/swarm`, web stop, and the `commandem://swarms` resource.

**S12. e2e.** Owner: claude.

- Files: `test/e2e/swarm_test.go`.
- Tests: ls/show/report on a seeded record; template save/run dry-run;
  stop on a fake run; exit-code contracts.
- Depends on: S3, S7, S8.

### Phase 4: app (serialized Swift slot; claude)

- **S13. Fleet area + Swarms tab + list doc.** Files: `FleetArea.swift`,
  `SwarmsModel.swift`, `SwarmListDoc.swift`, `ProductLanguage.swift`
  (`.fleet`), `WireVocab.swift` (+ Swift vocab tests), the navigation hook,
  a snapshot case. Tests: `WireVocabTests` swarm sets, `SwarmListDocTests`
  probe. Depends on: S3.
- **S14. Live page + controls.** Files: `SwarmLiveDoc.swift`,
  `SwarmLiveView.swift`. Tests: doc probe, soak with a fixture swarm.
  Depends on: S7, S13.
- **S15. Report page + merge/export sheets.** Files: `SwarmReportDoc.swift`,
  `SwarmReportView.swift`. Tests: doc probe, live-snapshot state.
  Depends on: S9, S10, S13.
- **S16. Templates UI** (editor, param form, Loadout expansion on save).
  Files: `SwarmTemplatesView.swift`. Depends on: S8, S13.

## 12. Deferred (named, not silently dropped)

- Remote node workers (needs a node API change to return a run id).
- Swarm-wide total budget enforcement.
- Visual roster builder.
- A swarm-finished activity-feed event.
- Retention and pruning of old swarm records.

## 13. Reconciliation with the `6c48f5dc` draft

A second draft landed at this path (`6c48f5dc`, 566 lines) while this one was
being landed. The two converge on the fundamentals: Swarm vs Fleet as
distinct concepts on one surface; an additive `swarm_id` facet on `AgentRun`
with no schema bump; the record created after confirmation and never on a
dry-run; `swarm ls/show/report/stop`; and an affordance ledger before any
Swift. The table below records each difference and why this draft is the one
built. The full prior text remains in git history (`git show
6c48f5dc:docs/design-swarms-workspace.md`).

| Topic | `6c48f5dc` | Canonical (this doc) | Why |
|---|---|---|---|
| Swarm-wide stop | `kill --swarm <id>` selector; `swarm stop` an alias | **Adopted** (`kill --swarm` in S2), and `swarm stop` also sets `StopRequested` | One brake path, as that draft argued. The launcher also needs the flag, or it keeps launching pending workers after the members are killed. |
| Node-hosted workers | Ride `AgentRun.Node` and namespaced ids; `NodeSurface` must copy the field | **Adopted** as S11's `TestNodeRunsCarrySwarmID` | `NodeSurface.Runs` copies fields from a reduced row, so the field is lost without explicit plumbing. |
| Storage | One `swarms.json` | One file per swarm | A corrupt record quarantines only itself. Controls on one swarm never contend with another's launcher. This is the `internal/steer` precedent. |
| Report source | Derived entirely from runs + receipts | Worker outcome snapshot preferred, live join as a fallback | `receipts.jsonl` is capped at 500 lines, so a receipts-only report of an older swarm silently loses workers. |
| Budget raise/lower | Deferred for executing workers; only queued runs editable | Per-run caps override polled at the loop-top boundary the budget check already uses (S5) | Owner priority is control. The boundary already exists (`autopilot.go` budget check), so this is a small, testable hook, not a loop rewrite. |
| Per-worker steer | `steer --run` unchanged | Fixed first (Defect A, S2) | Fleet workers never received the Steer hook, so a per-worker steer was staged and silently expired. |
| Targeted kill of a recipe worker | Not addressed | Fixed (Defect B, S2) | `killShouldSignal` spares the shared PID only for conduct/orchestrate, so killing one recipe worker took down the whole fan-out. |
| `swarm ls --project <p>` | Proposed | Not adopted | The CLI conventions make project scoping a positional `<pattern>`, never `--project` (enforced by `TestFlagNamingConventions`). |
| Status vocabulary | Includes `killed`; status set at `Finish` | Derived status (`launching`...`abandoned`) plus a separate verdict axis | A crashed launcher never calls `Finish`. Deriving from member runs keeps the status honest after a crash, and `abandoned` names pending workers that can no longer start. |
| Templates, merge, add/remove workers | Phase 2/3 specs, `swarm launch <template>` | Specified and broken into units S6-S10, `swarm run <template>` | The owner asked for the full workspace and for control first. `run` matches `recipe run`. |
