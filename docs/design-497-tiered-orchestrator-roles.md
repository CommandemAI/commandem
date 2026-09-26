---
mission_id: m-105fc481
status: draft
---
# Tiered orchestrator: roles (super, worker, research) bound to an agent and model

Phase 497. Architect: fable (design only). Builder: codex via the product
chain, in the order of the task sections below. Audit: fable, after each
landing.

Implementation status (2026-09-26): complete. Sections 1-6 and the raw-session escape
hatch are implemented. `commandem hooks --install` merges the tiering
PreToolUse entry into `~/.claude/settings.json`, `--status` inspects it, and
`--uninstall` removes only Commandem's entry. The mutation preserves unrelated
settings and hooks, refuses malformed JSON rather than replacing it, writes
atomically at mode 0600, refreshes a stale executable path idempotently, and is
blocked inside unattended agent runs. A raw session prepares the same exclusive
worker definition on its first denied edit. The first seven-day receipt report
is now published in the README and as a fixed aggregate artifact. Its 225 rows
all carry the worker role, with 140 demotions and no comparison role, so it
supports routing/attribution operation but deliberately makes no savings claim.

## Trigger

Owner, 2026-09-18: "designate an agent and model as the superagent, then
another to handle simpler tasks like research and different purposes. We
want this orchestrator architecture fully supported and integrated within
this app. Claude is just wasting too many tokens."

## Evidence (read from the code, 2026-09-18)

Routing exists in two disconnected layers and neither can express a role.

1. `internal/llm.Route` (`internal/llm/llm.go:301`) picks a PROVIDER
   (claude/openai/gemini/local/apple) by quality tier. It serves the
   eval/review/suggest verbs and conduct's Decompose, whose call is
   `llm.Route(llm.RoutePref{})` = quality-first = claude every time
   (`cmd/commandem/conduct.go:141`, and Integrate at `:248`).
2. The agent RUNTIME takes the agent and model per invocation:
   `autopilot --agent/--model` (`cmd/commandem/autopilot.go:51-52`),
   `orchestrate --model` (`cmd/commandem/orchestrate.go:81`, workers spawn
   `agents.RunTurn(..., model, ...)` at `:297` and `:774`), the runner runs
   whatever `run.Model` the enqueue stored (`cmd/commandem/runner.go:400,
   453`; `cmdEnqueue` at `cmd/commandem/agentq.go:129` stores `Model:` at
   `:206/:261`), `ask` reads `--model` (`cmd/commandem/verbs.go:1505`).
   Nothing chooses agent or model by task class; the empty default is
   claude at the flag's default tier.
3. The only preference is the global `agent` pref for `open`
   (`cmd/commandem/prefs.go:128`, `internal/support/prefs.go:172`).
4. Receipts carry `Model` and `CostUSD` (`internal/agents/receipt.go`), so
   the spend is measurable (`tokens --by-model`) but not steerable.
5. `AgentRun` (`internal/agents/runs.go:86`) has `Model`, `Effort`, `Kind`,
   no role.

## Mechanism

"The superagent plans and reviews; cheaper agents implement and research"
cannot be stated anywhere except as hand-typed flags on each run, so the
default (claude, frontier tier) is what every unattended path spends.

## Change

Additive. No guardrail changes. Explicit `--agent`/`--model` flags always
win over a role binding (the escape hatch).

### 1. Role table (settings + manifest)

- `internal/roles` (new package): `type Role string` with the four
  built-ins `super`, `worker`, `research`, `trivial`; `type Binding
  {Agent, Model string}`; `Parse("agent/model") (Binding, error)` (agent
  must be one of `agentcli.Names()` plus `local`/`apple`; model is free
  text, may be empty meaning the agent's default; `"claude"` alone is
  valid).
- settings.toml `[roles]` table: `super`, `worker`, `research`, `trivial`
  as `agent/model` strings, registered in `cmd/commandem/prefs.go`
  `knownPrefs` as `roles.super` etc. (the KnownPrefs guard; validation via
  `roles.Parse`). Persisted on `support.Preferences` as
  `Roles map[string]string` with json/toml tag `roles`.
- Per-project override: `[roles]` table in commandem.toml on
  `registry.ProjectConfig` (`Roles map[string]string`, toml tag `roles`),
  manifest over global over built-in default, the forge/hooks precedent
  (`registry.ForgeOrDefault`).
- Built-in defaults when nothing is set: `super = claude/opus`,
  `worker = claude/sonnet`, `research = claude/haiku`, `trivial = apple`
  (falls back to `local` then `claude/haiku` when the apple helper is not
  available, the existing cost-first band). Defaults keep today's
  behavior safe: claude everywhere, cheaper tiers where the doctrine
  already says so.
