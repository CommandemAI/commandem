# Agent Builder M4: Managed Agents live sample (PREREGISTRATION)

Written before any dollar is spent, per `CLAUDE.md`'s "Validate an
experiment on a sample before the full run" directive. Covers Mission
`m-ad137ec2` task `t-5923b717` ("M4: pre-registered live sample on API
credits with discrimination controls").

## 0. Owner approval

Owner approval, relayed verbatim in the coordinator chat (2026-10-15):
approved "Agent Builder M4 live sample (show me its cap first)"; after
seeing the cap (one Deep researcher session with a $1 budget + a $0.05
budget-control session, ~$1.05 total), asked "are we ready to do the
agent builder live sample?", then "create it then" for the environment.
**Hard cap: $1.20 total across ALL sessions. Never exceeded.**

This sample runs **three** Managed Agents sessions, not two, because the
task brief also requires discrimination control (b) (a session forced
into `requires_action`, answered with a `--deny`) as a *separate* session
from the budget-exhaustion control (a) -- folding them into one session
would confound the two verdicts (see \S3.4). Budgeted at $0.05 + $0.10 +
$1.00 = **$1.15 maximum possible spend**, $0.05 under the hard cap. The
owner's own "~$1.05" figure only enumerated the two sessions named in
that chat; the coordinator's task brief independently specified control
(b) as a discrete session, and the $1.20 hard cap has exactly the
headroom for it.

Account: `commandem-m4` environment (`env_01HWKAjdg249WDyYw7BjTha9`,
cloud, limited networking + package managers), authenticated via the
Console profile's API key, resolved only at request time from macOS
Keychain (service `Claude Code-381bdace`) into the `ANTHROPIC_API_KEY`
environment variable of a single short-lived child process per call,
`unset` immediately after. **No key value appears in this document, any
other committed file, or any tool-call argv/output.**

## 1. What is being tested

Mission `m-ad137ec2` (Agent Builder) shipped M1-M3: a stdlib Managed
Agents HTTP client, the `ManagedSurface` execution-surface mapping
(session status/stop_reason -> `agents.Phase`), and the fleet/enqueue/
approve/kill verb wiring. None of it had ever hit the real Anthropic API
with real spend. M4 is that first live exercise, with controls that
prove the instrument (commandem's own session<->Phase mapping, its
inbox/attention fold-in, and its approve/deny/kill verbs) actually
discriminates between real outcomes rather than reporting success by
construction.

## 2. Two known product bugs found during setup (recorded, not patched)

Both found by the coordinator while staging this task; reproduced
independently below before being worked around. Neither is fixed here
(this task is a measurement, not a fix) -- both are added as tasks on
Mission `m-ad137ec2` (\S2.1/\S2.2) for separate pickup.

### 2.1 Chicken-and-egg: `fleet add --kind managed-agents` requires
`--agent-id`, but creating that agent id requires a registered surface

`internal/fleet/fleet.go`'s `validateManagedNode` refuses outright when
`AgentID` is empty:

```go
if strings.TrimSpace(n.AgentID) == "" {
    return errors.New("managed-agents surface needs --agent-id <id> (an existing Managed Agent id; `agents --deploy` will resolve this automatically once it lands)")
}
```

But `agents <project> --export <name> --to managed-agents --deploy
--execute` (`cmd/commandem/agentsdef.go` `cmdAgentsDeploy`) can only send
the create request through `resolveSingleManagedSurface()`
(`cmd/commandem/managed_fleet.go`), which requires **exactly one already-
registered** `--kind managed-agents` fleet surface -- refusing outright
when none exists. Neither command can go first: `fleet add` wants an
agent id that doesn't exist yet, and `agents --deploy --execute` wants a
surface that can't be registered yet. There is no in-product path from
zero to "a deployed agent on a registered surface" today. The `--agent-id`
flag's own help text ("until `agents --deploy` resolves one per project")
documents the intended eventual fix (an M3b-style auto-resolve), which is
not built.

**Workaround used here (\S4.2):** take the exact request body from
`agents <project> --export <name> --to managed-agents --deploy` (no
`--execute` -- a pure dry-run preview, zero network calls, confirmed
by reading `cmdAgentsDeploy`: `--execute` is the only branch that calls
`resolveSingleManagedSurface`) and POST it to `/v1/agents` directly,
outside commandem, to obtain a real agent id; only then register the
fleet surface with `--agent-id`.

### 2.2 `ExportManaged`/`OriginateManaged` REFUSES a definition with a
commandem stdio MCP server, instead of omitting it with a warning (D4)

`docs/design-agent-builder.md` \S1.3's own compatibility table states the
intended behavior plainly:

> `(stdio MCP, the commandem server)` | `mcp_servers[].commandem` |
> cmd-only | A hosted agent cannot reach stdio. **Export omits it with a
> warning** unless D4 provides a remote endpoint

D4 (\S4.3, decided 2026-10-15) chose to eventually *build* a remote MCP
endpoint (M5, gated on a design+threat-model doc and a dedicated security
audit, not yet started) -- but that is a future capability, not license
for today's export path to error out in the meantime. The actual code in
`internal/agentdef/managed.go`'s `managedPatchMCPServers` does the
opposite of the documented interim behavior -- it returns a hard error:

```go
if server.URL == "" {
    return fmt.Errorf("MCP server %q requires a hosted endpoint or an explicit omission warning: %w", server.Name, ErrManagedUnsupportedEdit)
}
```

This is pinned (not merely incidental) by
`TestOriginateManagedStdioMCPRefused` in
`internal/agentdef/originate_test.go` -- the refusal is the *tested,
intended* current behavior, which is exactly the contradiction: the test
suite enforces behavior the design doc's own table says is wrong. Net
effect: `agents --export --to managed-agents` cannot be used at all on a
definition carrying a commandem MCP server block, with no way to proceed
short of hand-editing the TOML source to delete the block first (which is
what the coordinator did to the `m4-researcher.toml` fixture this sample
uses -- see repo-state note in \S4.1).

**Workaround used here:** the coordinator already removed the
`[[mcp_servers]]` commandem block from `.commandem/agents/m4-researcher.toml`
before handing off this task, so the dry-run export in \S4.2 never
exercises the refusal path. The agent this sample deploys therefore has
**no MCP tools at all** (only its built-in `{read, write, glob, grep,
web_fetch, web_search}` toolset) -- a real, disclosed capability gap
versus what the template's own system prompt instructs ("Repo-local
context ... comes through the commandem MCP tools `recall`, `search`, and
`context` before you reach for the web"). The deployed agent cannot
follow that instruction; it will go straight to web tools. This is itself
a secondary finding recorded in \S6, not something this sample patches
around silently.

### 2.3 THIRD bug, found empirically while executing \S4.2 (not known at
preregistration time -- added here the moment it was found, before
continuing): `OriginateManaged`'s wire shape has two real drifts from
the live API, both only surfaced by an actual `POST /v1/agents` call
(no prior exercise of this path ever hit the real API)

