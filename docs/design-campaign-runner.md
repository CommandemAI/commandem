# Campaign runner: durable, quota-aware parallel execution of an ordered Mission plan

Design, 2026-10-14. Mission 850 (group 2, "Superior on every surface (2026-10-14
plan)"). Owner framing, same day, relayed by the coordinator: *"that's what i
had in mind for like the weekly planner."* So this design is the EXECUTION
half of a weekly planner, not a standalone batch runner: a planner proposes
the week's work from roadmap order, priorities, dependencies, the inbox, and
each account's remaining weekly and 5-hour quota; the campaign runner carries
that plan out with many parallel agents across however many 5-hour usage
windows it takes, then reports at the end of the week.

## Causal chain

- **Trigger.** The owner watched the 2026-10-14 coordinator session run group 1
  of this same plan (`"$HOME/Library/Application Support/commandem/orchestration/plan.md"`,
  `/tmp/cm-orch/g1-preamble.md`) entirely BY HAND: ~14 parallel lanes tracked in
  a loose markdown file, a hand-written per-lane status table, manual relaunch
  after every 5-hour reset, manual "stacked integration" (rebase a batch, run
  ONE full suite, apply a single-rerun rule for flaky leaves, land with
  `--rm`), and a manual handoff note when Codex24's weekly quota ran low. The
  owner's reaction was not "build a fancier swarm" -- it was "that's the
  weekly planner I wanted."
