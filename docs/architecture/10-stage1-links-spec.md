# 10. Stage 1 "Links": build spec

Read from `$HOME/Code/worktrees/commandem-claude-2`, branch `agent/claude-2`, tip `af7e127fb`
(batch 16 still landing; the tip moved from `0de62574a` while I read, with no change to the files below).
Line numbers are for that tip. Anchor on the function name when a line has moved.
`C/` = cmd/commandem, `I/` = internal, `S/` = the support dir. The repo was not edited.

Grades used throughout: PROVEN = I read the line or ran the read-only command today. ASSUMED = follows
from what I read, not run. Nothing here was compiled or tested.

## 0. What the data says first (it changes the plan)

Measured today on the owner's real stores (read-only script over `S/receipts.jsonl*`, `S/agents.json`,
`S/runs_archive.jsonl`):

| Fact | Number | Grade |
|---|---|---|
| Receipts, all segments | 503 (449 autopilot, 44 runner, 6 orchestrate, 4 conduct) | PROVEN |
| Receipts with `run_id` | 169 / 503 | PROVEN |
| Receipts with no `run_id`, by kind | 334, every one `autopilot` | PROVEN |
| Receipts since 2026-11-05 with `run_id` | 15 / 15 | PROVEN |
| Receipts since 2026-11-05 with `mission_ref` | 1 / 15 | PROVEN |
| Live runs with `mission_ref` | 5 / 19 | PROVEN |
| Archived runs with `mission_ref` | 0 / 228 | PROVEN |
| Live terminal runs with a receipt | 18 / 19 | PROVEN |
| Archived runs with a receipt | 125 / 228 | PROVEN |
| Live runs whose project has a lane-style name | 14 / 19 (`Commandem-codex-chatfix` 8, `McBotem-codex` 3, three `*-codex-media`) | PROVEN count; that each is a registered workbench is ASSUMED from the name |

Three consequences.

1. **The receipt-to-run link is already fixed for new rows.** All eleven `AppendReceipt` sites pass `RunID`
   today. The 334 unlinked rows are bare-autopilot receipts from before autopilot registered a run
   (`C/autopilot.go:687-698`). "Mandatory run id" is therefore a backstop plus a test, not a rewrite of eleven sites.
2. **The Mission link is the real gap, and autopilot is where it is.** 89% of receipts are autopilot and almost
   none pass `--mission`. Every site already copies `run.MissionRef` onto the receipt; the value is missing at launch.
3. **Most runs are on workbench projects, and a workbench run cannot name its base project's Mission today.**
   `resolveMissionRefFlag` (`C/missionflag.go:39-60`) refuses a ref whose project is not the target project, so a run
   on `Commandem-claude-1` must say `Commandem-claude-1@m-...`, and that string never joins to `Commandem`'s Mission.
   `week.go:236` (`sessiongraph.NormalizeMissionRef`) also requires receipt project == ref project. So the join key
   for "runs under this Mission" cannot be `mission_ref`. It must be (`base_project`, `mission_id`). PROVEN by reading.

## 1. Inventory: every site that creates a run, finishes a run, or writes a receipt

### 1a. Receipt writers (all eleven; `I/agents/receipt.go:242` is the only appender)

| Site | Path | Sets `RunID` | Sets `MissionRef` | Missing after this stage's central stamp |
|---|---|---|---|---|
| `C/runner.go:732` (`planFor` defer, kind `runner-plan`) | runner plan turn, only when cost > 0 | yes | yes | nothing at the site |
| `C/runner.go:964` | runner plan failed | yes | yes | nothing |
| `C/runner.go:1149` | runner execute failed | yes | yes | nothing |
| `C/runner.go:1185` | runner outcome gate not passed | yes | yes | nothing |
| `C/runner.go:1209` | runner `--verify` failed | yes | yes | nothing |
| `C/runner.go:1242` | runner done | yes | yes | nothing |
| `C/agentq.go:378` (`executeRun`) | `approve --run` failed | yes | yes | nothing |
| `C/agentq.go:395` (`executeRun`) | `approve --run` done | yes | yes | nothing |
| `C/autopilot.go:1036` | autopilot finish | `steerRunID()`, EMPTY if the store failed to load (`:680`, `:693` discard the error) | yes (`:1076`) | orphan backstop (2c) |
| `C/orchestrate.go:640` | single-project orchestrate, per sub-task | yes | from the stored run (`:637`) | nothing |
| `C/orchestrate.go:1696` (`runAcrossProjects`) | orchestrate `--goal`, conduct, `swarm run`, recipe fan-out, op dispatch | yes | from the stored run (`:1694`) | nothing; note this site does not copy `Posture` (the `:640` site does). Not this stage's bug; report it to the batch-16 lane |

No receipt carries: an id of its own, the base project, the worktree, the Mission id, the "explicit none"
choice, the writing binary, or the parent run. PROVEN (struct read, `I/agents/receipt.go:59-216`).

