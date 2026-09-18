---
status: draft
---
# Tiered orchestrator: roles (super, worker, research) bound to an agent and model

Phase 497. Architect: fable (design only). Builder: codex via the product
chain, in the order of the task sections below. Audit: fable, after each
landing.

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

### 5. App

- Settings, the agent-and-model manager (shipped 2026-09-17): a "Roles"
  section with three rows (super / worker / research; trivial stays a
  doctrine constant) each an agent picker + model field, writing through
  `commandem roles set`.
- Command Center Broadcast/Queue forms: a caption under the goal field
  naming the resolved binding ("workers: codex/gpt-5-codex, plan:
  claude/opus") read from `roles --json`, so the spend is visible before
  dispatch.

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
- Swift: `RolesSettingsTests` asserts the three rows render the bindings
  from a fixture `roles --json` payload.

## Confidence

The seams are enumerated from the code, not guessed. The one design
judgment is the default table; it is chosen to change nothing until the
owner sets a binding.
