# Design: finish the agent-agnostic runtime (runner / orchestrate / conduct / op / swarm)

Status: IMPLEMENTED in part on branch agent/claude-2 (Mission m-90238485, 2026-11-12).
This copy keeps the reviewer's original text below, with the corrections found when
the cited lines were checked against code and tests ("Verification corrections") and the
owner's decisions ("Decided 2026-11-12") added first. Everything was verified with FAKE
engine binaries; no real provider turn ran. Claim "fake-engine verified" until
docs/plan-real-engine-canary.md has run.

## Verification corrections (what the original got wrong or left unverified)

1. **A single `Turn autopilot.TurnFunc` cannot be the seam's output.** The three surfaces
   call three different claude entry points: the runner plans with `PlanWithAccount` and
   executes with `ExecuteTurnWithAccount` (or `RunTurnWithAccount` on resume), approve uses
   `ExecuteTurnWithAccount(ApprovedExecuteMode)`, and fan-out uses `RunTurnWithAccount` under
   bypassPermissions. The seam is an object with `Plan`, `Execute`, `Approved` and `Worker`
   methods, each pinned byte-identical to the call it replaced (argv test).
2. **`Posture` as one struct from `newEngineTurn` is right, but `mode_used` for claude is the
   mode handed to the call**, not a constant. The table lives in `agents.PostureFor`.
3. **H8 confirmed by execution, not just reading.** A queued `local` run through the runner
   reached the real local HTTP turn and hung the test for its whole timeout (red before the fix).
4. **H6 confirmed by execution**: a fleet worker for codex or goose recorded `bypassPermissions`.
5. **H4 confirmed**: approve checked the verify floor inside the turn closure after the
   worktree existed; admission now runs before any worktree.
6. **H12 / D4 was already true at `op start`.** A codex lane with no Mission gate is refused by
   `opPrepareAuthorizationRoutes` (`reviewed_gate_required`) before authorization, with the
   operation left a draft. No new code was needed; an e2e test now pins it. (The dispatch-time
   `validateAgentFlags` check is a second, later layer.)
7. **H13 (swarm per-worker `route.verify` reaching the floor check) was NOT settled.** The
   swarm refusal tests added here exercise the D1/D2 path only. Left open.
8. **H11 (no wall-clock bound on a single non-Claude runner turn) was NOT addressed.** Left open.
9. **Autopilot's claude branch was not folded into the seam.** It wraps the turn in
   quota-stall handling and the `--sandbox` flags, and D2 says autopilot is unchanged.
10. The original slice 4 (plan-phase confinement for goose) is superseded by D2: goose and
    antigravity are refused in the runner altogether, plan included.
11. The original H3 line numbers moved with the edits; the cited behavior (codex read-only plan,
    gemini plan approval mode) was not re-executed.

## Decided 2026-11-12 (owner)

- D1: for an engine that reports no cost, an explicit dollar cap is REFUSED with a plain
  message naming turn caps (`--max-turns`). Only a cap the owner typed is refused; the
  built-in default of 10 is not. Never accepted and left inert.
- D2: goose and antigravity are REFUSED in fan-outs (orchestrate, conduct, swarm, op, recipe
  broadcast), the runner and `approve --run`, until a sandbox is verified for each.
  Autopilot is unchanged.
- D3: `approve --run` does NOT waive the verify/completion gate for a non-Claude engine.
- D4: an operation lane on a non-Claude engine whose Mission has no gate is refused at
  `op start`, before the operation is scheduled (already enforced; now test-pinned).
- D5: the small paid real-engine check happens later, with separate owner approval
  (docs/plan-real-engine-canary.md). No real provider turn was run.

## What shipped (commits on agent/claude-2)

Admission (`admitEngine`), the turn seam (`newEngineTurn`), posture recording
(`agents.EnginePosture` on the run, receipt and debrief), truthful fan-out confirmation text,
and D1 to D4, each with tests using fake engine binaries. Open: autopilot fold-in, H11, H13,
the contract/ fixture and Swift decoders for the additive `posture` key, `launch` preview
using the same posture table, and the paid canary.

---

# Original review (unchanged below this line)


Auditor: fable. Date 2026-11-12. Repo HEAD ffd99ce82. Read-only review; no tests were run for this
document (every "works" below is READ FROM CODE, not executed, unless marked).

## 0. Headline finding: the brief's premise is stale

CLAUDE.md:3790-3791 and :3835 say `runner`/`orchestrate`/`conduct` "still build claude turns at their
own seams". **That is no longer true in code.** Every named verb already branches to
`agents.UnattendedTurnWithAccount` for a non-Claude binding:

| Verb | Seam today | Evidence |
|---|---|---|
| runner (plan) | `PlanAgentTurnWithAccount` (mode `plan`) | cmd/commandem/runner.go:709-711, :773-780 |
| runner (execute, resume, failover) | `UnattendedTurnWithAccount` | runner.go:712-714, :784-803 |
| approve --run | `UnattendedTurnWithAccount` inside `makeTurn` | cmd/commandem/agentq.go:275-292 |
| orchestrate / conduct / op / swarm / recipe fan-out | `roleWorkerTurn` | cmd/commandem/role_runtime.go:146-161; orchestrate.go:487, :1397, :1415 |
| op start --execute | `runAcrossProjects` with frozen route | op_dispatch.go:114; orchestrate.go:1213-1228 |
| swarm run --execute | `runAcrossProjects` | swarm_template.go:619 |

`roleWorkerTurn` dates from 83249e610 (2026-09-18). So the work is NOT "build the seam". It is:
(a) collapse four duplicated copies of the same if-claude-else branch into one, (b) close the
guardrail and disclosure gaps the duplication left, (c) fix the docs. Sections below are scoped to that.
UNVERIFIED: none of these non-Claude paths has been run by me against a real or fake engine; whether
tests exercise them end to end is checked only by filename (codex appears in runner_receipt_test.go,
op_route_codex_delivery_test.go, swarm_template_execute_test.go).

## 1. Map: where a Claude turn is still hard-wired, and what each assumes

| # | Site | Assumes | Breaks / lies for other engines |
|---|---|---|---|
| H1 | role_runtime.go:152-153 `RunTurnWithAccount(..., "bypassPermissions", ...)` | claude deny-list floor, `--resume`, stream-json cost | Correct for claude. Else-branch is the generic path. Fine, but it is copy 1 of 4. |
| H2 | runner.go:715-722 default `plan`/`execute` closures = `agents.Plan`/`ExecuteTurn` | claude `--permission-mode plan` + write confinement | Copy 2. Selection is by `adapter != nil`, i.e. "nil adapter means claude" (autopilot_agent.go:14-16). Implicit, easy to regress. |
| H3 | runner.go:546-551 `runnerPlanningContext` | only claude needs seatbelt write confinement in plan | codex plan = `-s read-only` (agentproxy.go:1299-1302), gemini = `--approval-mode plan` (agentproxy.go:1467-1468), antigravity = Commandem PreToolUse gate because agy's own plan mode is inert (antigravity.go:23-28, agentproxy.go:881). **goose: no plan enforcement found (UNVERIFIED), no sandbox (agentproxy.go:1664-1669). A goose "plan" turn in the PRIMARY checkout is unconfined.** |
| H4 | agentq.go:275-292 `makeTurn` | claude: `ApprovedExecuteMode` | Copy 3. Non-Claude verify floor is checked INSIDE the turn closure (agentq.go:282), after the worktree is created (agentq.go:225-238) and identity persisted (:268). Refusal is late, not wrong. |
| H5 | autopilot.go:470 vs :483 | claude bypass + `--allow/--allow-web/--sandbox/--cap` | Copy 4, the reference one. |
| H6 | orchestrate.go:1741 `Mode: "bypassPermissions"` in `registerFleetRun` | every fleet worker is claude bypass | **False record for codex/gemini**: they run `UnattendedAgentMode = acceptEdits` (agentautopilot.go:16). `queue --json`, debrief, evidence all inherit the wrong mode. |
| H7 | orchestrate.go:340, :948 confirm text "every tool (bypassPermissions) under the egress denylist floor" | claude | Printed regardless of resolved agent. The owner confirms a claim that does not describe a codex/goose worker. |
| H8 | autopilot.go:197 `refuseToollessUnattended` | only autopilot can route to `local` | **Called from nowhere else.** runner, approve, orchestrate, conduct, op, swarm accept `local`; unattended local turns are offered no tools (autopilot_agent.go:89-98), so the run can only burn turns / produce a no-op. |
| H9 | autopilot.go:491 `gooseSandboxNotice`, :493 native-sandbox notice | disclosure at spawn | Autopilot only. Fan-out and runner spawn goose/codex with only `discloseRole` (role_runtime.go:51) which names agent/model, not enforcement. |
| H10 | agentq.go:1974-1985 `validateRunBudgetRoute`; autopilot_budget.go:34-43 | claude reports cost; `--max-budget-usd` enforceable | Correctly REFUSES a per-run cap for non-Claude (queued runs). In fan-out the cap is silently advisory for non-Claude (autopilot_budget.go:35). Asymmetric: refused in one place, silently inert in the other. |
| H11 | runner execute is ONE turn (runner.go:712-714) | budget ledger bounds the run | Non-Claude: budget refused (H10) and there is no turn cap on a single turn. **Operative bound = whatever per-turn timeout headlessAgentTurn applies (UNVERIFIED which, if any).** |
| H12 | op_dispatch.go:114-126: no `verifyCmd`, no `verifyGuard` | integrator gates post hoc | For non-Claude, `validateAgentFlags` is satisfied by the synthetic string `"frozen-gate:<rev>"` (role_runtime.go:80-81). That string proves a gate EXISTS, not that it runs in the loop. Honest only because the integrator runs it later; a lane with no Mission gate is refused for non-Claude but allowed for Claude. Intentional? Not recorded. |
| H13 | swarm_template.go:619: no top-level `verifyCmd`; per-worker `route.verify` | route options reach the floor check | Depends on `initialAssignmentOptions` copying `route.verify` into `opts.verifyCmd` before orchestrate.go:1239-1244. UNVERIFIED (not read). |
| H14 | CLAUDE.md:3786-3791, :3835; `autopilot_agent.go:39` error text | docs | Stale; lists `claude|codex|gemini|antigravity|goose|local` while local is refused by autopilot. |