### 1b. Run creation sites

| Site | Verb | Mission today | Reserved file |
|---|---|---|---|
| `C/agentq.go:680-697` (`cmdEnqueue`) | `enqueue <project>`; also what `launch --via enqueue` delegates to | `--mission` honoured (`:620`) | yes |
| `C/agentq.go:742` (`enqueueManaged`) | `enqueue <managed-surface>:<project>` | `--mission` REFUSED (`:544-546`) | yes |
| `C/agentq.go:821` (`enqueueMany`) | `enqueue --tag/--group` | `--mission` REFUSED (`:508`) | yes |
| `C/orchestrate.go:1736-1776` (`registerFleetRun`) | one choke point for: bare autopilot (`C/autopilot.go:693`), orchestrate tasks (`:451`), and every `runAcrossProjects` worker (`:1360`): orchestrate `--goal`, conduct, `swarm run` (`C/swarm_template.go:619`), recipe fan-out (`C/recipe.go:336`), op lanes (`C/op_dispatch.go:114`) | `o.missionRef`; op lanes pass `lane.MissionRef` (`C/op_dispatch.go:95`); swarm and recipe pass nothing | yes |
| `C/agentretry.go:125-136` (`retryRunFrom`) | `retry --run` | **dropped**: the new run copies gate, role, cap, limits, but not `MissionRef`. A real bug | no |
| `C/saturate.go:208` | `saturate --stage` | none, although each proposal is derived from a Mission (`:77` keeps only the title) | no |
| `C/handoff.go:132`, `C/assist.go:54`, `C/design.go:128`, `C/issue.go:108` | `handoff`, `assist`, `design`, `issue` | none, no flag | no |
| `C/triggers.go:388` (`enqueuePlanTask`) | trigger rule `enqueue` action | none | no |
| `C/nudge.go:275` | `nudge --watch` only; a one-shot nudge creates no run | none | no |
| `C/private_demo.go:288` | demo fixture | none | no |
| Fleet-node enqueue (`fleet.EnqueueRemote`) | `enqueue <node>:<project>` | no local run; `--mission` refused (`C/agentq.go:563`) | yes |

### 1c. Terminal transitions that write NO receipt

| Site | What ends | Receipt |
|---|---|---|
| `C/agentkill.go:192`, `I/agents/runs.go:510`, `C/swarm_control.go:113`, `C/swarmlaunch.go:322` | `kill`, swarm kill | none |
| `I/agents/runs.go:100` (`reconcileStale`) | worker pid gone | none |
| `C/runner.go:561-705`, `:830`, `:1111` | runner fails before or between turns (project gone, limits, relay, budget, context checkpoint) | none |
| `C/agentq.go:213-261` | `approve --run` fails before the turn | none |
| `C/runner.go:435`, `:487` (`runnerExecuteManaged`) | managed run marked failed, or marked done at session CREATION | none. The hosted session's end is never recorded locally. The run id does reach the session (`execsurface.MetadataRunIDKey`, `:461`) |
| `C/nudge.go:382`, `:397`, `:452` | `nudge --watch` | none |
| `C/verbs.go:1685-1830`, `:1833-1970` | `ask` and `approve <pattern>` (the per-project `State` path) | no run record and no receipt at all |
| `C/chat.go`, `I/agents/chat.go`, `I/agents/agentproxy.go`, `C/web_chat.go` | chat turns (app, CLI, web) | no run, no receipt |
| `C/chat_checks.go` | chat checks | no receipt |

Decision 3 holds for these: a killed or reconciled run is described by its run fields (`phase`, `reason`,
`ended_at`). This stage does not add receipts on those paths. It COUNTS them (section 6) so the gap is visible.

## 2. Schema changes (additive only)

### 2a. `AgentRun` (`I/agents/runs.go`, after `MissionRef` at `:312`)

```go
// Link fields (stage 1). All additive/omitempty; absent means UNKNOWN (an older run), never "none".
MissionID     string `json:"mission_id,omitempty"`      // bare "m-xxxxxxxx"; with BaseProject, the Mission join key
MissionBasis  string `json:"mission_basis,omitempty"`   // flag | none | inherited | planned ; "" = not asked
BaseProject   string `json:"base_project,omitempty"`    // registered project that owns the Missions
Worktree      string `json:"worktree,omitempty"`        // registered workbench project name when Project is a lane; "" on the base
BaseBasis     string `json:"base_basis,omitempty"`      // git | name | self | unregistered
ParentRunID   string `json:"parent_run_id,omitempty"`   // COMMANDEM_RUN_ID seen by the process that created this run
BinaryVersion string `json:"binary_version,omitempty"`  // resolveVersion() of the creating binary
BinaryCommit  string `json:"binary_commit,omitempty"`   // full vcs.revision of the creating binary, "" if not embedded
StartCommit   string `json:"start_commit,omitempty"`    // `git rev-parse HEAD` in the project's working_dir at creation
```