- **Evidence, source-observed in this session:**
  - `plan.md` is a bare file under the support dir's `orchestration/` folder,
    not a commandem-owned schema. It is the SOLE durable record of 14 lanes'
    workbench names, scopes, and status; nothing in `agents.json`, `swarms/`,
    or the roadmap groups them as one job. A coordinator restart has no
    machine-readable way to resume -- only re-reading prose.
  - In-session subagents (the coordinator's own sub-dispatches) are invisible
    to `commandem queue` and produce no receipts; only commandem-native runs
    (swarm workers, `enqueue`d tasks) do.
  - `g1-preamble.md` HARD RULE 7 names a resource a scheduler must respect
    today only by convention: Swift/iOS builds share ONE native slot,
    enforced by a hand-run `pgrep -fl 'swift-build|swift-test|xcodebuild'`
    before every build. HARD RULE 8 names a second ad hoc resource gate:
    `sysctl -n vm.loadavg` checked by hand before a heavy build.
  - `plan.md`'s "Coordinator landing notes" section is a hand-maintained
    integration log: which lanes are `[ready]`, which conflict with which
    other lane's files, what to record on which roadmap Mission "AT LANDING",
    and one explicit quota-exhaustion handoff ("Codex24 weekly quota may run
    out soon... Asked for a handoff at orchestration/codex24-handoff.md").
    Every one of those facts is exactly the kind of state `internal/swarm`,
    `internal/workbench`, and `internal/roadmap` already model durably for a
    SINGLE swarm or a single Mission -- there is no durable record that spans
    a whole ordered, multi-session PLAN of them.
  - `commandem week` already joins the read-only view a planner needs (inbox,
    roadmap now/next candidates, provider usage, a weekly commitment/
    carryover/review ledger keyed by ISO week and Mission ref) but stages
    nothing and runs nothing.
  - `commandem saturate` already turns unused weekly Claude headroom into a
    reviewable, zero-LLM-cost batch of now/next Mission tasks and can
    `--stage` them as plan-only `AgentRun`s -- but it is single-account,
    single-pass, and has no notion of ordered groups, dependencies, or
    resuming after a reset.
  - `commandem swarm` (Mission 772, S1/S2/S3/S4/S5/S6/S7/S9 shipped, S8/S10/
    S11/S12/S13-16 open) already gives one bounded, time-boxed fan-out a
    durable record, derived status, live controls, and a report -- but it is
    explicitly ONE launch to ONE report, and its own design document states
    the doctrine it must not cross: "a swarm is user-invoked and one-shot...
    nothing self-starts a swarm." A sequence of swarms spanning days, each
    started without a fresh human command, is new ground that swarm's own
    design deliberately did not claim.
  - `runAcrossProjects` (the shared core under `conduct`/`orchestrate --goal`/
    recipe broadcast) already resolves PER-PROJECT quota-exhaustion policy
    (`internal/limitpolicy`) and already waits across a provider reset
    (`withQuotaWait`) or fails over to a declared fallback account/model/
    agent (`withDeclaredFailover`/`withOrderedFailover`) INSIDE one run. What
    does not exist is a layer that decides, BEFORE spending anything, whether
    an entire GROUP of lanes should start now, given the quota every account
    in that group actually has left.
  - `internal/workbench` already gives a durable, registered, restart-
    surviving worktree per agent, with `land --rm` as the exact verb the
    owner's standing directive in CLAUDE.md names for "a workbench created
    for a single task." The 2026-10-13 incident it recorded (203 idle
    per-task workbenches, 453 GB) is precisely the failure mode an automated
    multi-day campaign would reproduce at a larger scale if nothing lands and
    removes a lane's workbench on its own.
- **Mechanism.** Every PRIMITIVE this feature needs already exists and is
  battle-tested: durable per-record stores with schema ceilings
  (`internal/swarm`, `internal/steer`), bounded dependency-ordered fan-out
  (`orchestrate.Run`'s roster-driven launcher), per-lane quota wait/failover
  (`limitpolicy` + `runAcrossProjects`), durable restart-surviving lanes
  (`internal/workbench`), a crash-safe unattended drain loop with a kill
  switch (`commandem runner`), a zero-spend task-sizing heuristic
  (`saturate`), a weekly read model (`week`), and a cross-project dependency
  graph with cycle detection already living ON the roadmap Mission
  (`Mission.DependsOn` + `roadmap.BoardData`'s `DependencyIssues`). What is
  missing is the layer ABOVE all of them: a durable, ordered, multi-group
  PLAN that a planner proposes, a scheduler drains across quota resets and
  coordinator restarts by composing the existing dispatch primitives (never
  reimplementing their quota/guardrail logic), and an integrator that
  mechanizes the stacked-batch process the coordinator ran by hand on
  2026-10-14.
- **Change.** `internal/campaign` (the durable plan, layered over `swarm` the
  way `swarm` is layered over `AgentRun`), a weekly-planner proposal step
  (`commandem week plan`), a scheduler folded into the existing `commandem
  runner` tick (no second daemon), and an integrator
  (`internal/campaignintegrate`) that formalizes stacked rebase + one full
  suite + single-rerun + `land --rm` + roadmap recording.
- **Confidence.** Source-observed design over code read in this session; no
  code has shipped yet. Each phase in the work breakdown (section 12) names a
  red-before/green-after acceptance test per the project's own
  validate-before-scaling directive, and section 13 states the honest limits
  rather than a guarantee.

## 1. Scope: what's genuinely new vs. what composes existing primitives

A table first, because the biggest risk in this design is re-implementing
something `internal/limitpolicy` or `internal/swarm` already does correctly.

| Need (from Mission 850's acceptance scope) | Existing primitive | What the campaign runner adds |
|---|---|---|
| An ordered list of groups of Missions with dependencies | `Mission.DependsOn` (cross-project refs, already cycle-checked by `roadmap.BoardData`) | A durable GROUP/LANE structure that REFERENCES Mission refs (never copies roadmap state) and adds structural (group-order) dependency, validated against content (`DependsOn`) dependency |
| Each lane runs as a real queued run in its own durable workbench, with receipts, caps, kill, the guardrail floor | `runAcrossProjects` (isolation, denylist floor, receipts, kill-switch polling), `internal/workbench` (durable, restart-surviving, `land --rm`) | An injectable worktree-provisioning seam so `runAcrossProjects` can use a DURABLE workbench instead of its default throwaway `internal/worktree` worktree, for campaign lanes only |
| Quota-aware scheduling: pause per account at its limit, resume after reset, reroute when exhausted, never silently overspend | `internal/limitpolicy` (`wait`/`failover`/`queue`/`stop`, frozen at authorization), `agents.LatestWindow`/`RunnerShouldPause` (claude), `ReadCodexQuota` (codex), `GeminiQuotaObservation` (gemini), `withQuotaWait`/`withDeclaredFailover` (in-turn reactive) | A GROUP-START gate: before spending anything on group N, project the per-account headroom every lane in that group needs and decide start-now / hold / reroute-to-another-account. This is PROACTIVE (whether to begin); the existing machinery stays the REACTIVE layer (what happens when a turn gets refused mid-run) |
| An integrator: stack finished lanes, one full suite per batch, single-rerun rule, refuses load attribution without evidence, lands with `--rm`, records roadmap progress | `workbench.DecideLand`/`DecideRemove` (pure safety rules), the (unbuilt) `swarm merge` design (rebase-one-at-a-time-with-its-own-gate) | A STACKED variant: rebase several lanes onto one scratch integration worktree, run the project's full suite ONCE over the stack, single-rerun only the failed leaves, then land each passing lane and run `workbench land --rm` per lane |
| Next group opens only when its dependencies land | `orchestrate.Run`'s dependency-free bounded fan-out (within a group) | The GROUP sequencing itself: group N+1 never dispatches until group N's integrator step reaches a terminal, reviewed state |
| Dry-run-first plan preview and confirm-once like conduct | `conduct`'s dry-run/`--execute` pattern, `swarm run <template>`'s preview/`--execute` | The SAME pattern one level up: `week plan` previews, `campaign start --execute` is the one authorization event |
| Owner decisions surface as tappable inbox items | `inboxItem` (`Kind`/`Ref`/`Action`/`Urgency`, already carries `SwarmID`) | A `campaign` kind + `CampaignID` field (additive), and campaign-level items (budget near cap, an unresolved integration conflict, a group waiting on quota longer than expected) |
| Builds on swarm; `swarm run` is its unbuilt piece | `internal/swarm` (S1-S7, S9 shipped) | Each GROUP, when dispatched, is literally one swarm (reuses the record, controls, and report verbatim; adds nothing to swarm's own schema except one new `Origin` value) |

The rest of this document designs the right-hand column only. Anywhere this
design would duplicate a left-hand-column behavior, that is a bug in the
design, not a feature.

## 2. Campaign vs. Swarm vs. Fleet (extending swarm's own framing one level up)

`docs/design-swarms-workspace.md` section 1 drew the Swarm/Fleet line: a
swarm is a bounded, time-boxed job; the fleet is standing capacity. A campaign
sits strictly ABOVE swarm on the same axis:

| | Fleet | Swarm | Campaign |
|---|---|---|---|
| What | Standing capacity | One goal, a roster launched together, a report | An ORDERED PLAN of groups, each group a swarm, spanning however many quota windows it takes |
| Contains | Projects, surfaces, policy, accounts, health | Workers (AgentRuns) | Groups (swarms), referenced by id |
| Lifetime | Indefinite | Launch to report (minutes to hours) | Authorization to final report (hours to days, across multiple 5-hour/weekly resets) |
| Owner of truth | Registry, `nodes.json`, policy, `agents.json` | `swarms/<id>.json` | `campaigns/<id>.json` |

**A campaign never duplicates swarm state**, exactly the referencing
discipline swarm already holds toward fleet entities: a campaign's group
holds only `{swarm_id}` once dispatched (plus the group's OWN plan: which
Missions, which lanes, what budget it was authorized for). Status, verdict,
and the per-worker report are always read live through `swarm.Derive`/
`swarm.BuildReport` on that id -- a campaign-level "Derive" composes group
statuses, it never recomputes what swarm already computes correctly.

**One more swarm vocabulary addition, nothing else.** `swarm_origins` gains
`"campaign"` (additive to `contract/vocab.json`, asserted the same way the
existing five origins are) so a swarm's own `show`/`report` can say "launched
by campaign sw-plan-...-group-2" instead of misreporting itself as a bare
`conduct`. No other swarm type, file, or field changes.

## 3. The data model

### 3.1 Shape (`internal/campaign`)

```go
type Campaign struct {
    SchemaVersion int        `json:"schema_version"` // 1
    ID            string     `json:"id"`              // "camp-<unix>-<12hex>"
    Name          string     `json:"name,omitempty"`  // --name; else "Week of <ISO week>"
    Week          string     `json:"week,omitempty"`  // ISO week id, if planner-authored ("2026-W42")
    Status        Status     `json:"status"`          // derived cache; see 3.3
    Groups        []Group    `json:"groups"`
    TotalBudgetUSD float64   `json:"total_budget_usd,omitempty"` // 0 = no campaign-wide cap
    SpentUSD      float64    `json:"spent_usd"`       // running sum, updated at group close
    Caps          GroupCaps  `json:"caps"`             // default per-lane caps, groups may override
    AutoIntegrate bool       `json:"auto_integrate"`  // see section 7.5
    StopRequested *time.Time `json:"stop_requested,omitempty"` // "finish in flight, start nothing new"
    KillRequested *time.Time `json:"kill_requested,omitempty"` // "stop everything now"
    Events        []Event    `json:"events,omitempty"` // capped 500, oldest dropped (swarm.Event shape)
    DroppedEvents int        `json:"dropped_events,omitempty"`
    CreatedAt     time.Time  `json:"created_at"`
    EndedAt       *time.Time `json:"ended_at,omitempty"`
}

type Group struct {
    Index       int        `json:"index"`       // 0-based, execution order (the structural dependency)
    Name        string     `json:"name,omitempty"`
    Lanes       []Lane     `json:"lanes"`
    Status      GroupStatus `json:"status"`      // derived cache: pending|ready|dispatching|running|
                                                  //   integrating|done|degraded|skipped
    SwarmID     string     `json:"swarm_id,omitempty"`     // once dispatched
    Launcher    *swarm.Proc `json:"launcher,omitempty"`    // the detached conduct child (3.5)
    Integration *Integration `json:"integration,omitempty"`
    DispatchedAt *time.Time `json:"dispatched_at,omitempty"`
    EndedAt      *time.Time `json:"ended_at,omitempty"`
}

type Lane struct {
    ID          string   `json:"id"`           // "g0-l1", stable, never reused
    Project     string   `json:"project"`      // registry name (reference)
    MissionRef  string   `json:"mission_ref"`  // "<project>@m-xxxxxxxx" (roadmap.Ref.String())
    Task        string   `json:"task"`         // the exact dispatch prompt (deterministic, see 6.1)
    ResourceClass string `json:"resource_class,omitempty"` // "" (generic) | "native-build" | ... (8.3)
    Account     string   `json:"account,omitempty"`  // group-level override; "" = role-resolved per project
    Agent       string   `json:"agent,omitempty"`
    Model       string   `json:"model,omitempty"`
    MaxTurns    int      `json:"max_turns,omitempty"`    // 0 = campaign/group default
    MaxBudgetUSD float64 `json:"max_budget_usd,omitempty"`
    Verify      string   `json:"verify,omitempty"`       // "" = project's check_command
    SwarmWorker string   `json:"swarm_worker,omitempty"` // "w<N>" once dispatched (join key into the group's swarm)
    State       LaneState `json:"state"`        // planned|dispatched|integrated|skipped
}

// Integration is the stacked-batch result for one group (section 7).
type Integration struct {
    Status      string    `json:"status"`       // pending|running|passed|failed|conflict|partial
    StackedAt   *time.Time `json:"stacked_at,omitempty"`
    Order       []string  `json:"order"`         // lane ids, the stacking order actually used
    SuiteRuns   []SuiteRun `json:"suite_runs"`   // first full run, plus any single-rerun of flaky leaves
    Landed      []string  `json:"landed"`        // lane ids that made it to trunk
    Conflicted  []string  `json:"conflicted"`    // lane ids left on their own branch, unresolved
    Notes       []string  `json:"notes"`
}

type SuiteRun struct {
    Scope     string    `json:"scope"`      // "full" | "rerun:<leaf>"
    Command   string    `json:"command"`
    Passed    bool      `json:"passed"`
    DurationS int       `json:"duration_s"`
    Output    string    `json:"output,omitempty"` // bounded/redacted tail
    At        time.Time `json:"at"`
}
```

`GroupCaps` is `swarm.Caps` verbatim (`max_turns`, `max_budget_usd`,
`fanout`) -- reused, not re-declared, so a campaign's per-group caps become a
group's swarm `Caps` byte for byte.

### 3.2 Vocabulary (`contract/vocab.json`, additive)

```
campaign_statuses:       draft, scheduled, running, paused, stopping,
                          finished, stopped, degraded
campaign_group_statuses: pending, ready, dispatching, running,
                          integrating, done, degraded, skipped
campaign_lane_states:    planned, dispatched, integrated, skipped
campaign_events:         created, group_dispatched, group_finished,
                          group_integrated, group_skipped, group_held_quota,
                          group_rerouted, lane_failed_over, stopped,
                          paused, resumed, budget_near_cap
swarm_origins:            + "campaign"   (one value appended to the existing list)
```

Same discipline as swarm's own vocab: Go consts, asserted against this file
by `TestCampaignVocabMatchesContract` (the swarm precedent,
`TestSwarmVocabMatchesContract`), so a drift anywhere fails a test instead of
silently diverging from the wire contract the app/web/MCP surfaces read.

### 3.3 Status is derived, never trusted (same discipline as swarm)

`campaign.Derive(c *Campaign, groupStatus func(swarmID string) swarm.Status, now time.Time) Status`
is pure, mirroring `swarm.Derive`:

1. `KillRequested` set: `stopped` once every dispatched group's swarm is
   terminal, else `stopping`.
2. `StopRequested` set and the active group's swarm is terminal: `stopped`
   (nothing new was ever started after the request).
3. `StopRequested` set and the active group's swarm is non-terminal:
   `stopping`.
4. Any group `running`/`dispatching`/`integrating`: `running`.
5. Every group `done` or `skipped`: `finished`.
6. A group `degraded` (its integrator could not land everything and the
   owner has not resolved the report items) with no group after it
   `running`: `degraded` -- the honest name for "the plan is not moving and
   needs you," never silently reported as `finished`.
7. Otherwise `scheduled` (groups remain, nothing currently in flight --
   holding on quota, a dependency, or a resource-class slot).

A `Group`'s own `GroupStatus` is itself derived from its swarm's `Derive`ed
`Status` plus its own `Integration.Status` -- never persisted as the source
of truth, read fresh the same way `swarm show` never trusts its own cached
field.

### 3.4 Storage

- One file per campaign, `<support>/campaigns/<id>.json`, per-file flock
  (`<id>.json.lck`), `store.WriteAtomic` mode 0600 -- the exact
  `internal/swarm` Store pattern (`Create`/`Load`/`Update`/`List`/`Resolve`),
  including the schema-version write ceiling and corrupt-record
  quarantine-to-self. `campaign.NewID()` returns `"camp-" + unix + 6 random
  bytes` (hex), `IsID` the matching regexp, so a `kill --campaign <id>`
  selector can never traverse outside the directory.
- Bounds: goal/name capped like swarm's (4 KiB), task 8 KiB per lane
  (swarm's own cap, reused), suite-run output 4 KiB per entry, events 500
  (oldest dropped, counted), at most 64 groups and 256 lanes total per
  campaign -- generous for "N groups x M lanes" but still a hard ceiling so a
  malformed planner proposal cannot write an unbounded record.
- Retention: none in v1, same as swarm (a campaign record is a few KB even at
  the cap). `campaign ls` shows the newest 10 by default.

### 3.5 Relationship to the roadmap's own dependency graph

`Mission.DependsOn` already lets a Mission declare cross-project dependency
edges (`"<project>@m-xxxxxxxx"`), and `roadmap.BoardData` already computes
`DependencyIssues` (invalid/missing refs, fleet-wide cycles) over them. A
campaign's GROUP ORDER is the PRIMARY, authoritative execution dependency
(group N+1 never starts before group N closes, full stop); `Mission.DependsOn`
is a CONSISTENCY CHECK against it, not a second source of truth the
scheduler walks:

- When a lane is added to a group (by the planner or by hand), the campaign
  build step resolves that Mission's `DependsOn` and flags (never blocks
  outright -- the owner may have a reason) any dependency whose Mission is
  placed in a LATER group, or not in the campaign at all. This surfaces as a
  dry-run warning (`week plan` / `campaign show`), never a silent reorder --
  the plan's authored order is what the owner reviewed and confirmed.
- A campaign never writes to `Mission.DependsOn`. Authoring dependencies
  stays `commandem roadmap --set N --depends-on ...`, the existing surface.

### 3.6 Relationship to `commandem week`'s existing ledger

`week.go`'s `weekCommitment`/`weekState` (committed this ISO week, carried
over from last week, verified by join against `agents.Receipt.RoadmapRefs`)
is the WEEKLY REVIEW LEDGER: what got committed and whether it shipped,
independent of HOW it ran. The campaign is the EXECUTION LEDGER: how a batch
of that committed work actually got carried out across sessions. They are
deliberately NOT merged into one schema:

- `week plan` (section 5) can PROPOSE a campaign whose lanes are exactly that
  week's `committed` + `carryover` Missions (plus fresh now/next candidates
  to fill remaining headroom, `saturate`-style) -- but a campaign can also be
  started by hand (`campaign new`) for a one-off plan outside any week.
- A campaign lane's `MissionRef` is the SAME stable ref shape
  (`roadmap.ParseRef`/`CanonicalizeRef`) `weekCommitment.Ref` already uses,
  so `week`'s EXISTING review join (`buildWeekReview`, which matches a
  commitment's ref against `receipt.RoadmapRefs` via `sessiongraph`
  anchors) picks up a campaign-driven completion FOR FREE, with zero
  campaign-specific code in `week.go` -- as long as campaign lanes populate
  the same session-anchor mechanism an ordinary `ask`/`autopilot` run does
  (section 6.4).

## 4. The weekly planner (`commandem week plan`)

The owner's framing names this the point of the whole feature, so it is
designed first, even though it is the thinnest layer (everything it needs
already exists as a read).

```
commandem week plan                 # dry-run: PREVIEW a campaign for the
                                     #   current ISO week (default)
commandem week plan --stage         # write the previewed plan as a NEW
                                     #   campaign record (status `draft`);
                                     #   nothing runs
commandem week plan --week 2026-W43 # plan a different week (rare; mostly
                                     #   for `--stage`ing ahead)
commandem week plan --budget 40     # cap the proposed campaign's total
                                     #   budget (USD, default: unset = the
                                     #   sum of a conservative per-lane
                                     #   estimate x the headroom-sized count)
commandem week plan --fanout 4      # per-group concurrency (default 3,
                                     #   same bounded-fanout ceiling every
                                     #   other fan-out verb shares)
```

`week plan`'s composition, read-only, zero spend (same zero-LLM-cost
discipline as `saturate`):

1. **Candidates.** `defaultWeekCollectors`' existing `roadmap`/`committed`/
   `carryover` collectors give the now/next Missions, this week's explicit
   commitments, and last week's unfinished carryover -- the SAME three
   sources `week --json` already surfaces, reused verbatim (no new roadmap
   read).
2. **Priority order.** Carryover first (it already slipped once), then
   explicit commitments, then `now` Missions, then `next` -- the same
   now-before-next ordering `saturate` already applies, one tier finer.
3. **Dependency grouping.** Walk each candidate's `Mission.DependsOn`
   (resolved against the OTHER candidates in this batch only -- a dependency
   outside the batch is noted, not chased) and assign GROUPS by a simple
   topological pass: a Mission with no in-batch dependency starts in group 0;
   a Mission depending on one in group K is placed no earlier than group
   K+1. A cycle (already detected by `roadmap.BoardData`'s
   `DependencyIssues`) excludes both Missions from the plan with a named
   warning rather than silently picking one.
4. **Sizing to headroom.** For EACH account the candidate set would touch
   (today: the `claude` default Profile, any named Profile a project's
   `commandem roles` binds it to), compute remaining headroom the same way
   `saturate.weeklyHeadroom` already does for claude (exact statusLine
   harvest > headless traffic light > conservative assumption, disclosed),
   and the campaign-level quota view (section 5) for any non-claude account
   involved. Cap the total lane count so the proposed plan's conservative
   per-lane cost estimate fits inside EVERY touched account's remaining
   weekly headroom -- never just the busiest one.
5. **Output.** The SAME shape `conduct`'s dry-run prints: groups, each
   group's lanes (project, Mission title, estimated cost), the account each
   group would use, and a disclosed-heuristic cost total -- plus, new here,
   the group COUNT and an honest "this plan will likely span N x 5-hour
   windows" estimate derived from the headroom-to-runs-per-window ratio
   `saturate.headroomToRuns` already computes.

`--stage` writes exactly that preview as a `Campaign{Status: StatusDraft}` --
the `enqueue`/`saturate --stage` safety class: durable, inspectable,
EXECUTES NOTHING. `campaign start <id> --execute` (section 6) is the
separate, explicit authorization step, mirroring `conduct`'s
preview-then-`--execute` split and `swarm run <template>`'s
preview-then-`--execute` split exactly.

## 5. Quota awareness per account and provider

This section states plainly what the rest of the design can promise and
where it cannot, because each provider's REAL observability differs sharply
today -- getting this wrong would make the scheduler either spend past a
limit it claimed to respect, or hold a group needlessly on a provider that
was actually fine.

### 5.1 What exists today, provider by provider

| Provider | Continuous telemetry? | What it gives | What it does NOT give |
|---|---|---|---|
| **claude** | YES. Every turn (interactive chat AND headless `claude -p --output-format stream-json`) emits `rate_limit_event`; `recordRateLimitEvent` appends it to `ratelimit.jsonl` | `agents.LatestWindow`/`LatestWindows()["five_hour"\|"seven_day"]`: status, reset time, overage flag, PER WINDOW TYPE. `RunnerShouldPause` is a conservative proactive gate built on it (pause only on a FRESH, non-stale overage observation with a future reset) | A window with NO recent turn has stale/absent telemetry -- "no data" reads as "do not pause," not as "assume exhausted." The signal is a byproduct of USE, not a standalone poll |
| **codex** | NO (point-in-time only) | `ReadCodexQuota(ctx)` opens a short-lived `codex app-server` RPC connection and calls `account/rateLimits/read`: primary/secondary window `usedPercent`, optional `resetsAt`/`windowDurationMins`. Explicit, on-demand, costs a real subprocess spawn + RPC round trip (~seconds) | No passive stream; a scheduler must actively poll it (bounded by a minimum poll interval, section 5.3) rather than read a log |
| **gemini** | NO (binary flag only) | `agents.GeminiQuotaObservation()`: was the LAST call a 429/`RESOURCE_EXHAUSTED`, and when. `RecordGeminiIneligibleObservation` separately flags a non-transient "this account's tier is ineligible" failure | No percentage, no reset time, no headroom number at all -- only "recently refused" vs "not recently refused" |
| **local / apple** | N/A | Free; no quota concept | -- |

### 5.2 The reactive layer (works today, for every provider, unchanged)

Inside ONE turn, `agents.ClassifyQuotaError` already normalizes any
provider's refusal into a typed `*QuotaExhaustedError{Provider, Account,
Window, ResetAt}`. `internal/limitpolicy.Resolve` already turns a project's
(or the global) `[limits]` config plus a session override into a FROZEN rule
(`on_exhausted: wait|failover|queue|stop`, `wait_max`, an ordered
`failover` chain narrowed-not-widened per session, per-window overrides) at
the moment a run is authorized. `runAcrossProjects` already wires every
lane's turn function through `withQuotaWait` (park at a turn boundary,
resume the SAME session once the reported reset passes, bounded to 4
consecutive windows) and `withOrderedFailover`/`withDeclaredFailover`
(switch to a declared fallback account/model/agent, recorded as a
`FailoverTransition`, never silently). **The campaign runner changes none of
this.** A campaign lane is dispatched through the exact same
`runAcrossProjects` core every `conduct` lane already uses, so it inherits
this reactive layer unchanged, including the honest limit that a mid-run
failover cannot resume the exhausted Profile's session (the task restarts
fresh on the fallback identity, disclosed on every switch).

### 5.3 The new, proactive layer: should GROUP N start at all

What does not exist is a decision made BEFORE a group's lanes spend
anything: given the accounts this group's lanes would use, is now a
reasonable time to start, or should the scheduler hold? This is coarser than
the reactive layer on purpose -- it is a go/no-go gate on a GROUP, not a
per-turn retry.

`internal/campaign/quotaview.go` composes ONLY existing reads, no new
provider API:

```go
type AccountHeadroom struct {
    Provider   string
    Account    string
    Known      bool      // false = no usable signal; the gate degrades honestly (5.4)
    Exhausted  bool
    ResetAt    time.Time // zero if unknown
    Source     string    // "claude:five_hour" | "claude:seven_day" |
                          // "codex:poll" | "gemini:last_observation" | "unknown"
}