- `roles.Resolve(cfg registry.ProjectConfig, prefs support.Preferences,
  role Role) (Binding, source string)`; `source` is `manifest`, `global`
  or `default`.

### 2. Verb: `commandem roles`

- `roles [<pattern>]` prints the table (role, agent/model, source);
  `--json` emits `{"roles":[{role, agent, model, source}]}`.
- `roles set <role> <agent/model> [<pattern>]` writes the global pref, or
  the project's manifest `[roles]` when a pattern is given
  (`registry.WriteManifestFields`, comment-preserving, section-scoped
  like `policy add`).
- Refused inside an unattended run (add `roles` to `agentSelfVerbs` in
  `cmd/commandem/plugin.go`): a run must never rebind its own tier.

### 3. Resolver at every spawn seam

Each seam: resolve when the explicit flag is empty, and print one
disclosure line on stderr at spawn:
`commandem: role <role> -> <agent>/<model> (<source>)`.

| seam | role | anchor |
|---|---|---|
| conduct Decompose + Integrate | super | `conduct.go:141`, `:248` (route the provider by the super binding's agent: `llm.Route` gains `RoutePref.Prefer string` = agent name; a `claude/opus` binding sets the claude provider's model) |
| conduct / orchestrate / recipe-run workers | worker | `orchestrate.go:297`, `:774` (agent from binding: claude -> `agents.RunTurn`, else `agents.UnattendedTurn` via `LookupTurnAgent`, the autopilot `--agent` precedent; non-claude requires the verify gate exactly as autopilot does) |
| autopilot with no `--agent`/`--model` | worker | `autopilot.go:51-52` |
| runner | the run's `Role` | `runner.go:400` (plan) and `:453` (execute); `AgentRun` gains `Role string` (additive, omitempty); a plan-only run with no role resolves as research |
| enqueue / handoff / assist | worker (flag `--role` overrides; assist defaults research) | `agentq.go:206/:261`, `handoff.go`, `assist.go` |
| ask | research | `verbs.go:1505` |
| review / audit judges when `--model` is empty | super | `review.go`, `audit.go` |

### 4. Receipts, usage, disclosure

- `Receipt.Role string` (json `role`, omitempty) set by every
  `AppendReceipt` site (the phase-491 pattern; six sites).
- `queue --receipts` prints `role=<r>`; `usage --fleet --json` rows gain an
  optional `by_role` breakdown from receipts (spend per role, last 7 days).

### 5. App: token tiering as a KEY FEATURE (owner 2026-09-18)

Owner: "where's the UI to handle the superagent, agent representative and
task preferences? make this a key feature; people on reddit are trying to
optimize tokens" (r/Anthropic 1wjgk8k, "hook blocking fable edits, forcing
sonnet to edit": a PreToolUse hook that refuses Edit/Write for the
frontier model so it must delegate edits to a cheaper one; the thread body
could not be fetched from this machine, the title states the pattern).
Commandem already owns every piece of that pattern (the PreToolUse gate in
`cmd/commandem/chathook.go`, subagents, `handoff`, receipts with cost) and
the roles table from parts 1-2; the feature is making it one surface.