`mission_ref` keeps its exact current form and meaning (`<run project>@m-id`). Nothing that reads it changes.
`WorktreePath` / `WorktreeBranch` (the throwaway run worktree) are unrelated and unchanged.

### 2b. `Receipt` (`I/agents/receipt.go`, next to `RunID` at `:140`)

```go
ReceiptID     string `json:"receipt_id,omitempty"`     // "rc-<unix>-<12 hex>", minted in AppendReceipt
RunOrphan     bool   `json:"run_orphan,omitempty"`     // true when AppendReceipt had to mint RunID (no run record exists)
MissionID     string `json:"mission_id,omitempty"`
MissionBasis  string `json:"mission_basis,omitempty"`
BaseProject   string `json:"base_project,omitempty"`
Worktree      string `json:"worktree,omitempty"`
ParentRunID   string `json:"parent_run_id,omitempty"`
BinaryVersion string `json:"binary_version,omitempty"` // the binary that WROTE the receipt
BinaryCommit  string `json:"binary_commit,omitempty"`
StartCommit   string `json:"start_commit,omitempty"`
```

Key is `receipt_id`, not `id`: `ReceiptJSON` in `menubar/.../ReceiptsView.swift:954-996` has a computed `id` and
two other Swift `Receipt` decoders exist (`ios/Sources/Models.swift:362`). A distinct key cannot collide. PROVEN
for the macOS struct; the iOS struct was not read.

### 2c. Where the fields are written: two choke points, not eleven sites

This is the main design choice. Stamp centrally so no caller can forget, and so the four reserved files are
barely touched.

**`Store.PutRun` (`I/agents/runs.go:420`), new file `I/agents/links.go`:**

- Before `s.mutate`: if `r.BaseProject == ""`, `r.Node == ""` and the phase is not terminal, call
  `workbench.ResolveBase(r.Project)` and set `BaseProject`, `Worktree`, `BaseBasis`, `StartCommit`. Never under the
  flock (it runs git). Skipped for terminal phases so `kill` never waits on git. Always sets `BaseProject`
  (falls back to the project itself), so it runs once per run.
- If `r.MissionID == ""` and `r.MissionRef` parses, set `MissionID` from it (pure).
- Inside the `mutate` closure, only when `s.runs[r.RunID] == nil` (a new run): set `BinaryVersion`, `BinaryCommit`,
  and `ParentRunID = os.Getenv("COMMANDEM_RUN_ID")` when non-empty and different from `r.RunID`. Pure memory.

**`AppendReceipt` (`I/agents/receipt.go:242`), before `store.Lock`:**

1. `ReceiptID` minted if empty. `BinaryVersion` / `BinaryCommit` set.
2. `RunID == ""`: set `RunID = NewRunID()`, `RunOrphan = true`, `log.Warnf`. The row is still written. A refusal
   would lose the audit row, because most callers discard the error (`_ = agents.AppendReceipt`).
3. Otherwise read the run (`LoadStoreReadOnly().GetRun(r.RunID)`; one 450 KB parse per receipt) and fill any
   EMPTY link field from it. Never overwrite a value the caller set.
4. `BaseProject` still empty: `workbench.ResolveBase(r.Project)`. `MissionID` still empty and `MissionRef` parses: derive.

Build stamp: `agents.SetBuildStamp(version, commit string)` called from a new `C/buildstamp.go` `init()` using
`resolveVersion()` (`C/version.go:36`) and the `vcs.revision` setting. A `go test` binary has neither, so tests see
`"dev"` and `""`; the test sets the stamp explicitly.

### 2d. Deriving base project and worktree: `workbench.ResolveBase`

New file `I/workbench/lineage.go` (same package as `guard.go`, so it reuses the unexported `commonDir`,
`gitToplevel`, `resolvePath`, and `PrimaryDir` from `git.go:54`). `I/agents` already imports `I/workbench`.

```go
type Base struct{ Project, Worktree, Basis, HeadCommit string }
func ResolveBase(project string) Base            // loads the registry
func resolveBaseIn(project string, configs []registry.ProjectConfig) Base   // testable core
```

Rule, in order:

1. Project not in the registry (or a `<node>:<project>` form): `{Project: project, Basis: "unregistered"}`.
2. `top = gitToplevel(cfg.WorkingDir)`, `primary = resolvePath(PrimaryDir(cfg.WorkingDir))`. `PrimaryDir` is the
   first `git worktree list` entry, i.e. the checkout that owns the shared common dir `guard.go` compares.
3. `top == primary`: the project is its own base. `{Project: project, Basis: "git"}`.
4. Otherwise find the registered NON-lane project (`!IsLaneProject`) whose `resolvePath(WorkingDir) == primary`,
   and confirm `commonDir` is equal on both sides. Found: `{Project: thatName, Worktree: project, Basis: "git"}`.