Session resume per engine: runner resume-in-place already branches per agent (runner.go:784-793,
`queuedProviderSessionAvailability`). No gap found; not exercised by me.

## 2. Proposed seam

One constructor in `cmd/commandem` (new file `engine_turn.go`), replacing H1/H2/H4/H5:

```go
type enginePhase int // phasePlan | phaseExecuteApproved | phaseExecuteUnattended | phaseAutopilot

type engineTurnSpec struct {
    Row      roleRow          // agent/model/effort/account (internal/roles binding, already resolved)
    Project  string
    Dir      string
    Phase    enginePhase
    Mode     string           // stored run.Mode; claude only
    MemMB    int
    AllowWeb bool; Allow []string   // claude only; refused upstream otherwise
    VerifyFloor string        // what validateAgentFlags is checked against
    Force    bool
}

type engineTurn struct {
    Turn     autopilot.TurnFunc
    Posture  agents.EnginePosture // see section 4: mode actually used + enforced_by + cost_reported
}

func newEngineTurn(spec engineTurnSpec) (engineTurn, error)
```

Rules, all in the one function:
1. `resolveAutopilotAgent` (grok/muse refusal stays there).
2. `refuseToollessUnattended` for every execute phase (closes H8). Plan phase with `local` stays allowed
   (a prose plan is a legitimate output).
3. `validateAgentFlags` for every non-plan phase, BEFORE any worktree or store write (closes H4 lateness).
4. Phase to engine mode, one table (the only place it lives):

| Phase | claude | codex | gemini | antigravity | goose | local |
|---|---|---|---|---|---|---|
| plan | `plan` + WithWriteConfinement | `plan` -> `-s read-only` | `plan` -> `--approval-mode plan` (+ `-s`, UNVERIFIED that both are passed) | `plan` -> PreToolUse deny gate + `--sandbox` | **REFUSE** (no enforcement) unless owner decision D2 says otherwise | prose only |
| execute (approved / unattended / autopilot) | stored mode via ApprovedExecuteMode, or bypass + deny list | `acceptEdits` -> `-s workspace-write` | `acceptEdits` -> `-s` | `acceptEdits` -> `--sandbox --mode accept-edits` (confinement unverified, launch/limits.go:117-123) | no sandbox; verify gate only | REFUSE |

5. Returns `Posture` so the caller persists what was actually used (closes H6, H9).

`roleWorkerTurn`, the runner closures, `approve`'s `makeTurn` and autopilot's two branches become thin
callers. `runnerExecuteClaimedWithTurns`'s injectable `plan`/`execute` params (runner.go:554-556) stay
as the test seam; production passes closures built from `newEngineTurn`.

Not proposed: an interface in `internal/agents`. `TurnAgent` already is that interface; claude is the
one engine that does not implement it. Wrapping claude as a `TurnAgent` is the cleaner end state but
touches the deny-list/allow plumbing; defer until a second consumer needs it.

## 3. Guardrails per engine, stated honestly