5a. WHERE IT LIVES: the Agents & models manager
(`menubar/Sources/CommandemMenuBar/AgentModelPreferences.swift`,
`AgentModelSettingsView`, snapshot `58-agent-model-manager.png`). The left
rail lists agents; add a first rail entry **"Roles"** above them (pinned,
not hideable). Its detail pane has three groups, all scoped by the
existing "Defaults: All projects / <project>" picker (global pref vs the
project's manifest `[roles]`):

- **Role bindings**: super / worker / research rows, each an agent Picker
  (the shown agents from this same manager) + a model Picker fed by that
  agent's model catalog (`ChatProviderModels`), + the source caption
  (default / global / manifest). Trivial is shown read-only with the
  doctrine note. Writes go through `commandem roles set`.
- **Task preferences**: a table mapping TASK KINDS to roles, editable
  Pickers over the four roles. Kinds are the seams from section 3, named
  for a human: Plan & decompose (super), Review & audit (super),
  Implement (worker), Research & plan-only runs (research), Commit
  messages & chips (trivial). Persisted as `[roles.tasks]` (settings +
  manifest; keys `plan`, `review`, `implement`, `research`, `trivial`),
  validated in knownPrefs; the resolver's seam table reads the kind's
  role from here instead of the hard-coded default, so the owner can send
  Review to worker or Implement to super without touching code. `roles
  --json` gains `tasks: [{kind, role}]`.
- **Enforcement** ("Super agent delegates edits"). Ground truth: the
  r/Anthropic thread (owner pasted it 2026-09-18) and its gist
  (matkatmusic/d1fa777f23894c0eb199404aa2377cc7, `block-parent-edits.ts` +
  `hooks.json`): a PreToolUse hook on `Edit|Write|NotebookEdit|Bash` that
  (a) detects the PARENT session's model from the transcript's last
  assistant `message.model` (claude-fable-*), (b) exempts plan mode,
  (c) treats hook input with `agent_id`/`agent_type` as a SUBAGENT, which
  may edit, (d) refuses the subagent too when
  `CLAUDE_CODE_SUBAGENT_MODEL` is itself a Fable model and tells the user
  to change it, (e) for Bash, denies only MUTATING commands after
  stripping quoted strings: `>`/`>>` redirects to a real file (not
  /dev/null, not fd dups), heredocs, `cp|mv|rm|mkdir|touch|chmod` at a
  command boundary, a `-o <path>` output flag (except after rg/grep),
  `sd` / `sed -i`, `tee`; (f) the deny reason instructs: delegate to a
  subagent, and RESUME an existing one with SendMessage rather than
  spawning another. OP's evidence: statusline in/out tokens for the main
  session drop "significantly" when Fable directs Sonnet (fable medium vs
  sonnet high); a commenter's objection ("prompting costs as many tokens
  as editing") is exactly what our by_role receipts settle with numbers.
  OP also runs a second hook that refuses reading files over 250 lines
  to keep context small.

  Commandem's version, as a switch not a script:
  - Pref `roles.enforce_edits = off | delegate` (default off; manifest
    override under `[roles]`); disclosed at spawn.
  - Model signal: the chat proxy / autopilot export `COMMANDEM_CHAT_MODEL`
    (resolved alias or id) into the hook env; fallback to the gist's
    transcript read (last assistant `message.model`) when the env is
    absent, so an adopted session is covered too; fail OPEN when neither
    is known (log once).
  - Scope: parent session only; hook input carrying `agent_id` or
    `agent_type` is a subagent and may edit. Plan mode is exempt.
  - Delegate guard: if the WORKER binding resolves to the same model
    family as the super binding, refuse the subagent as well and flash
    "worker binding is the super model; change it in Agents & models >
    Roles" (the gist's CLAUDE_CODE_SUBAGENT_MODEL check, expressed in our
    table). Commandem sets `CLAUDE_CODE_SUBAGENT_MODEL` from the worker
    binding at spawn, so native subagents inherit the tier.
  - Bash: the gist's mutation classes, ported to Go with the quoted-string
    strip, unit-tested with the gist's own examples plus `git commit`
    (allowed: not a file mutation by these rules) and `sed -i` (denied).
  - Reason text names the worker binding and the two routes (resume the
    worker subagent via SendMessage if one edited this session, else
    spawn it; `commandem handoff --role worker` for a non-claude worker).
  - Bindings gain EFFORT: `agent/model@effort` (e.g. `claude/opus@medium`,
    `claude/sonnet@high`), applied wherever the seam passes effort.
  - Optional context hygiene, off by default: `roles.read_cap_lines = N`
    makes the gate WARN (not deny) on a Read of a file over N lines with
    no offset/limit, suggesting a ranged read; a separate toggle in the
    Roles pane.
  - Every refusal is audited (policy_audit.jsonl kind=tier);
    `usage --fleet --json` reports `delegated_edits` next to `by_role`, and
    the spend widget shows both, so the saving is a number.
  - Honest scope: governs commandem-driven chats and autopilot (the gate
    is ours); a raw `claude` session outside commandem is not gated, and
    `commandem hooks --install` is the escape hatch that writes the same
    rule into `~/.claude/settings.json` for those.

5b. WHERE IT SHOWS: the Command Center Broadcast/Queue forms get the
binding caption (unchanged from the earlier draft), and the spend widget
(phase 496, `by_role`) shows the split so the saving is a number, not a
feeling: "super $x · worker $y · research $z (7d)" plus, when enforcement
is on, the count of delegated edits.

5c. WHERE IT IS SOLD: one README section, "Token tiering", written from
the receipts after a week of use (no claim without the number).

### 6. The super agent is used CONSERVATIVELY (owner 2026-09-18): demotion by complexity, escalation on demand

Owner: "think of the superagent as the agent that should be used
conservatively. You wouldn't bother the superagent with remedial requests;
those should be redirected to underlings." Section 5's gate stops the super
agent from doing worker work; nothing yet stops worker-grade requests from
REACHING it. Part 5 closes that in both directions.

Ingredient that already exists: `llm.EstimateComplexity` (free,
deterministic; tiers trivial / simple / moderate / hard; `commandem
complexity` prints it; the chat pane's ChatModelNudge already SUGGESTS a
cheaper model from it). Measured 2026-09-18: "fix the typo in README" ->
trivial (-2); a concurrency refactor with tests -> hard (8).