5. Git failed, or no registered project sits at the primary: fall back to the existing name rule
   `NormalizeProject` (`base.go:47`). Different result: `{Project: base, Worktree: project, Basis: "name"}`.
6. Else `{Project: project, Basis: "self"}`; if `IsLaneProject` is true, also set `Worktree: project` so an
   orphan lane is visible as a lane with no base.

Fail open everywhere, like `guard.go`. `HeadCommit` is `git rev-parse HEAD` in `cfg.WorkingDir`, `""` on failure.

### 2e. Child environment: `COMMANDEM_RUN_ID`

The id cannot be set with `os.Setenv`: one orchestrate or conduct process runs several workers at once.
It rides the context, following the existing `agents.WithRunBudget` precedent (`I/agents/runbudget.go:40-50`).

- New `I/agents/runctx.go`: `WithRunID(ctx, id) context.Context`, `RunIDFrom(ctx) string`,
  `withRunIDEnv(env []string, ctx) []string` (REPLACES any inherited `COMMANDEM_RUN_ID`; when ctx has none, the
  inherited value is left alone so a nested `commandem ask` inside a run still names its parent).
- Spawn sites that add it, all already holding `ctx`: `I/agents/agents.go:1598` (claude, `runClaudeTurnLockedAt`),
  `I/agents/agentproxy.go:1008` (codex/gemini/local resume-per-turn), `I/agents/antigravityapproval.go:621`.
  The interactive chat main turn is deliberately not touched (section 4).
- Callers that attach it:
  - `C/agentq.go:1920` `withRunBudget`: attach `agents.WithRunID(ctx, run.RunID)` first, then the budget as today.
    This one edit covers `approve --run` (`:199`) and the runner (`C/runner.go:628`), plan and execute turns both.
  - `C/orchestrate.go:560` and `:1542`: `autopilot.Run(agents.WithRunID(ctx, rec.RunID), ...)`.
  - `C/autopilot.go:910`: `autopilot.Run(agents.WithRunID(ctx, steerRunID()), ...)`.
  - `C/nudge.go`: wrap the ctx passed to the watch loop's turn when `runRecord != nil`.
- `I/support/dotenv.go:297-310` `escalationVars`: add `COMMANDEM_RUN_ID`, so the agent-writable support-dir `.env`
  cannot plant a run id.
- Honesty note for the doc comment: the variable is attribution, not authority. An agent can unset or change it,
  the same class as `COMMANDEM_AGENT_RUN`.

ASSUMED: `autopilot.Run` hands its ctx (or a child of it, `I/autopilot/autopilot.go:417-418`) to every turn, and the
engine seam (`C/engine_turn.go`) forwards it to the adapters. The slice 3 test proves or refutes this.

### 2f. Schema versions

- `agents.json` stays at `storeSchemaVersion = 2` (`I/agents/agents.go:162`). No bump. Every additive run field
  since phase 15b did the same (`MissionRef`, `Posture`, `Kind`: their comments say "no schema bump").
- This means the ceiling does NOT protect the new fields: an older binary's `mutate` reloads every run into its
  own struct and saves, dropping keys it does not know (`I/agents/agents.go:541-559`). PROVEN by reading. The one
  long-lived old writer that matters is `commandem runner`, which is excluded from binary-swap self-exit.
- Why no bump anyway: a bump makes every older process refuse ALL writes, including `kill`'s phase write and a
  running runner's `PutRun`. That converts a recoverable loss of link fields into stuck runs.
- Why the loss is tolerable: the receipt is append-only and written by the binary that ran the work, so its
  fields cannot be stripped. `base_project`, `worktree` and `mission_id` are re-derivable (from `project` and
  `mission_ref`, both old fields). Only `mission_basis = none`, `parent_run_id` and the run's stamps can be lost,
  and only for a run an old binary wrote between creation and finish. Section 6 makes that visible: such rows
  count as unlinked and are named.
- `receipts.jsonl` gets no version field. It is append-only with no read-modify-write, so there is no write-back
  to guard. `receipt_id` present/absent already separates link-aware rows from legacy rows.
- `runs_archive.jsonl` stores whole `AgentRun` JSON (`I/agents/archive.go:57`), so new fields follow for free. ASSUMED
  (function signature read, body not).

## 3. "A Mission or an explicit none"

### 3a. One helper, `C/missionflag.go` (not a reserved file)

```go
type missionChoice struct{ Ref, ID, Basis string }   // Basis: "flag" | "none" | ""
func resolveMissionChoice(cmd *cobra.Command, cfg registry.ProjectConfig, verb string) (missionChoice, error)
```