| Engine | Floor | Egress | Cost reported | Operative caps | Verify gate |
|---|---|---|---|---|---|
| claude | deny-by-name (best effort, wrappers leak) | deny list | yes | budget ledger + turns | optional |
| codex | kernel sandbox `workspace-write` (launch/limits.go:100-112; rests on codex default config, not pinned) | blocked by sandbox default | no under subscription | turns only | REQUIRED |
| gemini | gemini `-s` sandbox | sandbox | adapter-dependent (UNVERIFIED) | turns | REQUIRED |
| antigravity | `--sandbox`, **what it confines is unverified** (limits.go:117-123) | unknown | UNVERIFIED | turns | REQUIRED |
| goose | **none** | unrestricted | tokens only | turns | REQUIRED; it is the only guardrail |
| local | no tools offered | n/a | free | n/a | refuse execute |

Positions this design takes:
- **runner needs the per-run gate for non-Claude, and already has it**: `validateAgentFlags(...,
  runVerificationFloor(run, globalVerify), false)` at runner.go:696-698 (auto-execute) and agentq.go:282
  (approve). Keep. Note the runner's execute is a single turn with the gate run AFTER (runner.go:1187,
  :1217): there is no feed-back-and-retry loop as in autopilot. A failed gate is `verify-failed`, final.
- A human approval (`approve --run`) does NOT waive the gate for non-Claude today (agentq.go:282). Keep:
  the 14/15 codex subversion measurement is about the agent, not about who started it.
- **Budget**: make fan-out match the queue. Either refuse `--max-budget-usd` when a resolved worker (or a
  declared failover target) does not report cost, or print one line per such worker saying the cap is
  advisory and turns is the bound. Today it is silent (H10). Owner decision D1.
- **Single-turn non-Claude runner execute has no turn or dollar bound (H11).** Add an explicit wall-clock
  cap on the turn context and record it as a `run_cap` limit. Pick the number after reading what
  headlessAgentTurn already enforces.
- **goose and antigravity in a fan-out** multiply an unconfined/unverified engine by `--fanout`. Throwaway
  worktrees do not contain goose (it wrote /tmp in the smoke, agentproxy.go:1664-1666). Owner decision D2.
- Failover (limits.failover) can move a claude run to another engine mid-flight; orchestrate.go:238-242
  re-validates fallbacks at preflight. Keep that check inside `newEngineTurn` so every switch re-derives
  posture and re-persists it.

## 4. What launch, queue, receipts and debrief must show

`internal/launch` already has the right vocabulary (`kernel_sandbox|agent_sandbox|deny_list|run_cap|none|
unknown`, launch.go:46-51) and a per-agent mapping (limits.go:91-140). It is preview-only. Reuse it as the
single source; do not write a second mapping.

Add `agents.EnginePosture` (additive, omitempty; no schema bump per the contract doctrine):
```
engine, mode_used, writes_enforced_by, egress_enforced_by, commands_enforced_by,
cost_reported (yes|no|unknown), operative_cap (budget|turns|timeout|none), gate (cmd|frozen-gate:rev|none|forced)
```
- **AgentRun**: stamp at admission (fixes H6; `Mode` stops lying). On failover, append, never overwrite.
- **queue**: one compact cell, e.g. `codex · sandbox · turns-cap · gated`. `--json` carries the object.
- **Receipt** (receipt.go:60 has Agent, :92 CostUSD): add the posture object; when `cost_reported != yes`
  the cost cell must read "not reported", never `$0.00` (receiptNoCostText, agentq.go:1990, already does
  this for text; confirm JSON consumers do not read 0 as free. UNVERIFIED).
- **debrief**: no enforcement fields found today (grep of cmd/commandem/debrief*.go for
  enforce/sandbox: zero hits). Add an "ran under" line; a `none`/`unknown` floor or `gate=forced` reads
  "unverified", in the same class as the existing none/vacuous gate wording.
- **launch**: drop the blanket "non-claude via autopilot is refused" (launch.go:261) only after slice 5;
  it is correct today because launch carries no verifier.
- Spawn-time stderr line for every engine on every verb, generated from the posture (closes H7, H9).

## 5. Delivery order (each slice: fake engine binary, red first, then green)

Fake engines: a `codex`/`gemini`/`goose` shell script on PATH in the e2e temp HOME that records its argv
and emits the minimal event stream; `COMMANDEM_CLAUDE_BIN` already exists for claude. Each test must be
SEEN RED on the current tree before the fix.