6a. DEMOTION (unattended seams). Pref `roles.super_floor = hard | moderate
| off` (default `hard`): the minimum complexity tier that EARNS the super
binding. At every seam that resolves a role from a task kind (section 3),
when the resolved role is super and no explicit --agent/--model/--role was
given, score the task text; below the floor, demote: trivial -> trivial
role, simple -> research for plan-only / read-only kinds and worker for
implement kinds, moderate -> worker (when floor=hard). Disclose it:
`commandem: role super demoted to worker (simple: <reason>); pass --role
super to insist`. Conduct's Decompose stays super (decomposition is the
super job by definition) but a goal scored trivial/simple is not
decomposed at all: it is dispatched as ONE worker task with a disclosure.
Review/audit judges demote only for trivial diffs (a one-line change does
not need the super judge).

6b. INTERACTIVE (commandem chat). Invert the default: a session opened with
the SUPER model while `roles.enforce_edits = delegate` or `roles.super_floor
!= off` treats the super model as SUMMONED, not standing. Per turn, the
existing nudge becomes a routing decision made BEFORE spend: the composer
scores the draft (already free); below the floor the turn is sent on the
worker binding via the existing model-switch restart (`CommandemChat`
model-switch flow, resume-preserving), with a one-line chip "sent to
worker (simple); tap to insist on super". At or above the floor, or when
the draft summons (`@super`, or the existing Commander summon), the turn
goes to super. The switch is sticky per direction only for the turn: the
next draft is scored again. Cost: one `commandem complexity --json` per
send (already the nudge's cost). Never switch a turn that continues an
in-flight tool run.

6c. ESCALATION ON DEMAND. A worker/research turn may ask for the super
agent: the worker subagent definition gains the instruction "if the task
needs architecture or a judgment call, reply ESCALATE: <question> and
stop"; the runner/autopilot loop treats an ESCALATE line like a blocked
note but re-runs the turn on the super binding once (disclosed, audited
kind=escalate), then returns to the worker. Interactive chat renders the
ESCALATE reply with a "Summon super" chip. Escalations are counted next
to delegated_edits (`escalations`, `demotions`), so the Roles pane's spend
readout shows: spend by role, edits delegated, requests demoted, turns
escalated.

6d. UI: the Roles pane's Enforcement group gains "Super agent floor"
(hard / moderate / off) with the explanation; the composer chip and the
ESCALATE chip are the only new chat surfaces. EFFORT IS EDITABLE (owner
2026-09-18: "make sure that effort levels can be modified"): every role
row in the Roles pane gains an Effort picker beside the model picker
(the chat picker's effort vocabulary plus "agent default"), global or per
project, writing the `agent/model@effort` form through `roles set`; the
binding caption everywhere (spawn line, Command Center caption, roles
table) prints the effort; and demotion sets effort with the tier
(trivial -> low, simple -> the research/worker binding's own effort,
escalation -> the super binding's effort), so "conservative" applies to
thinking budget as well as model.

Honest limits: the scorer is a heuristic (its accuracy is measured in
internal/llm's complexity_eval_test with a labelled corpus; extend that
corpus with the demotion cases rather than trusting vibes); a demoted
turn that the worker cannot handle costs one worker turn before the
escalation, which is the intended trade.

## Honest limits

- A codex worker under a subscription reports no cost; `--max-turns` is
  the operative cap and the spawn line already says so.
- A research role on a local model is only as good as that model; the
  "local models are a token-efficiency feature for trivial tasks" doctrine
  holds. The default research binding is claude/haiku for that reason.
- Roles do not make claude's own in-session subagents cheaper; that stays
  the chat model nudge's job.

## Verify gate (what codex is graded on)

- `commandem roles --json` emits four roles with `source`; `roles set
  worker codex/gpt-5-codex` round-trips through `prefs --json`.
- `conduct --json` dry run names role/agent/model per subtask: Decompose
  on super, each worker on worker (test with a fake Querier, the existing
  conductor test pattern).
- `TestRunnerResolvesPlanOnlyToResearch`, `TestAutopilotDefaultsToWorkerRole`
  (a fake agent binary, `COMMANDEM_CLAUDE_BIN` pattern), a receipt carries
  `role`.
- `roles` refused under `COMMANDEM_AGENT_RUN=1` (agentSelfGate test).
- Swift: `RolesSettingsTests` asserts the Roles rail entry renders the three
  binding rows and the task-preference table from a fixture `roles --json`
  payload; `TierGateTests` (Go) pins that with `roles.enforce_edits=delegate`
  and `COMMANDEM_CHAT_MODEL` equal to the super binding, Edit/Write are
  denied with a reason naming the worker binding, and allowed otherwise.

## Confidence

The seams are enumerated from the code, not guessed. The one design
judgment is the default table; it is chosen to change nothing until the
owner sets a binding.