- `--mission X` and `--no-mission` together: error, exit 2.
- `--mission X`: accept `m-xxxxxxxx` (bare), `<target>@m-id`, `<target>#n`, and NEW `<base>@m-id` where base is
  `workbench.ResolveBase(cfg.Name).Project`. Resolve against the target's manifest first, then the base's. Stored:
  `Ref = <target>@m-id` when the target's manifest has it, else `<base>@m-id`; `ID = m-id`; `Basis = "flag"`.
  `launch`'s own bare-id shim (`C/launch.go:174-176`) can then be deleted; do it only if `launch_test` stays green.
- `--no-mission`: `Basis = "none"`.
- Neither: `Basis = ""` and ONE stderr line:
  `commandem: <verb>: no Mission given. Pass --mission <id> or --no-mission; this run will show as "not linked".`
  Suppressed under `--json` only if stderr noise breaks a consumer; default is to print it (stderr is diagnostic).
- Neither, with `COMMANDEM_REQUIRE_MISSION=1` or the new pref `require_mission = true`: refuse, exit 2, same text
  ending "refusing because require_mission is on". Default off. This is the switch the owner flips later (Q1).

`resolveMissionRefFlag` and `resolveDispatchMissionRefFlag` stay as thin wrappers so untouched callers compile.

### 3b. Per verb

| Verb | Change | Legacy caller (no flag) | Why |
|---|---|---|---|
| `launch` | none. Already requires `--mission` (`C/launch.go:82`) and always passes `--mission <ref>` to `enqueue`/`autopilot` (`:366`) | n/a | already the strict front door |
| `autopilot`, `enqueue` (single project), `orchestrate`, `conduct` | add `--no-mission` (`C/cobracmd.go:689, 867, 887, 927`); use the helper; set `MissionID`/`MissionBasis` on the run (enqueue struct at `C/agentq.go:696`; `acrossRunOpts` gains `missionID`, `missionBasis`, set in `registerFleetRun` `:1768`) | WARN, run proceeds | The verb names appear as string literals in 5, 13, 3 and 6 app source files (a grep, not a call-site count), the web `/api/dispatch` enqueue (`C/web.go:1406-1416`), triggers, and most of 203 e2e files, none passing a Mission. Refusing breaks all of them on day one |
| `orchestrate` / `conduct` over several projects | `--no-mission` accepted; `--mission` still needs exactly one project (`C/missionflag.go:65`) | WARN once | a per-project Mission map is new design, not this stage |
| `enqueue --tag/--group`, `enqueue <managed>:<p>`, `enqueue <node>:<p>` | accept `--no-mission`; `--mission` stays refused as today | no warning | they cannot carry one yet; warning would be noise with no fix |
| `swarm run`, `recipe run --all/--group/--tag` | add both flags, passed to `acrossRunOpts.missionRef` / `orchestrateAcrossOpts.missionRaw` | WARN once | they reach `registerFleetRun` with nothing today |
| `op start` | none. Lanes carry `lane.MissionRef`; set `Basis = "planned"` in `C/op_dispatch.go:95` | n/a | planned from Missions by construction |
| `saturate --stage` | keep the Mission id in `satProposal`, set `MissionRef`/`MissionID`, `Basis = "planned"` (`C/saturate.go:77, 208`) | n/a | the Mission is known and thrown away today |
| `retry --run` | copy `MissionRef`, `MissionID`, set `Basis = "inherited"` (keep `none` as `none`) (`C/agentretry.go:125`) | n/a | fixes the dropped link |
| `handoff`, `design`, `issue` | add both flags via the helper | WARN | staged work that normally serves a Mission |
| `assist` | add both flags | no warning | a help request is not Mission work by default; stays "unknown" unless told |
| `nudge --watch` | add both flags | no warning | it continues a session; the session's Mission is not known here |
| trigger `enqueue` action, `private_demo` | none | no warning | no human at the call; shows as unknown, which is true |
| `approve --run`, `runner` | none | n/a | they execute an existing run and inherit its fields |

No verb prompts. No verb guesses a Mission (no inheritance from a parent run, no "current now Mission").
A wrong link is worse than an honest unknown.

## 4. Chat receipts: not in this stage

Recommendation: **no per-turn chat receipt now. Record one row per chat SESSION in the stage that brings chat
checks (2a), written to its own file, not `receipts.jsonl`.**

Reasons, with grades.

- Volume against the current reader. `RecentReceiptsStrict` opens and parses EVERY archive segment on every call,
  even for `n = 200` (`I/agents/receipt.go:308-352`), and the inbox calls it on each refresh. Receipts today grow by
  about 500 rows in two months. Per-turn chat rows would add that much in days and slow every reader. PROVEN for
  the reader; the chat turn rate is ASSUMED (no local count exists).
- A chat turn has no run record, so it cannot satisfy this stage's own rule (mandatory `run_id`) without inventing
  runs for chat, which is a design decision about what a chat session IS (owner memory: chat is the main function).