// ProjectHeadroom returns ONE account's current headroom signal, routed by
// provider. Claude reads the existing continuous log (free, no I/O beyond a
// file read); codex performs the explicit RPC poll, rate-limited by
// minCodexPollInterval so a large group fan-out cannot hammer app-server;
// gemini returns only the binary last-observation signal with Known=true but
// no ResetAt, which the caller must render honestly as "recently refused,
// duration unknown," never invented as a percentage.
func ProjectHeadroom(ctx context.Context, provider, account string) AccountHeadroom
```

**Group-start decision** (`campaign.ShouldDispatchGroup`, pure given an
`[]AccountHeadroom` snapshot the caller gathered):

1. For every DISTINCT `(provider, account)` pair the group's lanes would use
   (after role resolution -- most groups in a cross-project campaign use
   several projects' OWN role-bound accounts, not one shared account),
   gather `AccountHeadroom`.
2. An account that is `Exhausted` with a known `ResetAt` in the future:
   HOLD the group (do not dispatch ANY lane yet, even ones on a different,
   healthy account) -- unless the group's lanes on that account have a
   declared `limits.failover` chain reaching a currently-healthy account
   (section 5.2's rule), in which case those specific lanes are allowed to
   dispatch (they will fail over on their own turn, same as today); lanes
   with no fallback on that exhausted account hold.
3. An account that is `Exhausted` with `Known=false` (gemini's binary signal,
   or a codex poll that itself failed): hold ONLY the lanes on that specific
   account/provider, with the reason disclosed as "last known refusal at
   <time>; exact reset unknown -- held conservatively," and retry the poll
   at the next scheduler tick. This is the honest degrade the acceptance
   criteria's "never silently spend beyond configured budgets" demands: an
   unknown reset is treated as "could be any time," not "probably fine."
4. Every account healthy or unknown-but-not-recently-refused: dispatch.

The decision, and EVERY account's headroom it was computed from, is written
into the group's dispatch event (`EventGroupHeldQuota` /
`EventGroupDispatched`) so `campaign show`/`report` can always answer "why
did group 3 wait six hours" with the exact signal, not a guess.

### 5.4 Honest limit, stated plainly

This proactive layer is advisory, not a guarantee -- exactly swarm's own
"not a new security boundary" framing, applied to quota instead of safety.
codex's poll is a snapshot seconds old by the time a lane actually spawns;
gemini's binary signal carries no duration. The REACTIVE layer (5.2) is what
actually prevents overspend when the proactive guess was wrong -- it always
runs, on every provider, regardless of what the proactive gate decided. The
proactive gate exists to avoid the WASTE of starting five lanes that are
all about to be refused in the same half second, not to be the sole backstop
against overspend.

### 5.5 Campaign-wide budget ceiling (closing swarm's own deferred item)

Swarm's design explicitly deferred a swarm-wide total budget ("Caps are per
worker. The report shows the total, and a total cap is a follow-up.") A
multi-day, lower-supervision campaign makes that follow-up overdue: `Campaign
.TotalBudgetUSD`, when set, is checked by the scheduler before dispatching
EACH group (sum of `SpentUSD` across already-closed groups plus the new
group's own `Caps.MaxBudgetUSD x fanout` estimate); a group that would cross
it is held with a `budget_near_cap` event and surfaces as a tappable inbox
item (`campaign` kind, `Action: "commandem campaign start <id> --raise-budget
X"`), never silently skipped and never silently overspent. Per-lane caps
remain pinned the same way swarm's `AuthorizedCaps` already pins them (frozen
in the launcher's memory at group-dispatch time; a later override file can
only lower or restore up to that ceiling, never raise past it).