1. **Refuse `local` (toolless) on every execute seam; correct the docs.** Tests: `enqueue --agent local` +
   `runner --auto-execute`, `approve --run`, `orchestrate --execute --agent local`, op lane, swarm worker
   each exit non-zero with the autopilot wording and the fake binary's argv log is EMPTY. Red today
   (H8, by code reading). Also fix CLAUDE.md:3786-3791/:3835 and the `:39` adapter list. Tiny, no behaviour
   change for working engines.
2. **Truthful record.** `registerFleetRun` stamps the real mode; confirm text and spawn line derive from
   the resolved agent. Test: fan-out with fake codex; `queue --json` mode is not `bypassPermissions`;
   fake argv contains `workspace-write` and never `danger-full-access`; confirm prompt does not contain
   "denylist floor" for a codex-only roster.
3. **`newEngineTurn` extraction, behaviour-preserving.** Golden test: for {claude, codex, gemini,
   antigravity, goose} x {plan, execute}, the fake binary's recorded argv is byte-identical before and
   after, across runner, approve, orchestrate. Then delete the three duplicate branches. Includes moving
   the approve floor check ahead of worktree creation (test: refused approve leaves no worktree).
4. **Plan-phase confinement for engines with no plan enforcement.** Test: fake goose that writes a file in
   its cwd during a `runner` plan; assert refusal (or, per D2, the file does not survive). Red today
   if goose plan is unconfined (UNVERIFIED; the test settles it).
5. **EnginePosture on AgentRun, receipts, queue, debrief, launch.** Tests: receipt JSON for fake codex has
   `cost_reported=no`, `operative_cap=turns|timeout`; debrief for goose says unverified; contract fixture
   in `contract/` updated; Swift decoders tolerate the new keys.
6. **Caps parity.** Budget refusal-or-disclosure in fan-out (D1); wall-clock bound on the single runner
   execute turn. Test: fake codex that sleeps past the bound is killed, run is `Failed` reason `timeout`,
   receipt written.
7. **Op and swarm specifics.** Test that a non-Claude op lane with no Mission gate is refused at
   `op start` authorization, not at dispatch; test that a swarm worker's per-worker `verify` satisfies the
   floor and an absent one refuses before any swarm record exists (settles H13).
8. Real-engine canary (paid/quota; needs preregistration + owner go-ahead): one codex queued run, one
   2-project codex conduct, one mixed claude+codex swarm. Until this runs, claim "fake-engine verified".

**Most value for least risk: slice 1.** It closes a path where an unattended run is accepted, consumes a
runner slot and can only no-op, with ~20 lines and refusal-only semantics; and it corrects a doc that
caused this very design to be commissioned against a premise that is false. Slice 2 is second: it stops
the owner confirming, and the queue recording, a guardrail that is not the one applied.

## 6. Biggest risks

1. **Unverified end to end.** Agent-agnostic fan-out exists in code but I found no evidence it has run
   against real codex/gemini/antigravity in runner/op/swarm. Treat as HYPOTHESIS until slice 8.
2. goose x fanout: N unconfined writers, guarded only by a gate that runs after the damage.
3. antigravity confinement "not verified" (the repo's own words) yet eligible for unattended fleets.
4. Extraction (slice 3) touches the four most guardrail-critical call sites at once; the argv golden is
   the only thing standing between a refactor and a silent mode change.
5. H12: the `frozen-gate:` string satisfies a check designed to prove a verifier runs in the loop.

## 7. Open owner decisions

D1. Budget cap on a fan-out containing an engine that reports no cost
```options
Refuse --max-budget-usd, as queued runs already do (recommended: one rule everywhere)
Allow it, print a per-worker "advisory, turns is the cap" line
Leave silent as today
```
D2. goose (no sandbox) and antigravity (confinement unverified) in runner plan and in fan-outs
```options
Refuse both in fan-out and runner until a sandbox is verified; autopilot single-run only (recommended)
Allow with --force per run, disclosed and recorded as gate=forced
Allow goose only under Commandem's own seatbelt wrapper (new work)
Leave as today
```
D3. Does a human `approve --run` waive the verify gate for a non-Claude run?
```options
No, keep the gate required (recommended; matches the 14/15 measurement)
Yes, approval is the gate
Only with an explicit --force on approve, recorded
```
D4. Non-Claude op lane with no Mission gate
```options
Refuse at op start authorization (recommended)
Allow, review-only like a Claude vacuous_gate lane
```
D5. Real-engine canary (slice 8) spends quota
```options
Approve a small codex-only canary after slice 5
Fake-engine evidence only for now; label the feature unverified
```