- Cost of touching it: `I/agents/chat.go` is 3,537 lines holding one persistent claude process, plus
  `I/agents/agentproxy.go` for three other engines and `C/web_chat.go` (1,976 lines) for the phone. Four transports,
  each with its own `result` event shape. That is its own slice with its own soak run, not a rider on Links.
- Incognito chat promises no Commandem artifacts (`I/agents/chat.go:1812-1819` per 04). A receipt writer in the chat
  path needs that rule designed first.

What stage 1 does for chat: nothing in code. `doctor --links` prints a fixed line,
`not recorded yet: chat turns, ask/approve <project>, one-shot nudge, managed session ends`, so the hole is stated
on the same screen as the number. This departs from 04's stage-1 row ("receipts for chat checks and nudge"):
nudge `--watch` gets its receipt here (slice 5); chat checks move to 2a with the verification record. See Q3.

## 5. Slices (each passes alone; order matters inside lane A)

Lane A owns `C/agentq.go`, `C/runner.go`, `C/autopilot.go`, `C/orchestrate.go` and `I/agents`. Lane B touches
none of those. Every slice ends with `go build ./... && go vet ./... && go test` on the packages it changed,
plus the named tests, shown failing first.

| # | Lane | Change | Files | New unit test (red before, green after) | e2e case (`test/e2e`) |
|---|---|---|---|---|---|
| 0 | **B, start now** | The instrument first. `I/linkcoverage` (pure: decodes rows by JSON key with its own small struct, so it does not need slices 1-4 to compile); `doctor --links [--json]`; one line in plain `doctor`; `links` key in `doctor --json` | new `I/linkcoverage/*.go`, new `C/doctor_links.go`, `C/doctor.go` (flag read near `:402`, map key near `:540`, one print), `C/cobracmd.go` (one flag) | `TestCoverageRedControl`, `TestCoverageGreenControl`, `TestCoverageEpochIsFirstLinkAwareReceipt`, `TestCoverageNeverCountsDeclaredNoneAsMissionLinked` | `links_coverage_test.go`: `TestDoctorLinksNamesUnlinkedRows` (the section 6 fixture written into the temp support dir; asserts 50%, the two named rows, exit code unchanged) |
| 1 | A | Receipt id, binary stamp, orphan backstop | `I/agents/receipt.go`, new `I/agents/links.go`, new `C/buildstamp.go` | `TestAppendReceiptMintsIDAndStampsBinary`, `TestAppendReceiptWithoutRunIDIsMarkedOrphan`, `TestAppendReceiptKeepsCallerSuppliedID` | `links_receipt_test.go`: `TestAutopilotReceiptCarriesIDRunAndBinary` (fake claude; read `receipts.jsonl`; `receipt_id`, `run_id`, `binary_version` non-empty, `run_orphan` absent) |
| 2 | A | Base project and worktree on runs and receipts | new `I/workbench/lineage.go`, `I/agents/runs.go` (`PutRun`), `I/agents/links.go`, `I/agents/receipt.go` (backfill from the run) | `TestResolveBaseWorkbenchResolvesToPrimaryProject` (real git repo + `git worktree add`, both registered), `TestResolveBaseFallsBackToNameRuleWithoutGit`, `TestResolveBaseUnregisteredIsSelf`, `TestPutRunStampsBaseOnceAndSkipsTerminal`, `TestAppendReceiptBackfillsLinksFromRun` | `links_workbench_test.go`: `TestWorkbenchRunCarriesBaseProject` (`workbench new`, `enqueue <base>-<agent> ... --no-mission` after slice 4, plain before; `queue --json` shows `base_project` = base and `worktree` = lane) |
| 3 | A | `COMMANDEM_RUN_ID` in the child, `parent_run_id` | new `I/agents/runctx.go`, `I/agents/agents.go:1598`, `agentproxy.go:1008`, `antigravityapproval.go:621`, `I/support/dotenv.go`, `C/agentq.go:1920`, `C/orchestrate.go:560, 1542`, `C/autopilot.go:910`, `C/nudge.go` | `TestWithRunIDEnvReplacesInherited`, `TestClaudeChildEnvCarriesRunID` (fake binary via `COMMANDEM_CLAUDE_BIN` writes its env to a file), `TestDotenvCannotSetRunID`, `TestPutRunRecordsParentRunIDFromEnv` | `links_child_env_test.go`: `TestChildSeesItsOwnRunID` (fake claude writes `$COMMANDEM_RUN_ID` to a file; equals the run id in `queue --json`) and `TestFanoutChildrenSeeDifferentRunIDs` (orchestrate, two tasks, `--fanout 2`: two distinct ids, each matching its run). The second is the control that fails if anyone "simplifies" to `os.Setenv` |
| 4 | A | Mission choice on the four main verbs; `mission_id`, `mission_basis`; `require_mission` | `C/missionflag.go`, `C/cobracmd.go`, `C/agentq.go` (`:457, :620, :696`), `C/autopilot.go` (`:94-107, :693`), `C/orchestrate.go` (`:81, :192, :870, :1220, :1768`), `C/conduct.go:44-122`, `C/prefs.go` | `TestResolveMissionChoiceTable` (bare id, target ref, base ref on a lane, both flags, neither, neither + require), `TestRegisterFleetRunCarriesMissionIDAndBasis` | `links_mission_choice_test.go`: `TestMissionOrExplicitNone`: `--mission` gives `mission_id`; `--no-mission` gives `mission_basis:"none"`; neither exits 0 WITH the stderr line and no basis; both exits 2; neither + `COMMANDEM_REQUIRE_MISSION=1` exits 2 and creates no run. Extend `dispatch_mission_ref_test.go` with a lane target accepting the base ref |
| 5 | B (after 4) | Secondary verbs | `C/agentretry.go`, `C/saturate.go`, `C/handoff.go`, `C/assist.go`, `C/design.go`, `C/issue.go`, `C/swarm_template.go`, `C/recipe.go`, `C/op_dispatch.go:95`, `C/nudge.go` (flags + one receipt helper for its three ends), `C/cobracmd.go` | `TestRetryKeepsMission` (fails today), `TestSaturateStagesMissionRef`, `TestNudgeWatchWritesReceipt` | `links_secondary_test.go`: `TestRetryRunKeepsMission`, `TestHandoffNoMissionIsExplicit` |
| 6 | B (after 2) | Display. `debrief`: a `Linked to:` line and `links` object (Mission / "no Mission, by choice" / "not linked"; base project and lane); `queue --receipts` text shows the same three words. `queue --json` needs no code (`runJSON` embeds `AgentRun`, `C/agentq.go:952`), only a test. `contract/vocab.json` gains `mission_basis` | `I/debrief/debrief.go`, `render.go`, `C/agentq.go` receipts text ONLY IF lane A has landed slice 4; else defer that half | `TestDebriefLinksThreeStates`, `TestQueueJSONExposesLinkFields`, Go vocab test | extend `debrief_test.go`: a no-Mission run reads "not linked", never blank |
| 7 | either | Docs and roadmap: CLAUDE.md verb index (`--no-mission`, `doctor --links`, `COMMANDEM_RUN_ID`), `docs/known-limitations.md` (chat/ask/managed write no receipt), the Mission's roadmap entry with the before/after coverage number | docs only | `TestEveryVerbDocumented` stays green | none |