## 6. Lane execution: real queued runs in durable workbenches

### 6.1 Dispatch mechanism: reuse `conduct --assign`, zero extra LLM spend

A group's lanes are already fully specified (project + Mission title/note +
any owner edits) by the time the scheduler dispatches it -- there is nothing
to DECOMPOSE. So a group dispatches through `conduct`'s EXISTING `--assign`
path (`"<project>=<task>"`, repeatable, "execute a previously PREVIEWED plan
verbatim... skips Decompose entirely"), never through `conduct`'s LLM
decompose path. This is a direct, deliberate reuse of an already-shipped,
already-tested seam -- not a new dispatch primitive. The scheduler's
"dispatch group N" step is, concretely:

```
commandem conduct <group's synthesized goal string> \
  --assign "projA=<lane task>" --assign "projB=<lane task>" ... \
  --name "<campaign name> / group N" --swarm-id <pre-minted swarm id> \
  --fanout <group fanout> --max-turns <N> --max-budget-usd <X> \
  --account <group account override, if any> \
  --detach --yes
```

- `--swarm-id` is already a hidden, forwarded flag (`cobracmd.go`,
  `--swarm-id`) that lets a caller PRE-MINT the id so the campaign record can
  reference it before the detached child even starts (closing the crash
  window between "decided to dispatch" and "swarm record exists").
- `--detach` already re-execs the child under `Setsid` with stdio to a log
  under `~/Library/Logs`, survives the parent terminal closing, and already
  reports the `swarm_id` in its JSON reply -- exactly what the scheduler
  needs to record and later check for liveness via `swarm.Derive`'s existing
  `abandoned` detection (a dead launcher pid with pending workers).
- `--yes` is safe here specifically BECAUSE the single authorization event
  (`campaign start --execute`, section 6.5) already confirmed the WHOLE
  plan, every group, every budget -- re-prompting per group would defeat the
  point of an unattended multi-session campaign and contradicts nothing: the
  CLI conventions already name "headless agent verbs default `--mode plan`"
  and "a new destructive verb prompts... unless it fits one of those
  buckets" as the floor, not every automated step.
- A group's per-lane routing (account/agent/model) falls out of each
  PROJECT's own `commandem roles` binding today, the same way any
  cross-project `conduct`/`orchestrate --goal` dispatch already resolves
  different projects to different accounts. `Lane.Account`/`Lane.Agent`, when
  set, is a GROUP-LEVEL override (passed as `conduct --account`/`--agent`,
  applying uniformly to every lane in that one group's dispatch) -- true
  PER-LANE-within-one-group override is explicitly deferred (section 13);
  for v1 a mixed-account group is expressed as a mixed-PROJECT group where
  each project's own role binding already differs (the existing, sanctioned
  mechanism, zero new code).

### 6.2 Durable workbenches, not throwaway worktrees

`runAcrossProjects` today ALWAYS isolates a worker in a throwaway
`internal/worktree` directory (created fresh, torn down after grading).
That is right for a one-shot `conduct`/`orchestrate` run. It is wrong for a
campaign lane, for the same reason the owner's standing directive requires a
workbench for any concurrent repository work that might span more than one
sitting: a campaign spans HOURS to DAYS, must survive coordinator/runner
restarts, and should be inspectable mid-flight the same way any other
workbench is (`commandem workbench ls <project>`, `commandem open` into it).

So `runAcrossProjects` gains one new, purely additive injection point:

```go
// WorktreeProvisioner, when nil, preserves today's behavior EXACTLY
// (internal/worktree.Create, throwaway, torn down by the caller after
// grading) -- conduct, orchestrate, and recipe broadcast pass nil and are
// byte-for-byte unchanged. The campaign dispatch path supplies a
// workbench-backed provisioner instead.
type WorktreeProvisioner interface {
    Provision(project registry.ProjectConfig, laneID string) (dir, branch string, cleanup func(), err error)
}
```

The campaign's provisioner calls `workbench.New` (durable, registered under
`<project>-campaign-<laneID>`, branch `agent/campaign-<laneID>`) instead of
`worktree.Create`; its `cleanup` is a no-op (the WORKBENCH persists after the
turn -- the integrator, not the dispatch step, decides when to land and
remove it, section 7). This is the exact "extract on a second consumer"
move the project's own doctrine names repeatedly (`internal/health`,
`internal/snapshot`, `internal/store`'s narrow-primitives precedent): one
small interface, a single call site threaded through, zero behavior change
for the three existing callers that pass nil.