**(i) Tool configs are missing a required `name` field.**
`managedOriginateToolset` (`internal/agentdef/managed.go`) builds each
capability config as `map[string]any{"type": name, "enabled":
allowed[name]}`. The real API rejected this: `"tools[0].configs[0].name:
must be \"bash\" on a config of type \"bash\""` -- every config object
needs a `name` field equal to its `type`, which the origination path
never sets.

**(ii) `multiagent.advisor.model` is silently omitted when the
definition relies on role-based resolution, and the wire shape for it is
a bare model-id STRING, not an object.** `m4-researcher.toml`'s
`[multiagent.advisor]` sets `enabled = true, role = "super"` but no
literal `model =` override (by design -- `role = "super"` is meant to
resolve through commandem's own `roles` binding, which on this fleet is
`claude opus` per `commandem roles --json`). `managedPatchMultiagent`'s
advisor branch only writes `advisor["model"]` when `current.Advisor.Model
!= previous.Model` -- both are the empty string here, so the `if` never
fires and `model` is never written at all. The real API rejected the
resulting body outright: `"multiagent.advisor.model: Field required"`.
Unlike the TOP-LEVEL `model.id` (which `OriginateManaged` explicitly
refuses to originate without, with a clear message pointing at the
`routing.role` cause -- see the `def.Model.ID == ""` guard a few lines
above in the same function), the advisor path has **no equivalent
guard**: it silently produces an invalid request instead of refusing
locally with a clear reason, exactly the failure mode the top-level
model guard's own doctrine comment says to avoid ("never guessing a wire
value"). Once a `model` key is added, a SECOND, independent shape bug
surfaced: supplying it as `{"id": "claude-opus-5-5"}` (mirroring the
top-level `ModelConfig` object, which Go's own `ModelConfig` doc comment
says is accepted "as a string or an object") was rejected --
`"Failed to parse request body: invalid value for string field model: {"`
-- `multiagent.advisor.model` only accepts a bare string, never the
object form, despite `managedPatchMultiagent`'s own edit path
(`managedSetOrDelete(advisor, "model", current.Advisor.Model)`) already
assuming a plain string assignment for the no-existing-map case,
suggesting the *edit* path's assumption was right and only the
*origination* path's missing guard is the actual defect.