Slice 0 before anything else is deliberate: the number exists before the change, so the change is measured. On
today's real store it should read "no link-aware receipts yet; all time: run 169 of 503, Mission 4 of 503".

## 6. The `doctor` coverage metric

Unit: one receipt row. Source: `agents.RecentReceiptsStrict(0)` (all segments) plus `ListRuns` and
`RecentArchivedRuns` for the run-side count. Read-only, no network, never changes `doctor`'s exit code.

**Epoch.** The `finished_at` of the earliest receipt that has a `receipt_id`. Rows before it are legacy and are
reported only in the all-time line. Rows after it ALL count, including rows with no `receipt_id` (those were
written by an older binary after links shipped, which is exactly what should be caught). No epoch yet: say so.

**A row is linked when all five hold:**

| Check | Reason code when it fails |
|---|---|
| `receipt_id` non-empty | `no_receipt_id` |
| `run_id` non-empty and `run_orphan` false | `no_run` |
| `mission_id` non-empty, OR `mission_basis == "none"` | `no_mission_choice` |
| `base_project` non-empty | `no_base_project` |
| `binary_version` non-empty | `no_binary_stamp` |

**Output (text):**

```
links: 2 of 4 receipts since 2026-11-13 are linked (50%).
       Mission 1, no Mission by choice 1, not linked 2. All time: run 169 of 503, Mission 4 of 503.
       1 run finished with no receipt (killed 1).
       not recorded yet: chat turns, ask/approve <project>, one-shot nudge, managed session ends.
```

"Mission" and "no Mission by choice" are always printed separately, so `--no-mission` cannot raise the Mission
number. `doctor --links` lists each unlinked row: `finished_at  project  kind  run_id-or-dash  reasons`.
`--json` key `links`: `{epoch, total, linked, mission, declared_none, unlinked, all_time{total,run,mission},
runs_without_receipt[{run_id,project,kind,phase}], unlinked_rows[{receipt_id,run_id,project,kind,finished_at,
reasons[]}], not_recorded[]}`, row lists capped at 50 with a `truncated` count.

**Red control (the fixture for `TestCoverageRedControl` and the e2e case).** `receipts.jsonl` with five rows:

| Row | Content | Expected |
|---|---|---|
| E | 2026-01-01, no `receipt_id`, no `run_id` | before the epoch; all-time only |
| A | epoch row: every field, `mission_id` set | linked, Mission |
| B | every field, `mission_basis:"none"`, no `mission_id` | linked, by choice |
| C | every field except Mission (no `mission_id`, no basis) | unlinked: `no_mission_choice` |
| D | later than A, `run_id` only (an old binary's row) | unlinked: `no_receipt_id`, `no_mission_choice`, `no_base_project`, `no_binary_stamp` |

plus `agents.json` with one `killed` run that has no receipt. Must read: 2 of 4 (50%), Mission 1, by choice 1,
C and D named with exactly those reasons, 1 run without a receipt, all-time Mission 1 of 5. The green control is
rows A and B only: 100%, empty unlinked list. A third case asserts that changing B to `mission_basis:"flag"` with
no `mission_id` makes it UNLINKED (a basis without an id is not a link).

## 7. Risks, and what reading could not verify

| # | Item | Grade |
|---|---|---|
| 1 | An older binary's write to `agents.json` strips the new run fields (2f). The runner is the likely one | PROVEN mechanism; frequency unknown |
| 2 | `PutRun` now runs git (2 to 3 calls, once per run) before the flock. Could slow `enqueue --tag` over many projects or surprise a test that counts subprocesses | ASSUMED acceptable; measure in slice 2 |
| 3 | Tests comparing whole `AgentRun` or receipt JSON may break once `base_project` / `binary_version` appear. 45 test call sites use `AppendReceipt`; I did not read them | NOT VERIFIED |
| 4 | Whether ctx reaches every adapter spawn through `C/engine_turn.go` and `autopilot.Run` | ASSUMED; slice 3's e2e is the proof |
| 5 | goose, grok, muse, ACP and local-tool spawn paths: I found three sites that set `COMMANDEM_AGENT_RUN=1`. An engine that spawns elsewhere will not get the run id | NOT VERIFIED; slice 3 should grep every `exec.Command` under `I/agents` |
| 6 | `StartCommit`/`BinaryCommit` are my reading of "binary and commit stamp"; 03 says only "no binary/commit stamp on runs" | INTERPRETATION (Q4) |
| 7 | Accepting `<base>@m-id` on a lane when the lane's manifest copy lacks that Mission stores a ref whose project differs from the run's project. `debrief` handles that (`I/debrief/debrief.go:236-240`); `week.go:236` will drop it from its join until it reads `mission_id` | PROVEN for the two readers named; others not traced |
| 8 | Gate binding in a lane compares `contract.Project` to the lane's name (`I/roadmap/roadmap.go:665`), so a tracked gate reads as failed inside a workbench. Outside this stage, but it will look like a Links bug | PROVEN line, effect ASSUMED |
| 9 | The Swift `WireVocabTests` may reject an unknown `mission_basis` key in `contract/vocab.json` | NOT VERIFIED; slice 6 runs it |
| 10 | iOS `Receipt` decoder (`ios/Sources/Models.swift:362`) and the web client with new receipt keys | NOT READ |
| 11 | Batch 16 is still landing in these files; `C/orchestrate.go:1696` already differs from `:640` (no `Posture`). Lane A must rebase before slice 1 and re-check section 1's lines | PROVEN drift exists |
| 12 | The warning line on stderr could trip an app surface that treats any stderr as failure | NOT VERIFIED; check the 27 Swift files that call these verbs |
| 13 | Coverage will read low for weeks even when the code is right, because the app and scripts do not pass a Mission yet. That is the metric working, not failing | by design |

## 8. Open questions for the owner (recommendation first)

1. **When does "no Mission given" become a refusal?** Recommended: stay on warn; flip `require_mission` on once
   `doctor --links` shows the app and web launch paths passing a choice and coverage holds above 90% for a week.
   Alternative: refuse now for `autopilot` only (89% of receipts), accept that scripts break today.
2. **Bump the `agents.json` schema to 3?** Recommended: no. A bump makes an old runner and an old `kill` refuse
   every write; the link fields that matter live on the receipt or can be re-derived. Alternative: bump and accept
   stuck runs during a mixed-binary window.
3. **Chat.** Recommended: no chat receipt in stage 1; one row per chat session, in its own file, designed with
   chat checks in stage 2a. Alternative: per-turn rows now, which needs the receipt reader fixed first.
4. **What "commit stamp" means.** Recommended: both, as specified: the commandem build (`binary_commit`) and the
   project's HEAD when the run started (`start_commit`). Alternative: build only.
5. **Should a child run inherit its parent run's Mission?** Recommended: no; record `parent_run_id` and let a reader
   follow it. A guessed Mission is worse than an unknown one.
6. **Managed Agents and fleet-node enqueue cannot carry a Mission** (`--mission` is refused there today).
   Recommended: leave refused in stage 1, count them under "not linked", design the hosted side with the Outpost work.