### 6.3 Everything else is inherited, unchanged

Once provisioned, a campaign lane runs through EXACTLY the same path every
`conduct` worker does: `registerFleetRun` (crash-safe, committed before
spawn), `bindDispatchAccount`/`resolveLimitFallbacks` (per-lane quota
policy), `roleWorkerTurn` -> `autopilot.Run` (the RiskyToolDenylist floor,
bypassPermissions, per-turn Caps polling, `commandem kill` polled via
`runHalted` between turns), `finishFleetRun` (receipt + outcome snapshot),
and the swarm stamping (`SwarmID`/`SwarmWorker` on both the `AgentRun` and
the `Receipt`). A campaign adds exactly two more additive, omitempty fields
to each: `CampaignID` and `CampaignGroup` (the group index), so
`commandem campaign report` can join the SAME way `swarm.BuildReport`
already joins runs+receipts -- no new join mechanism, one more key.

### 6.4 Feeding `week`'s existing verification for free

`week`'s `buildWeekReview` already matches a `weekCommitment.Ref` against
`receipt.RoadmapRefs`, populated via `sessiongraph.Anchor`s a normal session
writes. A campaign lane's turn is an ordinary `autopilot`/claude session
underneath everything above, so it writes the SAME anchors an `ask` or
`saturate`-staged run would, with no campaign-specific code needed in
`sessiongraph` or `week.go` -- the lane's task text should simply carry the
Mission reference in the same form `saturate`'s task template already uses
("Advance the roadmap Mission %q...") so the anchor extraction (which reads
the conversation, not a hidden field) finds it.

### 6.5 Plan-only default; the owner's one authorization event

```
commandem campaign show <id>            # preview: groups, lanes, deps,
                                         #   budgets, accounts, estimated
                                         #   window count -- no side effects
commandem campaign start <id>           # DRY-RUN (default): prints exactly
                                         #   what --execute would do
commandem campaign start <id> --execute # confirms ONCE (--yes skips),
                                         #   creates/dispatches GROUP 0's
                                         #   swarm, hands scheduling of every
                                         #   later group to the runner tick
                                         #   (section 8)
```

This is the SAME preview-then-`--execute` shape `conduct` and `swarm run`
already use, one level up. The `--execute` confirmation names the WHOLE
plan's scope (every group, the total budget ceiling, every account touched,
the estimated window count from `week plan`'s own estimate) so the owner is
approving the CAMPAIGN, not just its first group.

## 7. The integrator

This mechanizes exactly the process `plan.md`'s "Coordinator landing notes"
ran by hand: stack a batch, run ONE full suite over the stack, apply a
single-rerun rule for flaky leaves, land what passes, never attribute a
failure to load without evidence, `land --rm`, record roadmap progress.

### 7.1 Why stacked, not one-at-a-time (the one place this design departs from swarm merge's own plan)

`docs/design-swarms-workspace.md` section 6 (`swarm merge`, S10, not yet
built) rebases and gates branches ONE AT A TIME, each against the project's
full `check_command`. That is right for a human-reviewed, occasional merge
of a handful of ad hoc branches. It is wrong for a campaign group of, say,
five lanes in the SAME project: running `go test ./...` (or `swift test`)
five separate times when the lanes mostly touch disjoint files is exactly
the waste the coordinator avoided by hand ("stacked integration with one
full suite"). So the campaign integrator is a DISTINCT, group-scoped
process (`internal/campaignintegrate`), not a generalization of `swarm
merge` -- though it reuses `swarm merge`'s pure safety primitives
(`workbench.DecideLand`, never-stash, never-force, abort-leaves-branch-
untouched-on-conflict) verbatim, and the two should converge later if S10
ships first (noted as a build-order dependency in section 12, not a blocker
here: the integrator can be built against `internal/worktree` + `workbench`
primitives directly without waiting on `swarm merge`).

### 7.2 The stacked-batch algorithm

Triggered once a group's swarm reaches a terminal `Status` (`finished`,
`stopped`, or `abandoned`):

1. **Candidates.** Every lane whose worker `WorkerPassed` is true (swarm's
   own acceptance-evidence rule, reused verbatim -- a turn-capped "done" with
   no accepted completion is NOT a candidate) and whose branch has a
   nonempty diff (never stack a vacuous-verify no-op).