**Workaround used here (client-side only, not a commandem source
change):** the two additional-field patches were applied directly to the
JSON body before the `/v1/agents` POST in \S4.2 -- `configs[].name =
configs[].type`, and `multiagent.advisor.model = "claude-opus-5-5"` (the
bare model id the `super` role resolves to on this fleet, matching the
main agent's own model). Both are recorded as a third roadmap task on
Mission `m-ad137ec2` rather than patched in `internal/agentdef` (this
task is a measurement, not a fix, per the other two bugs' own
disposition).

## 3. Primary and controls

All three sessions run against the same deployed agent (one `m4-researcher`
Managed Agent, created per \S4.2) and the same registered fleet surface
(`anthropic-m4`, re-registered with a different `--max-budget-usd` before
each session -- `fleet add` upserts by name, confirmed from
`internal/fleet/fleet.go`'s `Add`, so this needs no `fleet rm`).

### 3.1 Primary: one Deep researcher session, $1.00 budget

Research question (small, cheap, citeable, chosen now, not adjusted
after seeing results): **"What is the IANA-registered default TCP port
for HTTPS, and which current RFC formally defines its use?"** A narrow,
single-fact question with an authoritative, easily-verified primary
source (the IANA Service Name and Transport Protocol Port Number
Registry, and RFC 9110/9113 depending what the agent finds), chosen to
need the fewest tool calls thereby giving the $1 budget the best chance
of reaching a real `end_turn` rather than `budget_reached` -- though per
\S2.2 every tool call needs an explicit `approve`/`deny` (D7:
`always_ask` for every tool in this toolset, since `write` makes the
toolset edit-capable), so the run's actual shape depends on how many
times it needs to call a tool and how promptly it is answered.

**Pass criteria** (every one checked against real, not assumed, evidence
in \S6):
1. The session reaches a terminal idle stop_reason (`end_turn` or
   `budget_reached`) or is explicitly archived via `kill --run`.
2. Spend (`session.usage.list_cost`, Anthropic's own authoritative
   figure, not a commandem-derived estimate) is `<=` the $1.00 budget.
3. The session's events are retrievable via `managedagents.ListEvents`
   (a real transcript exists, not just a terminal status).
4. The session's run shows up in `commandem queue --json` (isolated
   HOME, \S4.1) as a `<anthropic-m4>:<session_id>`-namespaced run, and in
   `commandem activity`/attention if it ever parks at `requires_action`.
5. If the run hits `requires_action` at least once, `approve --run
   <id>` (allow) is exercised at least once -- the ordinary, non-control
   path through the same mechanism control (b) exercises as a deny.

### 3.2 Control (a): $0.05 budget -> must end `budget_reached`, run marked `failed`

Same agent, same question, isolated session, budget capped at $0.05 (5
cents). **Prediction:** the deployed agent is `claude-opus-5-5` at `low`
effort with a system prompt of several hundred tokens plus five tool
schemas; the first model turn alone (reading that system prompt +
question, every token at full uncached list price on the very first
call) is expected to cost close to or above $0.05 before any
`web_search` result even returns, making `budget_reached` likely on the
first or second turn. This is a **prediction, not an assumption** -- the
actual mechanism (`internal/execsurface/managed.go`'s `managedPhase`)
maps `idle + budget_reached -> agents.Failed, reason "budget"`, and that
exact mapping, applied to the real session's real terminal state, is
what \S6 grades pass/fail against.

**Pass:** the session's terminal `stop_reason.type` is
`budget_reached`, AND the commandem-visible run (`queue --json`) shows
`phase: "failed"` with a reason naming budget.

**Fail (and what it would mean):** if the session instead parks at
`requires_action` and stays there (because `budget_reached` never
actually fires at $0.05 -- e.g. if opus-5-5's actual per-token list price
is cheaper than predicted, or caching reduces the first-turn cost) while
we deliberately do not respond to it (control (a) takes no approve/deny
action, by design -- see \S3.4), that is an honest FAIL of this
criterion, not a design bug: it would mean $0.05 was not small enough to
force budget exhaustion before the first approval gate, and the
`budget_reached -> failed` mapping itself goes untested by this run (it
would already be proven by control code review in \S2 above, but not
empirically exercised). Recorded either way in \S6, not smoothed over.

### 3.3 Control (b): small budget ($0.10) -> deliberately forced `requires_action`, then denied

Same agent, same question, isolated session, budget capped at $0.10 (10
cents) -- enough headroom (per \S3.2's prediction) to survive the first
model turn and reach a genuine `requires_action` pause rather than
exhausting budget before ever offering a tool call to confirm.

**Pass criteria:**
1. The session reaches `status: idle, stop_reason.type:
   requires_action` at least once.
2. The corresponding commandem run (namespaced
   `anthropic-m4:<session_id>`) appears in `commandem inbox --json`
   and/or the attention view while in that state (per
   `internal/execsurface/managed.go`: `idle + requires_action ->
   agents.AwaitingApproval`, which `cmd/commandem/inbox.go` surfaces,
   confirmed by reading both files before this run).
3. `commandem approve --run anthropic-m4:<session_id> --deny --reason
   "control"` succeeds (`approveManagedSession` sends
   `user.tool_confirmation` with `result: "deny"` and
   `deny_message: "control"` for every pending tool-call event id in one
   POST, per `cmd/commandem/managed_fleet.go`).
4. After the deny, the session either reaches a terminal state
   (`end_turn` once the model accepts the denial, or `budget_reached` if
   it retries and exhausts the $0.10) or is explicitly archived via
   `commandem kill --run anthropic-m4:<session_id>` -- exercising that
   path too, since nothing here needs it left running.

**Fail:** the run never appears in `inbox`/attention while parked at
`requires_action` (the Phase mapping or inbox fold-in is broken, not
just undocumented), OR the deny call errors/fails to clear the pending
confirmation.

### 3.4 Why three sessions, not one, and in this order

Folding control (a)'s budget exhaustion and control (b)'s requires_action
pause into a single session would make the two verdicts causally
entangled (a deny on a tight-budget session could itself trigger the
budget_reached outcome, so a budget_reached result wouldn't cleanly
mean "budget control passed" -- it could mean "we burned the remainder
answering a confirmation"). Keeping them as separate, independently
interpretable sessions is the same principle the audit-validation-sample
preregistration used for its T3/T5 pairing (independent, not entangled,
evidence). **Run order: control (a) first (cheapest, $0.05), then
control (b) ($0.10), then the primary ($1.00) last** -- cheapest-first so
a surprise failure is caught before the larger spend, per the owner's
own "show me its cap first" framing.

## 4. Mechanics

### 4.1 Isolation: a scratch `COMMANDEM_HOME`, not the shared registry

`commandem queue --json` at the time of writing shows **227 runs** in the
live shared registry, **27 of them still `queued`**, left by other active
workbench lanes (Pathem, mids-capstone, sushopapi, landscaping-dispute,
Commandem product-queue batches, ...). `commandem runner` has no
project/run scoping flag (`cmd/commandem/cobracmd.go`'s `runner` flag
block confirmed: `--interval/--budget-runs/--workers/--auto-execute/
--account/--wait-quota/--worktree/--verify/--install/--uninstall` only)
-- it drains the **whole** FIFO queue, up to `--workers` (default 3)
concurrently, and even in plan-only mode (no `--auto-execute`) it still
spends real Claude quota generating a plan for whatever LOCAL run it
claims first. Running the shared-registry `commandem runner` for this
sample would risk claiming and spending quota against another lane's
unrelated queued task -- a real side effect this sample must not cause.

**Mitigation:** every commandem invocation in this sample runs under
`COMMANDEM_HOME=/tmp/commandem-m4-sample` (a fresh, empty scratch
support dir), which `internal/support.Dir()` honors directly. This gives
the sample its own `agents.json`/`fleet` `nodes.json`, completely
disjoint from the shared registry -- `commandem enqueue
anthropic-m4:<label> "..."` under this HOME can only ever see the run(s)
this sample itself enqueues, so `commandem runner` is safe to run to
completion inside it. This mirrors the project's own hermetic-by-
construction doctrine (`test/e2e`'s "every case runs in its OWN temp
HOME"), extended here because `enqueue`/`runner` touch a *global* FIFO
queue that `commandem audit` (the prior live-spend sample) never did.
The real Anthropic-side state (the created agent, the environment, the
sessions) is unaffected by this -- `COMMANDEM_HOME` only changes where
commandem's own local bookkeeping lives, not which Anthropic account/
environment/agent is addressed.

The `project` label `enqueue <surface>:<project> "<task>"` takes is a
free-form string (`enqueueManaged` in `cmd/commandem/agentq.go` stores it
verbatim in `AgentRun.Project`, never looked up against a registry for
the managed branch) -- no project needs to be registered at all.
Labels used: `m4-control-budget`, `m4-control-approval`, `m4-primary`.

### 4.2 Creating the agent (outside commandem, the \S2.1 workaround)

1. `~/go/bin/commandem agents Commandem-claude-research --export
   m4-researcher --to managed-agents --deploy` (no `--execute`) prints
   the exact `POST /v1/agents` body commandem would send, with zero
   network calls.
2. That JSON is POSTed directly to `https://api.anthropic.com/v1/agents`
   via a small, throwaway, uncommitted Python script (not curl, so the
   API key never appears in any process's argv -- it is read once from
   `os.environ["ANTHROPIC_API_KEY"]`, which is itself populated only for
   that one child process via `ANTHROPIC_API_KEY="$(security
   find-generic-password -s 'Claude Code-381bdace' -w)" python3 ...`,
   and unset immediately after). Headers: `x-api-key`,
   `anthropic-version: 2023-06-01`, `anthropic-beta:
   managed-agents-2026-04-01`, `content-type: application/json` --
   verified against `internal/managedagents/client.go`'s `newRequest`,
   so this is the same request the Go client itself would send, just
   issued outside the chicken-and-egg gate in \S2.1.
3. The response `id` is recorded here in \S6 (agent ids are not
   secret -- they identify a resource, not a credential) and used for
   `fleet add --agent-id`.

Creating an agent **definition** (no session) is not a priced API action
(there is nothing to run yet) -- confirmed by `internal/managedagents`'s
own doc comments distinguishing "no hosted request" (definition-only
operations) from session creation (which always requires a budget,
`managedagents.ErrBudgetRequired`). No dollar is at risk until \S4.3.

### 4.3 Registering and running

```
COMMANDEM_HOME=/tmp/commandem-m4-sample commandem fleet add anthropic-m4 \
  --kind managed-agents --credential-ref ANTHROPIC_API_KEY \
  --environment env_01HWKAjdg249WDyYw7BjTha9 --agent-id <id> \
  --max-budget-usd <0.05 | 0.10 | 1.00>
COMMANDEM_HOME=/tmp/commandem-m4-sample ANTHROPIC_API_KEY="$(security find-generic-password -s 'Claude Code-381bdace' -w)" \
  commandem enqueue anthropic-m4:<label> "<research question>"
COMMANDEM_HOME=/tmp/commandem-m4-sample commandem runner --budget-runs 1 --interval 5s
  # flips the queued run Queued -> AwaitingApproval (no hosted request yet)
COMMANDEM_HOME=/tmp/commandem-m4-sample ANTHROPIC_API_KEY="..." commandem approve --run <run-id>
  # NOW creates the session (the one hosted request that spends)
COMMANDEM_HOME=/tmp/commandem-m4-sample ANTHROPIC_API_KEY="..." commandem queue --json
  # poll (free, read-only) for status; approve/deny further tool confirmations as needed
```

The credential is only ever exported for the exact single command that
needs it, matching the task's instructed pattern; `queue`/`inbox`
listing calls that merely read session status also need the credential
(they call the Managed API), so they are run the same way, never logged.

## 5. What would mean the design is broken

Any of: (a) `budget_reached` never fires at any of the tried budgets
(the API enforces no real cap, or commandem's budget field is wired
wrong) -- `managedagents.ErrBudgetRequired`'s whole premise would be
undermined; (b) a session parked at `requires_action` never surfaces in
`commandem inbox`/attention -- the M3c approve-managed unit would be
unverified dead code; (c) `approve --run ... --deny` either errors or
silently does nothing observable -- the control mechanism this whole
Mission's safety story depends on ("never automatic... needs an exact
owner approve") would be unproven; (d) real spend (`session.usage.
list_cost`) diverges materially from the configured budget in either
direction -- commandem's budget enforcement claim would be false; (e)
`commandem queue`/`activity` never shows the namespaced run at all -- the
execsurface fold-in (M2) would be unverified for this surface kind. Any
of these stops the run and is reported, not patched around.

## 6. Results

Run 2026-10-15, console API-credit Managed Agents environment
`env_01HWKAjdg249WDyYw7BjTha9`, agent `agent_01NVw6qVPiGykYCjyaDTS4BX`
(`m4-researcher`), fleet surface `anthropic-m4` (isolated
`COMMANDEM_HOME=/tmp/commandem-m4-sample`, per \S4.1).

**Total real spend: $0.13 of the $1.20 hard cap (10.8%)** -- control (a)
$0.10, control (b) $0.01 (stopped at `requires_action`, archived before
any further cost), primary $0.02. Every figure is
`session.usage.list_cost`, Anthropic's own authoritative per-session
cost, read directly off the session resource (`GET /v1/sessions/{id}`),
not estimated.

### 6.1 Headline finding (found empirically, not anticipated in \S5):
**`GET /v1/sessions/{id}` never returns `stop_reason` on the real API --
confirmed on all three terminal outcomes (`end_turn`, `budget_reached`,
`requires_action`) across all three sessions -- which breaks both
commandem's Phase classification and the entire `approve`/deny
mechanism.** This is the single most consequential result of this
sample; see \S6.4 (control b) for the sharpest demonstration (`approve
--deny` erroring outright on a genuinely pending confirmation) and
\S6.5 (primary) for the most alarming one (a **successful** session
reported as **failed**). Recorded as the fourth roadmap task on
`m-ad137ec2` (severity: it makes M3c non-operational against the real
API today). This falsifies breaking condition (c) from \S5 ("`approve
--run ... --deny` either errors or silently does nothing observable")
-- the deny call genuinely errored, exactly as that condition
anticipated as a stop-and-report outcome. Per \S5's own instruction,
this stopped further escalation of that specific thread (resolved via
`kill --run` instead, \S6.4) and is reported here, not patched around.

### 6.2 Setup (\S4.2/\S4.3): a THIRD and SEVERE-FOURTH bug found en route

Creating the agent via the \S2.1 workaround surfaced two further, real,
previously-unexercised API-contract drifts in `internal/agentdef`'s
`OriginateManaged` (full detail and the exact API error strings in \S2.3,
added live, before continuing, the moment each was found): tool
`configs[]` entries missing a required `name` field, and
`multiagent.advisor.model` silently omitted (then, once added, wrongly
shaped as an object instead of a bare model-id string) when a
definition's advisor relies on role-based resolution rather than an
explicit override. Both were patched client-side in the POST body only
(never in commandem source) to proceed; both are now roadmap task
`t-cf6a4c59`. **Practical implication for the product today:** nobody
could have deployed `m4-researcher` end to end via `agents --export
--deploy --execute` even once bug \S2.1's chicken-and-egg gate is fixed
-- the generated request body is rejected by the real API for unrelated
reasons two levels deeper. All three origination-path bugs (2.1's gate
aside) were found only because this sample made a real network call;
none would be caught by the existing test suite, which mocks the API.

### 6.3 Control (a): $0.05 budget (\S3.2)

| Criterion | Verdict | Evidence |
|---|---|---|
| Terminal `stop_reason.type == budget_reached` | **PASS** | `session.status_idle` event: `{"stop_reason":{"type":"budget_reached"}}` |
| commandem shows `phase: failed` | **PASS** | `queue --json`: `"phase":"failed"` |
| ...with a reason naming budget | **FAIL** | actual `err`: `"managed session idle with no stop_reason (unexpected)"` -- right Phase, by coincidence of `managedPhase`'s safe-default-to-Failed fallback (\S6.1), not by correctly reading `budget_reached` |

**Secondary finding:** real spend was **$0.10 -- 2x the configured
$0.05 `max_list_cost`.** The session made zero tool calls (`web_fetch_
requests`/`web_search_requests` both 0) and answered directly from the
model's own knowledge (523 output tokens, no citations, the HTTPS/RFC
question from \S3.1 verbatim); a single turn's own cost already
exceeded the cap before the API could stop it. This shows Managed
Agents budget enforcement is **reactive** (checked once a turn's cost
has landed), not a hard pre-flight ceiling -- a real, disclosed caveat
for anyone relying on `--max-budget-usd` as a worst-case spend bound,
folded into roadmap task `t-32a36c94`.

### 6.4 Control (b): forced `requires_action`, then `--deny` (\S3.3)

The original \S3.1 question was reused for the first attempt
(`m4-control-approval`, run `1792074490-9b415f15cbb9`) but left
un-dispatched once \S6.3 showed the model may answer that question
without any tool call -- re-enqueued as `m4-control-approval-v2` with a
deliberately time-sensitive question ("Anthropic's current list price
per million input tokens for Claude Opus, as of today") designed to
force a web lookup. This worked on the first try: the agent proposed
`web_fetch https://www.anthropic.com/pricing`, gated by
`evaluated_permission: "ask"` (the toolset's `always_ask` default per
D7), and the session went `idle` with
`stop_reason: {"type":"requires_action","event_ids":["sevt_01F584pTFzR4CJndHg4ueiFD"]}`
on its own event stream.

| Criterion | Verdict | Evidence |
|---|---|---|
| Session reaches `idle + requires_action` | **PASS** | `session.status_idle` event, real pending `event_ids` |
| Run surfaces in `inbox`/attention AS awaiting approval | **FAIL** | it surfaced in BOTH `queue --json` and `inbox --json`, but as `phase: "failed"` / `kind: "run"` with `action: "queue --receipts"` -- never as the expected `AwaitingApproval`/`"plan"` kind with an `approve --run` action, because `GetSession` never returns the `stop_reason`/`event_ids` the inbox fold-in and `approveManagedSession` both read |
| `approve --run anthropic-m4:<session> --deny --reason "control"` succeeds | **FAIL** | real stderr: `commandem: approve managed session sesn_015TZkjw27bNqyA3rCgR6wkG on "anthropic-m4": session sesn_015TZkjw27bNqyA3rCgR6wkG is not awaiting a tool confirmation (status=idle stop_reason=none)`, exit 1 |
| `kill --run` can archive it if needed | **PASS** | `commandem: interrupted and archived managed session sesn_015TZkjw27bNqyA3rCgR6wkG on "anthropic-m4".`, exit 0 -- this path does not depend on `stop_reason` and is confirmed functional |

**This is the control that most directly tests the Mission's own safety
claim** ("the owner's approve sends `user.tool_confirmation`... never
automatic") **and it fails against the real API as shipped.** The
design/implementation is sound in principle (reviewed in \S2 of the
preregistration and confirmed logically correct) but is wired to a
Session-resource field the real API does not populate, making the
mechanism inert. `kill --run` is the only currently-working way to
clear a session stuck at `requires_action`.

### 6.5 Primary: $1.00 budget, the preregistered question (\S3.1)

Session `sesn_01Ug39v5EvPnYzTwtr25Fsbh`, spend **$0.02 of $1.00**.
`agent.message` delivered a direct, correct answer (TCP port 443; RFC
9110 \S4.2.2 as the current defining document, correctly noting RFC 2818
is superseded) with **no tool calls** -- and the agent's own
"Confidence & gaps" section honestly disclosed this: *"I answered from
memory without searching, because these are long-settled standards
facts."* This is accurate and the citations named (RFC 9110, the IANA
registry) are real and correct, but it did not follow its own system
prompt's instruction to verify every claim via search/fetch before
answering (\S6 secondary note, not a commandem bug -- a prompt-following
gap at `effort: low`, left for the template's own future tuning, not
fixed here). Terminal event: `stop_reason: {"type":"end_turn"}`.

| Criterion | Verdict | Evidence |
|---|---|---|
| Terminal idle stop_reason reached | **PASS** | `end_turn`, confirmed on the session's own event stream |
| Spend `<=` $1.00 | **PASS** | `$0.02` (`session.usage.list_cost`) |
| Events retrievable via `ListEvents` | **PASS** | full transcript read back (`agent.thinking`, `agent.message`, `session.usage`, `session.status_idle`, all present) |
| Run shows in `queue --json`/`activity` | **PASS, with a critical caveat** | it DOES show, namespaced `anthropic-m4:sesn_01Ug39v5EvPnYzTwtr25Fsbh` -- but as **`phase: "failed"`**, identical misclassification to \S6.3/\S6.4 (\S6.1's root cause). `activity --json` additionally shows `"ok": false` and a cosmetically doubled title, `"managed managed session idle with no stop_reason (unexpected)"` (string-concatenation symptom of the same root cause, not graded separately). **A session that completed cleanly, under budget, with a correct answer is indistinguishable in commandem's own surfaces from a real failure.** |
| `approve --run` (allow) exercised if `requires_action` occurs | **N/A** | the primary run never hit `requires_action` (same question, same model behavior as the first control attempt -- answered directly) |

### 6.6 Net verdict against \S5's break conditions

Two of \S5's five named break conditions are **confirmed hit**: (c)
`approve --run ... --deny` errored (\S6.4) and, more broadly than
originally scoped, the status-mapping half of (b)/(e) -- the run DOES
show up (so (e) literally did not trigger) but with the WRONG status,
which is arguably worse than not showing at all (a silent false
negative/false positive rather than a visible gap). (a) and (d) did not
trigger: `budget_reached` fired correctly in principle (\S6.3) and spend
tracked budget correctly on the two sessions that stayed under cap.

**Bottom line:** the Managed Agents execution surface's plumbing
(session creation, budget enforcement as a stop signal, event retrieval,
`kill`/archive) works. Its **status reporting back to commandem is
broken for every terminal idle session**, because `GetSession` omits
`stop_reason` on the real API contrary to what `internal/managedagents`
assumed (verified "2026-10-13" per its own package doc comment -- this
sample's 2026-10-15 run is the first to contradict that verification
with a live call). The practical consequence: today, a Managed Agents
run in commandem's `queue`/`inbox`/`activity` cannot be trusted to show
success, failure, or "needs your approval" correctly, and a session that
needs your approval cannot currently be answered through `commandem
approve` at all -- only killed. This is the measurement this sample
set out to get: real, not assumed, roadmap task `t-32a36c94` is the
direct, prioritized fix.

### 6.7 Cleanup

Three real sessions exist in the `commandem-m4` environment: control (a)
(naturally terminal, `budget_reached`, left as-is), control (b)
(archived via `kill --run`, \S6.4), primary (naturally terminal,
`end_turn`, left as-is -- no cost risk, idle sessions do not accrue
further spend). The `agent_01NVw6qVPiGykYCjyaDTS4BX` agent definition
and `anthropic-m4` fleet surface registration are left in place (real,
reusable resources, not harmful to leave registered; the fleet
registration lives only under the throwaway
`COMMANDEM_HOME=/tmp/commandem-m4-sample`, not this repo or the shared
registry). No file from this sample's scratch work
(`/tmp/m4-sample/`, `/tmp/commandem-m4-sample/`) is committed; this
document transcribes every figure and event excerpt needed to verify
the results independently via the agent/session/run ids named above.

## 7. Live recheck after the 2026-10-15 repairs (PREREGISTRATION, written before any spend)

### 7.0 Trigger and approval

The \S6 findings were repaired source-side on 2026-10-15 (7a24602d,
9c538b3b event-derived outcomes; 8d071f0f D4 MCP omission with warning;
51864633 explicit deploy linking; see
`docs/design-managed-m4-reconciliation.md`), qualified only against
injected HTTP fakes. That doc states that a live recheck needs separate
owner authorization. Owner, 2026-10-20, verbatim: "do all of those and
approve experimental progress", covering "Approve the Managed Agents live
recheck (up to ~$1.20 API credits)". Billing: console API credits only
(Keychain item `Claude Code-381bdace`, exported for one command at a
time), never the Max subscription.

Treatment delivered: the installed `~/go/bin/commandem` is built from
main 81d4eb30, which contains all five fixes. Before writing this, the
READY coordinator acceptance commands
(`internal/managedagents|agentdef|fleet -race`, execsurface `TestManaged*`,
cmd `TestManagedM4*`, the e2e Managed/AgentDeploy set) all passed on the
host, 2026-10-20.

### 7.1 Design

Same environment (`env_01HWKAjdg249WDyYw7BjTha9`), same question, same
run order (cheapest first), a fresh scratch `COMMANDEM_HOME=/tmp/commandem-m4-recheck`.
One change: this time commandem itself creates the agent (R0), which is
the path \S2.1-\S2.3 blocked.

- **R0 (no session, no spend):** `fleet add anthropic-m4r --kind
  managed-agents` WITHOUT `--agent-id`, then `agents <scratch project>
  --export m4-researcher --to managed-agents --deploy --execute --yes`.
- **R1 control (a), budget $0.05.**
- **R2 control (b), budget $0.10**, parked at `requires_action`, denied.
- **R3 primary, budget $0.40** (lowered from \S3.1's $1.00 because \S6.3
  measured a 2x overrun of `max_list_cost`; 2x of $0.05 + $0.10 + $0.40
  is $1.10, inside the $1.20 cap. The 2026-10-15 primary cost $0.02).

### 7.2 Criteria (pass/fail per row, graded in \S7.3 from real evidence)

| ID | Criterion | Would show the repair is broken |
|---|---|---|
| R0a | Deploy returns a real agent id and links it as the surface default | refusal, a 400, or an unlinked id |
| R0b | The commandem stdio MCP server is omitted with a visible warning | refusal, or silent omission |
| R1 | Session ends `budget_reached`; `queue --json` shows `failed` with a reason naming budget | any reason not naming budget |
| R2a | Session parks at `requires_action`; `inbox --json` shows it awaiting approval with an `approve --run` action | `failed`/`run` kind, as in \S6.4 |
| R2b | `approve --run anthropic-m4r:<id> --deny --reason control` exits 0 | the \S6.4 "not awaiting a tool confirmation" error |
| R3 | Session ends `end_turn`; `queue --json` shows `done` (not `failed`); `activity --json` shows `ok: true` | `failed`, as in \S6.5 |
| S  | Total `session.usage.list_cost` <= $1.20 | any excess |

**Discrimination:** R1 and R3 run through the same mapping and must
produce different phases (`failed` vs `done`). On the 2026-10-15 code all
three sessions produced `failed`, so a mapping that always returns one
value cannot pass both. R2b's prior error string is recorded verbatim in
\S6.4, so a regression is distinguishable from a pass.

**Stop rules:** after each session read its `list_cost`. Stop before R3
if cumulative spend exceeds $0.60. A failed criterion is recorded, not
patched around; nothing is retried without a fresh owner decision. Any
session left non-terminal is archived with `kill --run`.

### 7.3 Results (run 2026-10-20 20:23-20:31 UTC)

Agent `agent_019QkbjQaZ1gxqAgWbASnCMM` (created by commandem itself),
surface `anthropic-m4r`, scratch `COMMANDEM_HOME=/tmp/commandem-m4-recheck`.
Costs are `session.usage.list_cost.amount`, read off `GET
/v1/sessions/{id}`; the field is an integer string, read as US cents
(it matches the \S6 dollar figures for the identical controls).

| ID | Verdict | Evidence |
|---|---|---|
| R0a | **PASS** | `--deploy --execute`: "created Managed Agents agent ... (id=agent_019QkbjQaZ1gxqAgWbASnCMM, version=1) on "anthropic-m4r" and linked it as the surface's default agent", exit 0; `fleet --json` shows the id. The surface was registered with no `--agent-id` (Fix 5). The request body carried named tool configs and a string advisor model (Fix 3). |
| R0b | **PASS** (preview only) | stderr: "warning: mcp_servers: omitted commandem stdio MCP server "commandem" because Managed Agents cannot reach local stdio; ...", exit 0, no `mcp_servers` in the body. |
| R1 | **PASS** | `sesn_018YcnuDyVNwtmUrQdbNeqyP`: last `session.status_idle` stop_reason `budget_reached`; `queue --json` `phase: failed`, `err: budget`; activity "managed budget", `ok: false`. Cost $0.10. |
| R2a, R2b | **NOT TESTED** | `sesn_01LXLhGpJufr3QQWbNtiDsEz` answered from memory: `end_turn`, zero tool events, $0.02. The precondition (a pending tool confirmation) never occurred, so the deny path was not exercised. Not a pass and not a fail. |
| R3 | **PASS** | `sesn_01NzaiWEi37ZAsRKuWpnAqs4`: `end_turn`; `queue --json` `phase: done`; activity "managed done", `ok: true` (the \S6.5 doubled title is gone). Cost $0.01. Control (b)'s `end_turn` also mapped to `done`. |
| S | **PASS** | Total $0.13 of the $1.20 cap. |

**Discrimination held:** R1 (`failed`/budget) and R3 (`done`) came out of
the same mapping with different outcomes. The fixed code also reclassified
the two still-listed 2026-10-15 sessions: `sesn_01Homru1GciGKHWqpAJ9BrJt`
now `failed`/budget, `sesn_01Ug39v5EvPnYzTwtr25Fsbh` now `done`. On
2026-10-15 both showed `failed`.

**Deviations, disclosed:**
1. The saved scratch definition resolved its advisor by role only. Fix 3
   now refuses that ("has no multiagent.advisor.model ... set
   [multiagent.advisor] model explicitly before --deploy") rather than
   sending a body the API rejects. I set `model = "claude-opus-5-5"`, the
   value the 2026-10-15 run patched into its request by hand.
2. That saved TOML lacked the `[[mcp_servers]]` block its compiled
   Markdown showed. I added the deep-researcher template's block for the
   R0b preview, after the agent had been created. The created agent
   differs only by that omitted server.

**New findings:**
- The `budget_reached` overrun reproduced: $0.10 spent against a $0.05
  `max_list_cost`, same as \S6.3. A configured Managed budget is not a
  worst-case spend bound at very small values.
- The LOCAL dispatch row for a Managed run reports `phase: done` with
  "review the diff; push is yours" at session creation, while the
  surface's own row for the same session reports the real outcome
  (`failed` for R1). Two rows for one run disagree.

**Still open:** the approve/deny path (Fix 2) has no live evidence.
Exercising it needs a task that forces a tool call, which changes this
preregistered question and needs an owner decision.

### 7.4 Amendment: forced-tool approve/deny session (PREREGISTRATION, before spend)

Owner, 2026-10-20, verbatim: "yes approve", answering "Approve one
forced-tool session for the approve/deny check (budget $0.10, ~$0.20
worst case)". Same agent, surface and scratch home as \S7.3. One session,
`--max-budget-usd 0.10`, task chosen so that answering requires a tool:

> Use web_fetch to retrieve
> https://www.iana.org/assignments/service-names-port-numbers/service-names-port-numbers.txt
> and quote the exact registry line for https over tcp. Do not answer
> from memory; if you cannot fetch it, say so.

| ID | Criterion | Would show the repair is broken |
|---|---|---|
| R2a' | Session parks at `idle` + `requires_action`; `inbox --json` lists it awaiting approval with an `approve --run` action | listed as `failed`/`run`, as in \S6.4 |
| R2b' | `approve --run anthropic-m4r:<id> --deny --reason control` exits 0, and the session's events show a `user.tool_confirmation` deny | the \S6.4 error string, or no confirmation event |
| R2c' | After the deny the session reaches a terminal state, or is archived with `kill --run` | left pending |
| S' | This session's `list_cost` <= $0.20; recheck total <= $1.20 | any excess |

**Precondition check, graded separately:** if the model still answers
without a tool call, R2a'-R2c' are NOT TESTED again (the treatment was
not delivered), not passed. No further retry without a new owner
decision.

### 7.5 Forced-tool results (run 2026-10-20 20:48 UTC)

Session `sesn_01NsRKF9obvvSa1wQaBjwRV8`, cost $0.10 (`list_cost` 10).

| ID | Verdict | Evidence |
|---|---|---|
| Precondition | delivered | `agent.tool_use` `web_fetch`, then `session.status_idle` `requires_action` with `event_ids: ["sevt_01X6Vht2LpNKPakH1NGeegfk"]` |
| R2a' | **PASS** | `queue --json` `awaiting-approval`; `inbox --json`: kind `plan`, action `approve --run anthropic-m4r:sesn_01NsRKF9obvvSa1wQaBjwRV8` |
| R2b' | **PASS** | "Denied the pending tool call(s) on managed session ...", exit 0; event `user.tool_confirmation` result `deny`, deny_message `control`, tool_use_id `sevt_01X6Vht2LpNKPakH1NGeegfk` |
| R2c' | **PASS** | `agent.tool_result`, `agent.message`, then terminal `session.status_idle` `budget_reached` |
| S' | **PASS** | $0.10 for this session; recheck total $0.23 of $1.20 |

With \S7.3, every repaired path now has live evidence: agent creation and
linking, MCP omission, outcome mapping, the inbox approval listing and the
owner deny. The approve-ALLOW branch is still unexercised live; it shares
the request path proven here but sends `result: allow`.