2. **Order.** Smallest diffstat first within the group (the same tie-break
   `swarm merge`'s design already chose), UNLESS two candidates' changed
   files overlap, in which case the SMALLER diffstat's lane stacks first and
   the other is deferred to its own, separate rebase attempt after the first
   lands (a lightweight, deterministic conflict-avoidance heuristic; true
   file-overlap detection ahead of time is a documented nice-to-have, not
   required for v1 -- see section 13).
3. **One scratch integration worktree** (a THROWAWAY `internal/worktree`,
   not a durable workbench -- this directory is scratch space for the
   integrator alone and never outlives the batch): branched from trunk,
   each candidate's branch cherry-picked/rebased ON TOP of the previous in
   order. A rebase conflict at step N stops stacking at N (N itself and
   everything after it become `Conflicted`, not `Landed`); everything
   stacked before N proceeds.
4. **One full suite run**, on the STACK, using the project's existing
   `check_command` (never a bespoke campaign test invocation -- the gate a
   lane is graded on is the same gate the project already trusts).
   `SuiteRun{Scope: "full"}`.
5. **Single-rerun rule.** A failing suite is rerun EXACTLY ONCE, scoped to
   the failed leaf package(s)/test name(s) parsed from the first run's
   output (`SuiteRun{Scope: "rerun:<leaf>"}`), mirroring `g1-preamble.md`'s
   own rule ("the single-rerun rule for flaky leaves") and the standing
   causal-design directive's "refused load attribution without evidence":
   - Passes on rerun: logged as FLAKY (not silently absorbed -- an
     `Integration.Notes` entry names it), the stack is accepted.
   - Fails again: a REAL failure. The whole stack from that point is
     `Conflicted`/failed; nothing from this batch lands. The integrator
     does NOT try to bisect which lane caused it automatically in v1 (a
     named, deferred nice-to-have) -- it reports the stack failed and lets
     the owner (or a follow-up `campaign integrate --bisect`) investigate.
6. **Land.** On a passing stack: fast-forward trunk in the PRIMARY checkout
   through `workbench.DecideLand`'s exact rules (refuse a dirty primary,
   never force, never push) -- one `git merge --ff-only` of the scratch
   integration branch, which the repo's EXISTING post-merge hook (`make
   hooks`, "a plain `git pull` on main... triggers post-merge and installs")
   then handles on its own. The integrator issues no install command itself;
   it relies on the hook the same way every other landing path in this repo
   already does.
7. **Per-lane workbench cleanup.** Each LANDED lane's durable workbench
   (section 6.2) is removed via `commandem workbench land --rm` (the exact
   verb the owner's standing directive names for a single-task workbench) --
   note this is almost a no-op by the time it runs (the branch already
   landed via the stack's ff-merge), so `land --rm` here is really "confirm
   clean + registered + remove," closing the exact accumulation failure mode
   CLAUDE.md records. A CONFLICTED lane's workbench is left in place
   (nothing to land) and surfaces as an inbox item naming the workbench to
   inspect by hand.
8. **Roadmap recording.** ONLY the integrator (never an individual lane, and
   never the scheduler mid-group) calls `commandem roadmap <project> --set N
   --status done` for each landed lane's Mission -- mirroring CLAUDE.md's
   explicit rule for the coordinator's own hand process ("the coordinator
   records progress, to avoid merge conflicts across lanes"). A lane never
   edits `commandem.toml`/the roadmap itself; this is the SAME discipline,
   attributed to one process (the integrator) instead of to a human.

### 7.3 Conflict + assist (reusing the swarm-merge design, not duplicating it)

A rebase conflict (step 3) or a persistent suite failure (step 5) becomes a
`Conflicted` lane and a report item, never a silent drop. An OPTIONAL
`--assist` flag on `campaign integrate` reuses `swarm merge`'s own design
(section 6 of `design-swarms-workspace.md`): commandem itself runs the
rebase and stops at the conflict; a bounded assist autopilot run (capped,
default $3/15 turns, stamped with the campaign id) edits only the conflicted
files to resolve markers; commandem re-verifies no markers remain, stages,
continues, and re-runs the gate. A failure or exhausted cap aborts and stays
a report item -- never force, never auto-resolve silently.

### 7.4 Next group opens only when its dependencies land

`Group.Status` reaches `done` only after `Integration.Status` is terminal
(`passed` or, honestly, `partial` -- some lanes landed, some didn't, and the
campaign is told explicitly rather than guessing). The scheduler (section 8)
never dispatches group N+1 while group N's `GroupStatus` is anything but
`done` or the owner-approved `skipped` -- this is the literal mechanization
of the Mission note's "the next group opens only when its dependencies
land."

### 7.5 Owner decision: does the integrator land automatically between groups?

This is the sharpest doctrine question the task asks to be reconciled
honestly, so it is named here rather than decided silently. Two shapes are
both defensible and are offered as the options block at the end of this
document:

- **Auto-integrate (campaign-wide, the default the acceptance scope implies
  -- "then reports at the end of the week").** The scheduler runs the
  integrator automatically the moment a group finishes, lands what passes,
  and only a `Conflicted`/`degraded` result pauses for the owner. This is
  what lets a campaign genuinely run unattended across a week the way the
  owner described wanting. It is also a real extension of the swarm merge
  design's own stated rule ("Never an auto-merge. A swarm finishing never
  lands anything. `swarm merge` is a separate owner-typed... command") --
  for a CAMPAIGN specifically, not for a bare swarm.
- **Manual integrate (closer to swarm merge's existing rule, unchanged).**
  The scheduler dispatches group N+1 only after `commandem campaign
  integrate <id> --execute` is typed by the owner for group N, keeping every
  landing an explicit, reviewed act; the campaign otherwise behaves
  identically (groups still dispatch and run unattended, including across
  quota resets) but PAUSES, not auto-advances, at each integration boundary.

`Campaign.AutoIntegrate` (set once at `campaign start`, not changeable
mid-run, the same "frozen at authorization" discipline as caps) carries
whichever the owner picks. The default proposed here is **auto-integrate**,
because it is the only shape that actually delivers "reports at the end of
the week" without the owner manually unblocking every group -- but it is
explicitly an owner decision, not asserted.

## 8. The scheduler

### 8.1 One drain loop, not a second daemon

Campaigns are drained by the SAME `commandem runner` process that already
drains the `AgentRun` queue -- not a new standing loop. `runner` already has
every safety property a multi-day scheduler needs: an interval tick,
`agents.StopRequested`/`commandem kill` polled every tick, crash-safe
reconciliation on restart, and an opt-in `launchd` install
(`runner --install`) that survives login/reboot. Adding a second,
campaign-specific daemon would duplicate all of that and give the owner two
kill switches to remember. So `runnerStep` (the existing per-tick function)
gains ONE more phase, after its existing `AgentRun` claim-and-execute step:

```
runnerStep:
  1. (existing) stop-sentinel / ctx check
  2. (existing) RunnerShouldPause (claude quota) -> nap if paused
  3. (existing) claim + execute a batch of queued AgentRuns
  4. NEW: campaignTick -- for every non-terminal Campaign:
       a. if KillRequested and no group running: mark stopped, done
       b. if the active group's swarm just went terminal:
            run (or, if !AutoIntegrate, surface and WAIT for) the integrator
       c. if no group is active and groups remain and !StopRequested:
            pick the next `pending` group, run quota gate (5.3) and the
            resource-class gate (8.3); dispatch if both pass, else hold
            with a disclosed reason
```

`campaignTick` is itself injectable/pure at its core (same pattern as
`runnerStep` and `orchestrate.Run`: the actual `conduct --detach` spawn and
the quota/resource reads are hooks, so the DECISION logic -- which campaign,
which group, start or hold, why -- is unit-tested without spawning a
process). A campaign therefore needs NO separate `--install`; it rides
whatever cadence the owner already runs `commandem runner` (or
`runner --install`) at. `runner`'s existing `--interval` floor (5s) is
already far finer than a campaign needs; `campaignTick` runs on every tick
cheaply (a few file reads) and only actually spawns a detached child when it
decides to dispatch.

### 8.2 Surviving a coordinator/runner restart from durable state alone

Nothing about a campaign's own progress lives in process memory. On any
`runner` restart (crash, `--detach` re-exec, a fresh `commandem runner`
invocation after a reboot):

1. `agents.ReconcileStaleRuns` already repairs any individual `AgentRun`
   whose worker pid died mid-flight (unchanged, campaign lanes are ordinary
   `AgentRun`s).
2. A group whose `Launcher` pid is gone is detected EXACTLY the way
   `swarm.Derive` already detects an abandoned launcher (pending workers,
   dead launcher pid+lstart) -- no new liveness code. If that swarm still
   has workers that finished before the launcher died, the group is simply
   re-derived as `done`/`degraded` from the swarm's own terminal workers;
   if workers never started, the group reverts to `pending` and the next
   tick's `campaignTick` step 4c re-dispatches it as a FRESH swarm (a new
   `swarm_id`; the dead one stays in `swarms/` as abandoned history, exactly
   like today's `swarm show` of an abandoned record).
3. An integration that was mid-stack when the process died is simply
   restarted from step 1 of section 7.2 on the next tick (the scratch
   integration worktree was throwaway and is discarded; nothing durable was
   half-written -- the only durable writes are the FINAL `Integration`
   record fields, written once the stack's fate is known).
4. The campaign's own `Status` is re-`Derive`d from its groups' re-derived
   statuses, never read from a stale cached field.

This is the SAME "crash-safe by construction, reconciler never resurrects a
terminal state" discipline the runner/queue already holds, lifted one level:
a campaign restart loses at most the in-flight work of the ONE group/
integration that was active at the moment of the crash, and resumes
everything else from durable fact.

### 8.3 Concurrency caps per machine resource class

`g1-preamble.md`'s HARD RULE 7 (one native Swift/iOS build slot, checked by
hand via `pgrep`) and HARD RULE 8 (hold off a heavy build above a load
threshold, checked by hand via `sysctl -n vm.loadavg`) are exactly the kind
of fact a scheduler should enforce instead of relying on every lane's prompt
to remember. This is designed generically (not hard-coded to Commandem's own
Swift slot), reusing the project's EXISTING, general tagging mechanism
rather than inventing a new manifest field:

- `Lane.ResourceClass` (optional; "" = generic/unbounded up to the group's
  own `fanout`) is set by the planner from the PROJECT's existing `tags`
  (e.g. a project tagged `native-build` or `swift`) -- no new
  `commandem.toml` schema; `week plan`'s build step simply reads
  `registry.ProjectConfig.Tags` the way `saturate`'s `--tag` filter already
  does.
- A small, named semaphore per resource class, configured in `settings.toml`
  (`[campaign] resource_classes.native-build = 1`, default unset = 1, a
  conservative single-slot default matching the exact constraint
  `g1-preamble.md` hand-enforces today) bounds how many lanes of that class
  may be IN FLIGHT across the WHOLE campaign (not just within one group --
  two different groups' native-build lanes still share the one slot).
- A SEPARATE, machine-wide load gate (reusing `internal/sysmon`'s existing
  load/core read, the same primitive `commandem pressure` and the
  status-banner saturation note already use) holds `campaignTick` from
  dispatching ANY new group when load/core exceeds a configurable threshold
  -- a DISTINCT, named threshold from the status banner's existing 0.6
  (that one decorates a read; this one gates starting a new heavy process,
  the same distinction `g1-preamble.md`'s own two separate rules draw).
  Default conservative; `commandem campaign` flags and
  `settings.toml`'s `[campaign] load_threshold` override it.

Both gates are ADVISORY HOLDS on the scheduler's "start group N" decision
(section 8.1 step 4c), never a kill of in-flight work -- a lane already
running finishes; only the NEXT dispatch is held.

## 9. Owner touchpoints

### 9.1 Home: a weekly-planner view

Reuses `commandem week --json`'s existing concurrent collector pattern,
additive: when a campaign is staged or active for the current ISO week, its
summary (`campaign show <id> --json`'s own compact form: status, group
progress N/M, spend vs. budget, next hold reason if any) folds into
`week --json` under a new, `omitempty` `"campaign"` key -- the SAME
additive-wire-contract discipline every other `--json` surface in this
project holds. The app's existing Home surface (which already reads
`week`/`roadmap`/`inbox`) gains one more panel with zero new endpoints.

### 9.2 Inbox decisions as tappable options

`inboxItem` gains `CampaignID` (additive, mirroring the already-shipped
`SwarmID`) and a `"campaign"` `Kind`. Three cases surface as items, each with
a `Ref`/`Action` the existing inbox UI already knows how to render as a
button (never raw shell text -- per the Mission-831 landing note already on
record: a structured action, not a CLI string, is what a client renders):

- A group held on quota longer than its own group's typical window (an
  account's reset time is itself past, suggesting the account needs owner
  attention, e.g. a billing issue) -- urgency between `review` and `failed`
  on the existing chain.
- A campaign `degraded` after an integration conflict the owner must resolve
  by hand (or re-run `campaign integrate --assist`).
- A campaign nearing its total budget ceiling (section 5.5).

Per CLAUDE.md's "ask with options, never prose questions" standing
directive, a degraded campaign's report additionally emits a ```options```
block (e.g. "Resolve the conflict by hand", "Retry with --assist",
"Skip this group and continue") when surfaced interactively through `chat`
or the app's pending-decision surface -- the same chip-rendering contract
every other owner-facing decision in this project already uses.

### 9.3 A week-end report

`commandem campaign report <id> [--md] [--json]` composes, pure (no I/O
beyond reads already gathered): the campaign header (name, week, status,
total spend vs. budget, wall time spanning however many windows it took),
one `swarm.Report`-shaped section PER GROUP (reusing `swarm.BuildReport`
verbatim against that group's `swarm_id` -- no re-derivation of what a swarm
report already computes correctly), each group's `Integration` section
(stacked order, suite runs including any flaky rerun, landed vs. conflicted
lanes), and a roadmap-delta summary (which Missions the integrator actually
flipped to `done`). `--md` is the paste-ready format matching every other
report surface in this project (`swarm report --md`, `measure --history
--md`). `commandem evidence --campaign <id> [--output PATH]` bundles the
campaign record + its report + every group's existing `evidence --swarm`
bundle into one atomic, 0600 file -- the exact `evidence --swarm` pattern,
one level up.

## 10. CLI surface

```
commandem week plan                        # dry-run: propose a campaign for
                                            #   the current ISO week
commandem week plan --stage [--week W] [--budget X] [--fanout N]
                                            # write the proposal as a new
                                            #   campaign (status draft)

commandem campaign ls                      # newest-first; --json, -n, --all
commandem campaign show <campaign>         # record + derived status + live
                                            #   group/lane rows; --json
commandem campaign new                     # hand-author a campaign (no
                                            #   planner); --group/--lane
                                            #   flags or --file <toml>
commandem campaign start <campaign>        # dry-run preview (default)
commandem campaign start <campaign> --execute [--yes] [--auto-integrate]
                                            # the ONE authorization event
commandem campaign pause <campaign>        # graceful: finish the active
                                            #   group, dispatch nothing new
                                            #   (resumable)
commandem campaign resume <campaign>       # lift a pause
commandem campaign stop <campaign>         # also kill --swarm the active
                                            #   group; terminal (promptless,
                                            #   like swarm stop)
commandem kill --campaign <campaign>       # the same brake from `kill`
commandem campaign integrate <campaign> [--group N] [--execute] [--assist]
                                            # manual/forced integration step;
                                            #   dry-run by default even when
                                            #   AutoIntegrate is on (a manual
                                            #   re-run after a fix is always
                                            #   inspectable first)
commandem campaign report <campaign> [--md] [--json]
commandem evidence --campaign <campaign> [--output PATH]
commandem queue --campaign <campaign>      # facet, not a second queue
commandem inbox --campaign <campaign>      # facet, not a second inbox
```

Justification against the CLI conventions (the same table swarm's own design
built, carried forward):

- **Positional sub-actions.** A campaign is a durable record noun exactly
  like `swarm`/`workbench`/`policy`/`fleet`/`a2a`/`provider`, so
  `<noun> <action>` applies unchanged.
- **Dry-run-first.** `week plan`, `campaign start`, and `campaign integrate`
  all default to preview; `--execute` is the irreversible-spend verb,
  `--stage` is the irreversible-but-inert "write a durable record, run
  nothing" verb -- the exact two-tier split (`--apply` = write files,
  `--execute` = spend) the conventions already name, with `--stage` as the
  established third tier `enqueue`/`saturate --stage` already use for
  "durable but inert."
- **Promptless brakes.** `pause`/`resume`/`stop`/`kill --campaign` are
  promptless like `kill`/`swarm stop`/`swarm kill` -- a brake must never
  block, and pausing/stopping only ever reduces future spend.
- **`--json` contract.** Every read emits a named-key object
  (`{"campaigns":[...]}`, `{"campaign":{...}}`, `{"report":{...}}`), clean
  stdout + a `commandem:` stderr line + non-zero exit on error.
- **Self-gate.** Inside an unattended agent run and for plugin invocations,
  `campaign start --execute`, `integrate --execute`, `pause`/`resume` (which
  change future spend) are refused, exactly `swarm`'s own self-gate table --
  a run can never authorize or reroute its own campaign. `ls`/`show`/`report`
  stay allowed, and so does `stop`/`kill --campaign` (a brake is never
  gated).
- **Confusable-name cross-reference.** `week -h` and `campaign -h` each name
  the other ("`week plan` proposes; `campaign start` runs it"), the same
  discipline `brief`/`brief-me` and `doctor`/`health`/`monitor` already hold.

## 11. Safety: reconciling the swarm doctrine with a multi-session campaign

CLAUDE.md's swarm section states the line this feature must not quietly
cross: *"Doctrine held. A swarm is user-invoked and one-shot... Nothing
self-starts a swarm... there is no always-on swarm."* A campaign dispatches
MULTIPLE swarms (one per group), some of them hours after the owner typed
anything. Stated honestly, this is NOT the same claim swarm made, and this
design does not pretend it is. It IS, however, the exact same shape as an
extension the project already made deliberately once before, and this
section names that precedent explicitly rather than asserting a new,
unexamined exception:

- **The precedent: `commandem runner`.** A bare `commandem runner` (or
  `runner --install`) is ALSO one human command that then executes an
  unbounded SEQUENCE of future `AgentRun`s, for days, without a fresh
  confirmation per run -- and CLAUDE.md already frames that as sound,
  specifically BECAUSE every safety property survives unattended: a single
  `commandem kill` halts it immediately and durably (checked every tick, and
  before every dequeue), it is quota-gated, it is crash-safe, and starting
  it AT ALL is the user's own explicit, logged act (never daemon/status-
  triggered). A campaign's scheduler phase (section 8.1) is implemented AS
  one more phase of that SAME loop, inheriting every one of those properties
  verbatim -- it does not invent a new autonomy model, it rides the one
  already judged acceptable for exactly this shape of "one authorization,
  many future actions."
- **What makes this still bounded, not an open-ended swarm.** A campaign has
  a FINITE, owner-reviewed group count and lane list fixed at `--execute`
  time (never grown by the campaign itself), a total budget ceiling
  (section 5.5), per-lane caps pinned at authorization (unraiseable by an
  agent, the same `AuthorizedCaps` discipline swarm already enforces), and
  THREE brakes at three granularities: `commandem kill` (the
  machine-wide, always-available emergency stop, unaffected by campaign
  code at all), `kill --campaign <id>` / `campaign stop` (this one plan,
  immediately), and `campaign pause` (hold future groups, let the current
  one finish). None of that existed for a "self-starting swarm" in the sense
  the doctrine line was written to forbid -- an UNBOUNDED, self-GROWING,
  AUTO-MERGING loop with no owner review point. A campaign is none of those:
  it is bounded at creation, reviewed before every landing (unless
  `AutoIntegrate` is chosen, itself an explicit, disclosed choice at
  authorization, section 7.5), and stoppable at any point by the same
  mechanisms every other unattended surface in this project already trusts.
- **The honest residue.** Multiple SWARMS (not multiple turns of one swarm)
  will start without the owner re-typing a command. That is new relative to
  swarm's own one-shot framing, and it is this design's position that it is
  the SAME kind of extension `runner` already made from `enqueue`'s
  one-shot staging to an unattended drain loop -- sound under the same three
  conditions (bounded, quota-gated, brakeable), not a loosening of them.
  CLAUDE.md's swarm doctrine line should get a follow-up note recording this
  extension explicitly once this feature ships (the way the agent-runtime
  section already records `runner`'s own extension plainly) -- that edit is
  for the coordinator to make at landing time, not for this design doc to
  make unilaterally.

## 12. Phased build plan

Every phase names its red-first acceptance test per the project's own
validate-before-scaling directive: each test must be seen failing against
the OLD code (or a deliberately broken variant) before the phase's change,
and passing after. Owner types follow the swarm precedent (`codex` for
crisp, loopback-free Go units; `claude` for judgment-heavy/`httptest`/e2e
work).

**P1. Durable campaign state + dry-run plan.** Owner: claude.

- Files: `internal/campaign/{campaign,store,derive}.go` + tests,
  `contract/vocab.json` additions, `cmd/commandem/contract_test.go`,
  `cmd/commandem/campaign.go` (`ls`/`show`/`new`), `cmd/commandem/week.go`
  (`week plan` read-only composition).
- Acceptance test: `TestCampaignPlanRespectsDependencyOrder` -- given a
  candidate set with a cross-project `DependsOn` edge, `week plan`'s output
  places the dependent Mission in a strictly later group than its
  dependency. RED before this phase: no `week plan` subcommand exists
  (compile failure); a deliberately broken variant that ignores
  `DependsOn` entirely passes trivially and must be shown failing this
  specific test. GREEN after: the test passes against the real dependency
  walk, and `TestCampaignStoreCreateLoadRoundTrip`/
  `TestCampaignVocabMatchesContract` (the swarm-store precedent) pass.
- Depends on: none (reads `roadmap`/`registry`/`saturate`'s existing
  functions; writes nothing yet).

**P2. Lane execution with receipts (durable workbenches, the
`WorktreeProvisioner` seam).** Owner: claude.

- Files: `cmd/commandem/orchestrate.go` (the `WorktreeProvisioner`
  interface + nil-default wiring, additive), `internal/campaign/dispatch.go`
  (the `conduct --assign --swarm-id --detach` composition), `internal/
  agents/runs.go`+`receipt.go` (`CampaignID`/`CampaignGroup` fields,
  additive/omitempty).
- Acceptance test: `TestCampaignLaneUsesDurableWorkbenchNotThrowawayWorktree`
  -- dispatch a single-lane group against a `COMMANDEM_CLAUDE_BIN`-pinned
  fake agent (the `TestWebChatLiveTurn` hermetic pattern) and assert the
  lane's working directory is a REGISTERED workbench project
  (`workbench.List` finds it) that SURVIVES after the turn completes, not a
  torn-down `internal/worktree` directory. RED before: `runAcrossProjects`
  unconditionally calls `worktree.Create`; this test fails against
  unmodified code. GREEN after: passes with the injected provisioner; existing
  `TestRunAcrossProjects*`/orchestrate tests stay green with a nil
  provisioner (no behavior change for `conduct`/`orchestrate`).
- Depends on: P1 (the dispatch composition needs `Lane`/`Group` shapes).

**P3. Quota-aware scheduling with a simulated reset and exhaustion.** Owner:
claude (the honesty-sensitive degrade logic) + codex (the pure gate
function, crisp spec).

- Files: `internal/campaign/quotaview.go` (`ProjectHeadroom`,
  provider-routed), `internal/campaign/schedule.go`
  (`ShouldDispatchGroup`, pure).
- Acceptance test (two, matching the Mission's own acceptance clause): (a)
  `TestShouldDispatchGroupHoldsOnFreshOverage` -- given a synthetic claude
  `AccountHeadroom{Exhausted:true, ResetAt: future}`, the gate holds the
  group; once the injected clock passes `ResetAt`, the SAME group is
  allowed. RED before: the function does not exist. (b)
  `TestShouldDispatchGroupDegradesHonestlyOnUnknownGemini` -- a gemini
  account with `Known:true, Exhausted:true` but a ZERO `ResetAt` must hold
  with a disclosed "unknown duration" reason, NOT be treated as healthy
  (the control the validate-before-scaling directive requires: a
  discriminating test must be able to FAIL the naive "treat unknown as
  fine" implementation). GREEN after both.
- Depends on: P1.

**P4. The integrator.** Owner: claude.

- Files: `internal/campaignintegrate/{integrate,suite}.go` + tests (real
  temp git repos, the `swarmmerge`-design precedent for using real `git`
  rather than mocks).
- Acceptance test: `TestIntegratorStacksAndSingleReruns` -- three lanes'
  branches in a scratch repo, one with a genuinely flaky test (fails once,
  passes on an identical rerun via a counter file) and one with a GENUINELY
  broken test (fails both times): the integrator lands the two
  non-conflicting, non-broken lanes' changes via ONE full-suite run plus
  exactly one rerun of the flaky leaf, and REFUSES to land past the broken
  lane's point in the stack, reporting it as `Conflicted` with the real
  failure (not attributed to the flaky one). RED before: the package does
  not exist. GREEN after, plus a control proving the single-rerun rule is
  real: a variant that reruns the WHOLE suite (not just the failed leaf)
  must be shown to pass the SAME fixture for the wrong reason (masking which
  leaf was flaky), so the test specifically asserts the rerun's `Scope`
  field names only the failed leaf.
- Depends on: P2 (lands lanes dispatched the P2 way).

**P5. The weekly planner UI (Home panel + inbox items) + the scheduler
folded into `runner`.** Owner: claude (Swift slot for the Home panel;
`runnerStep`'s `campaignTick` wiring is Go).

- Files: `cmd/commandem/runner.go` (`campaignTick`, additive phase),
  `cmd/commandem/week.go` (`"campaign"` key, additive), `cmd/commandem/
  inbox.go` (`CampaignID` + `"campaign"` kind), menubar `WeekPanel.swift`
  (or equivalent) + `WireVocab` additions + a snapshot case.
- Acceptance test: `TestRunnerStepDispatchesNextGroupOnlyAfterIntegration`
  -- a two-group campaign where group 0's swarm is already terminal and
  UNINTEGRATED: one `runnerStep` tick runs the integrator but does NOT
  dispatch group 1; a SECOND tick, after integration reaches `done`,
  dispatches group 1. RED before: `campaignTick` does not exist (group 1
  would need manual dispatch, or a naive implementation dispatches it
  immediately after the swarm finishes, skipping integration -- the test
  must fail against THAT naive variant specifically). GREEN after. Plus
  `TestCampaignSurvivesRunnerRestart` (section 8.2's acceptance clause): kill
  the runner process mid-group (simulated: drop the `Launcher` pid, leave
  the swarm record as-is), start a fresh `runnerStep`, and assert the
  campaign's re-`Derive`d status and the next action taken match what a
  continuously-running process would have done -- no manual repair needed.
- Depends on: P3, P4.

## 13. Honest limits (named, not silently dropped)

- **Per-lane-within-one-group routing override.** v1 ships group-level
  account/agent overrides only; true per-lane overrides inside one shared
  `conduct --assign` dispatch need a new `conduct --assign-account
  "<project>=<account>"`-style flag, explicitly deferred.
- **File-overlap-aware stacking order.** The integrator's conflict-avoidance
  heuristic (smaller diffstat first, defer on an observed rebase conflict)
  is reactive, not predictive; true ahead-of-time touched-file-overlap
  detection across lanes is a documented nice-to-have.
- **Automatic bisection of a real (non-flaky) stack failure.** The
  integrator reports a broken stack; it does not automatically narrow which
  lane caused it beyond "everything after the first failure point in stack
  order is unlanded." A `campaign integrate --bisect` follow-up is named,
  not built.
- **codex/gemini proactive headroom stays coarse.** A codex poll is a
  snapshot seconds stale by dispatch time; gemini's signal carries no
  duration at all. The reactive, per-turn layer (section 5.2, unchanged and
  already provider-neutral) is the real backstop against overspend on
  either provider, not the proactive gate.
- **Remote (Outpost node) campaign lanes are out of v1,** same as swarm's
  own "local surface only in v1" limit -- a node's `EnqueueRemote` still
  does not return a run id a campaign could track the way a local
  `AgentRun` does.
- **Not a new security boundary.** Every lane inherits the EXISTING floor
  (RiskyToolDenylist, per-agent sandbox parity, the documented best-effort
  wrapper leaks) unchanged. A campaign changes WHEN and HOW MANY turns run
  unattended; it changes nothing about what a single turn is permitted to
  do.
- **Reports are estimates.** Cost totals (per-lane, per-group, per-campaign)
  are the same flat-rate list-price estimate `tokens`/`cost`/swarm's own
  report already disclose, not an invoice.
- **A `--auto-integrate` campaign that is never checked can still silently
  accumulate `degraded` groups.** Nothing in this design pages the owner
  proactively beyond the existing inbox/notify surfaces picking up the
  `campaign` inbox kind -- a campaign run with `commandem notify`/the web
  push surface NOT configured relies on the owner checking Home or `queue`
  on their own cadence, same as every other unattended surface today.

## Owner decisions

```options
Auto-integrate by default (a group's passing lanes land automatically; the campaign only pauses on a real conflict or degraded result)
Manual integrate by default (the campaign dispatches groups unattended across quota resets, but always pauses for an explicit `campaign integrate --execute` before landing each group)
```

```options
Campaign noun as designed: `commandem campaign ...` for the durable record, `commandem week plan` as the proposal step that stages one
Fold everything under `week`: `commandem week plan|run|status`, no separate `campaign` noun
```

```options
Reuse the project's existing `tags` mechanism for resource-class gating (e.g. tag a project `native-build`; no new commandem.toml schema)
Add an explicit `commandem.toml` `[campaign] resource_class = "..."` field per project instead
```

```options
Ship P1-P3 (durable plan + dry-run + quota gate) before any lane actually dispatches, and review before building P4/P5
Build straight through all five phases before the first live review
```
