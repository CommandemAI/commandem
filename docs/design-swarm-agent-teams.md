# Swarm agent teams: Agent Builder definitions per swarm worker

Draft, 2026-11-03. Design only. No product code is changed by this document.
Lane: claude-teamsdesign. Owner request (queued): "let swarm templates assign
Agent Builder definitions per worker (teams of custom agents)".

All `file:line` references are to the tree at `e8e060179` (main at the time of
writing). Anything not verified is marked **UNVERIFIED** and collected in the
last section.

## 1. Trigger, evidence, mechanism, proposal

**Trigger.** A swarm template roster says which project and task each worker
gets, plus optional routing. It cannot say "this worker is the read-only
bug-hunter auditor, that one is the spec extractor". The Agent Builder already
produces those named, reviewable definitions.

**Evidence (current behaviour).**

- A template worker row carries only `project`, `task`, `role`, `agent`,
  `model`, `effort`, `account`, `verify`
  (`internal/swarmtemplate/template.go:58-67`). There is no definition field.
- The template parser rejects every unknown key
  (`internal/swarmtemplate/template.go:115-117`), so a template written with a
  new key fails closed on a binary that does not know it.
- Per-worker routing is merged as template `[routing]` first, then the worker's
  own non-empty fields (`cmd/commandem/swarm_template.go:409-417`) and handed
  to the shared dispatch core as an `initialWorkerRoute`
  (`cmd/commandem/swarm_template.go:396`, `cmd/commandem/orchestrate.go:1038-1077`).
- **Nothing in the dispatch path reads an Agent Builder definition.** The only
  `cmd/` consumers of `internal/agentdef` are the `agents` verb files, the
  outcome-gate and schedule-rule helpers, and owned reminders
  (`cmd/commandem/agentsdef.go`, `agentsdef_outcome_gate.go`,
  `agentsdef_schedule_rule.go`, `agentsdef_properties.go`,
  `agentsdef_managed_warnings.go`, `reminders_owned.go`; found by
  `grep -rln 'internal/agentdef"' cmd internal`).
- The compile targets (`internal/agentdef/compile`) render a definition into an
  engine's native subagent FILE (`.claude/agents/<slug>.md`,
  `.codex/agents/<slug>.toml`, ...). A swarm worker is not a native subagent
  invocation: it is a whole autopilot run built from `roleWorkerTurn`
  (`cmd/commandem/role_runtime.go:146-160`). The compiled files therefore do
  not reach a swarm worker by themselves. The `local` target has no file at all
  and compiles to an empty plan (`internal/agentdef/compile/local.go:20-22`).
- The design record already intended this link: "The worker definitions a
  template uses are saved agent definitions, the equivalent of
  `predefined_agents`" (`docs/design-agent-builder.md:591-593`), and the Swarm
  lead template was held until `swarm run` existed
  (`docs/design-agent-builder.md:1314-1318`). A reverse link exists:
  `multiagent.workflows.swarm_template` names a template from a definition
  (`internal/agentdef/agentdef.go:156-161`).
- Shipped scope boundary, restated in CLAUDE.md: templates refuse to capture
  per-worker loadouts (`cmd/commandem/swarm_template.go:264-266`); a template
  with `routing.loadout` is preview-only
  (`cmd/commandem/swarm_template.go:368-371`, `535-537`); `decompose` is refused
  (`cmd/commandem/swarm_template.go:337-339`); `swarm run` has no detach
  (`cmd/commandem/swarm_template.go:506-508`). This design changes none of those.

**Mechanism of the gap.** The dispatch seam takes five routing strings
(`role, agent, account, model, effort`) and a verify command
(`cmd/commandem/orchestrate.go:1040-1041`). A definition has more than that
(system prompt, tool allowlist, permission mode, MCP servers, skills, ...), and
each engine can honour a different subset. There is no resolver, no projection
from definition to worker, no record of which definition a worker used, and no
pin.

**Proposal in one paragraph.** Add an optional `definition` reference to a
template worker (and as a template-wide default). At preview, resolve each
reference to an immutable snapshot (bytes plus sha256), project it onto the
worker for that worker's engine, and show exactly what will be honoured and
what will not. Execution applies only the snapshot captured at compile time,
never a re-read. A definition can only narrow what a worker may do relative to
the fleet policy floor, never widen it. A field that the chosen engine cannot
honour, and that matters for safety, refuses execution rather than being
silently dropped.

## 2. Positioning check (CLAUDE.md "competitor claims discipline")

- The power-user test ("can plain `claude` do this?") partly passes for the
  single-engine piece: the installed Claude Code (2.1.317) has `--agent`,
  `--agents <json>`, `--append-system-prompt`, `--tools`, `--allowedTools` and
  `--disallowedTools` (`claude --help`, read locally 2026-11-03). Running one
  custom agent on one engine is therefore a convenience, not a moat.
- Other vendors document their own subagent or team features; the dated source
  list is `docs/fleet-swarm-experiments.md`, last re-run 2026-09-19 per
  CLAUDE.md. **This pass did not re-run the official-doc matrix, so this
  document makes no comparative claim.**
- The only claim this feature can honestly support is the combination CLAUDE.md
  already names: heterogeneous engines in one roster, under one policy floor,
  with a pinned definition per worker, previewed before spend, and reported per
  worker in user-owned records. **Nothing about this feature has been measured
  yet**, so no "measured" label applies. Section 11 proposes the measurement
  (declared-versus-honoured parity per engine).

## 3. User-facing shape

### 3.1 Template schema (additive)

No new schema key and no version bump of the template file. The template format
has no schema field today; versioning is the store's per-save version number and
a sha256 revision of the file bytes (`internal/swarmtemplate/store.go:197-199`).
New optional keys are the additive change, and the existing unknown-key refusal
(`template.go:115-117`) is what makes an older binary fail closed on a template
that uses them. A template without the new keys must keep exactly the same
bytes, parse and revision as today (golden test, Unit 1).

```toml
name = "audit-team"
description = "Three auditors and a spec extractor"

[caps]
max_turns = 25
max_budget_usd = 7        # PER WORKER. Zero is uncapped. No aggregate cap exists.
fanout = 3
verify = "go test ./internal/swarm/..."

[routing]                 # unchanged; applies to workers that set nothing
definition = "library:worker@2"       # NEW: default for workers with no own definition

[[worker]]
project = "Commandem"
task = "Audit commits abc..def for bugs you can prove"
definition = "project:bug-hunter-auditor"     # NEW: resolved in THIS project
effort = "high"                               # existing field: still wins (see 4.1)

[[worker]]
project = "Commandem"
task = "Extract the open roadmap tasks into JSON"
definition = "library:spec-extractor@3"       # NEW: immutable library version
agent = "codex"                               # a conflict with the definition's engine is refused (4.1)
verify = "python3 check.py"                   # non-claude workers still need verify
```

Reference grammar (validated at parse, `^(project|library):[a-z0-9-]+(@[1-9][0-9]*)?$`,
slug rules from `agentdef.IsSlug`, `internal/agentdef/agentdef.go:241-251`):

| Ref | Resolves to | Pin |
|---|---|---|
| `library:<slug>@<N>` | `<support>/agent_defs/<slug>/v<N>.toml`, immutable per version (`internal/agentdef/store.go:801-810, 949-993`) | version number plus sha256 of the bytes |
| `library:<slug>` | latest version at preview, then frozen to a number in the preview output | same |
| `project:<slug>` | `.commandem/agents/<slug>.*` in the worker's own registered project (`internal/agentdef/store.go:49-56, 186-204`) | sha256 of the bytes (the file is mutable) |

Constraints refused at parse: `definition` together with `routing.loadout`
(Loadout execution stays unsupported, `swarm_template.go:368-371`); `definition`
together with `task.decompose`; a malformed ref.

### 3.2 `swarm run` preview (no spend, no provider call)

The preview gains, per worker, a `definition` block and a plan revision. Human
form:

```
Template audit-team v4 (a1b2c3d4e5f6) - preview only
Declared caps (PER WORKER): turns=25 budget_usd=7 fanout=3
plan_revision: 9f3c...e1  (pass to --plan-revision to execute exactly this)

1. Commandem  [claude / claude-opus-5-5 @high]  "Audit commits abc..def ..."
   definition  project:bug-hunter-auditor  sha256 7a1e...  (mutable file; pinned by digest)
   honoured    system prompt (as task preamble), model, effort, tools.allow (narrowing only)
   UNHONOURED (quality, will proceed): skills x1
   UNHONOURED (SAFETY, execution refused): permissions.allow_web=true
2. Commandem  [codex / gpt-... @medium]  "Extract the open roadmap tasks ..."
   definition  library:spec-extractor@3  sha256 55c0...
   honoured    system prompt (as task preamble), model, effort, permissions.mode=plan (read-only sandbox)
   UNHONOURED (SAFETY, execution refused): tools.allow (codex has no per-tool list)
Execution: BLOCKED by 2 safety-class unhonoured field(s). Edit the definition or pick another engine.
```

JSON adds, under `swarm_plan.workers[i]`: `definition` (`ref`, `source`,
`library_version`, `sha256`, `schema_version`), `applied` (the resolved
engine/model/effort/role/account that will be used), `honoured[]`,
`unhonoured[]` (each with `field`, `class` = `safety|quality`, `reason`), and at
the plan level `plan_revision` and `execution_available` (false when any
safety-class field is unhonoured). The existing `routing_status: "unvalidated"`
label stays true: preview still does not probe providers
(`swarm_template.go:397`, `351`).

### 3.3 Execute, report

`swarm run NAME --execute [--yes] [--plan-revision HEX]`. The confirmation text
(`swarm_template.go:564-570`) is extended to list each worker's definition ref
and digest prefix next to its declared routing. It must keep the existing
wording that caps are PER WORKER, zero is uncapped and there is no hard
aggregate cap. `swarm show` and `swarm report` print each worker's definition
pin; the `swarm.Worker` record gains an additive optional `definition` object
(section 7).

## 4. Mapping a definition onto a worker at dispatch

### 4.1 Precedence and conflicts

Effective value of each routing field, highest first:

1. the template worker's own explicit field (`template.go:60-66`);
2. the worker's definition (`model.id`, `model.effort`, `routing.role`,
   `routing.engine`, `routing.account`);
3. template `[routing]`;
4. role resolution defaults (`roles.Resolve` through `resolveTaskRunRole`,
   `cmd/commandem/role_runtime.go:177-202`; a changed agent clears the inherited
   model, effort and account, `role_runtime.go:33-41`).

If an explicit field and the definition name **different engines**, preview
fails with an error naming both (Decision 5). Silent override of a reviewed
definition by a stray field would make the preview untruthful. Explicit
`model`/`effort` overrides with the same engine are allowed and shown.

The account named by a definition still goes through `bindDispatchAccount`
(`cmd/commandem/orchestrate.go:1217`), so Profile validation is unchanged. An
account chosen by repo or library content is displayed prominently in preview
because content selects spend.

### 4.2 Field by field

Dispatch engines for a worker are `claude|codex|gemini|antigravity|goose|local`
(`cmd/commandem/autopilot_agent.go:12-33`); the definition `routing.engine`
enum has no `goose` (`internal/agentdef/agentdef.go:18-24`), and `grok` is
refused for unattended use (`autopilot_agent.go:17-27`).

Legend: **H** honoured; **P** honoured only as a task preamble (user-turn text,
not a system channel); **N** cannot be honoured; **?** UNVERIFIED in this pass.
"Safety class" fields refuse execution when N (Decision 2).

| Definition field | Class | claude | codex | gemini | antigravity | local |
|---|---|---|---|---|---|---|
| `system` | quality | P now (v1); `--append-system-prompt` exists in claude 2.1.317 but `claudeArgs` does not pass it (`internal/agents/agents.go:743-763`), so H later (spike S0) | P | P | P | P |
| `model.id` | quality | H via `modelArgs` (`agents.go:767-772`) | H, but a claude-shaped id is refused (compile precedent `internal/agentdef/compile/codex.go`, `looksLikeClaudeModel`); dispatch needs the same check for every non-claude engine | passed through, validity ? | passed through, validity ? | passed through, validity ? |
| `model.effort` | quality | H via `effortArgs` (`agents.go:780-788`) | H (`roles.ValidEffort` accepts minimal..ultra, `internal/roles/roles.go:190-191`) | N (`ValidEffort` allows only `default`, `roles.go:186-194`) | H low/medium/high only (`roles.go:192-193`) | N (same) |
| `model.speed`, `model.inference_geo` | quality | N: no consumer in `cmd/` or `internal/agents` (only `internal/managedagents/agents.go:46`; grep) | N | N | N | N |
| `routing.role` / `engine` / `account` | quality | H through `initialWorkerRoute` (`orchestrate.go:1038-1077`) | H | H | H | H |
| `tools.allow` (capability list) | **safety** | Narrowing only. Candidate mechanisms, none proven: complement entries appended to `--disallowedTools`; `--tools <list>`; run as `--agent <slug>` with `--agents` JSON. Bare `Bash(pattern:*)` allowlists CANNOT be expressed by deny entries (deny wins over allow). **?** | N: codex subagent files have no per-tool list; only `features.shell_tool` on/off (`compile/codex.go`, `codexShellOnlyWarning`). The swarm path runs `codex exec -s workspace-write`, not a subagent file (`internal/agents/agentproxy.go:1147-1155, 1175`) | N (no deny-by-name floor; floor is the native sandbox, `agentproxy.go:1067-1080`) | N | N (tool schemas are owned by the local adapter; **?**) |
| `permissions.mode = plan` | **safety** | Needs plumbing: `roleWorkerTurn` hard-codes `bypassPermissions` (`role_runtime.go:152`); read-only today exists only swarm-wide and detective (`acrossRunOpts.readOnly`, `orchestrate.go:1109, 1506-1519`) | H: `plan` maps to `-s read-only` (`agentproxy.go:1147-1152`), but the unattended path passes the constant `acceptEdits` (`internal/agents/agentautopilot.go:15`), so per-worker plumbing is missing | H candidate: `--approval-mode plan` (`agentproxy.go:1303-1314`), per-worker plumbing missing | ? | ? |
| `permissions.mode = ask` | **safety** | N: an unattended swarm worker has no human to ask (see Decision 3). Note `agentdef.New` defaults new definitions to `ask` (`agentdef.go:219`) | N | N | N | N |
| `permissions.mode = edit` | safety | H (default swarm posture, under the floor) | H (workspace-write) | H | ? | ? |
| `permissions.policy` | n/a | must be `fleet`; enforced by `Validate` (`validate.go:47-49`) | | | | |
| `permissions.allow_web` | **safety** | Would lift WebFetch/curl/wget (`compile/claude.go:142-155`, `agentpolicy.EffectiveDenylistOver`). The swarm execute path never sets `allowWeb` (`swarm_template.go:574`). Refused in v1 (Decision 4) | N: inert, and `validateAgentFlags` already refuses `allowWeb` for non-claude (`autopilot_agent.go:62-64, 72`) | N | N | N |
| `mcp_servers` | **safety** (scope allowlist, `docs/design-agent-builder.md` 4.2) | N at dispatch in v1 (headless `claude -p` has no per-worker MCP wiring in `claudeArgs`); **?** `--mcp-config` not examined | N: codex cannot scope MCP per agent (`compile/codex.go`, `codexMCPWarnings`) | ? | ? | N |
| `skills` | quality | N in v1 | N (`codexSkillsWarnings`) | ? | ? | N |
| `multiagent.subagents` | **safety** (nested spawn, unmeasured) | N in v1 (refuse) | N | N | N | N |
| `multiagent.workflows` | n/a | ignored with a warning: `swarm run --execute` is refused inside an unattended run or plugin (`swarm_template.go:51-56, 304-307`; note `agentSelfGate` in `plugin.go:218` has no `swarm` case, UNVERIFIED whether other swarm verbs are covered there) | | | | |
| `multiagent.advisor` | quality | Existing `hooks.Escalate` is already attached to every non-frozen worker (`orchestrate.go:1491`); the definition's advisor flag neither enables nor disables it in v1. Disclosed | same hook (engine-independent, **?**) | | | |
| `properties.outcome.gate` | quality | Not applied. Swarm verification is the template's `verify` shell command (`swarm_template.go:418-421`); an Agent Builder gate is a different contract (`.commandem/gates/*.json`). Disclosed | same | | | |
| `properties.schedule` | n/a | ignored; schedules never execute (`validate.go:79-81`) | | | | |
| `properties.artifact`, `metadata`, `provenance`, `managed` | n/a | not applied; they are covered by the pinned digest | | | | |

What the table means for the five claims the owner asked about:

- **model/engine**: honourable on every engine except the effort scales noted.
- **permissions**: only `plan` and `edit` can be honoured, `plan` only after
  per-worker plumbing, and not at all on engines marked `?`.
- **tools**: the weakest part. Only claude has a name-based tool surface, and
  expressing an allowlist with narrow Bash patterns needs a mechanism not yet
  proven (S0). On codex, gemini, antigravity and local a `tools.allow` list
  cannot be honoured, so a definition that declares one cannot run there.
- **system prompt**: deliverable everywhere, but only as text in the worker's
  goal, at the single seam where the goal is built
  (`cmd/commandem/orchestrate.go:1493`, `workerGoal := readOnlyGoal(...)`,
  passed to `autopilot.Run`, `orchestrate.go:1499`). The preamble is not a
  system-role instruction and must be described that way.
- **A non-claude engine has no `--disallowedTools` floor.** codex and gemini
  rely on their kernel sandbox; the only unattended guardrail for goose is the
  verify gate; antigravity's floor was not verified here
  (`internal/agents/agentproxy.go:1067-1080, 1437-1450`). So the definition's
  restrictive fields mostly cannot be enforced on those engines, and the
  invariant in 5.1 holds because the definition adds nothing there, not because
  it narrows something.

### 4.3 Safety versus quality classes

An unhonoured **safety** field (`tools.allow`, `permissions.mode` other than
`edit`/honourable `plan`, `permissions.allow_web`, `mcp_servers`,
`multiagent.subagents`) makes `execution_available=false`, and `--execute`
refuses before any run record or worktree exists. An unhonoured **quality**
field (`effort` on gemini, `skills`, `speed`, `inference_geo`, advisor,
outcome gate) is listed in preview and in the confirmation text and execution
proceeds. Rationale: a restriction the owner wrote that is silently dropped is
a false assurance; a missing nicety is not.

## 5. Guardrail invariants

Each invariant names where it is enforced today and the test that will pin it.

**5.1 A definition may never widen the policy floor.**
Today `agentdef.Validate` refuses `tools.allow` entries that equal or extend a
hard-floor command and any `permissions.policy` other than `fleet`
(`validate.go:47-62`, `hardFloorLift` at `123-132`, `policy.HardFloor()` at
`internal/policy/policy.go:105`). That is a shape check on one file. The
dispatch layer must independently guarantee the effective deny set for a claude
worker is a superset of the one computed without the definition:

`deny(worker with def) ⊇ policy.EffectiveFor(dir).UnattendedDenyEntries()`
(`policy.go:240-242, 429-435`), with `allow_web` and any other lift refused
rather than applied. Test: for generated definitions (including ones
`Validate` rejects, fed to the projector directly) assert the superset
property; the projector never emits a removal. For engines without a deny floor
the projector emits no sandbox-affecting change and the unattended mode cap
stays (`capUnattendedModeFor`, `agentproxy.go:1076-1080`).

**5.2 A run may not author its own definition.**
Definition writes (`agents --create/--apply/--convert/--import`, `--deploy
--execute`) are already refused inside an unattended run or a plugin
(CLAUDE.md, `agents` verb entry). Template `save` and `rm` are refused the same
way (`swarm_template.go:51-56, 145-147, 177-179`), and `--execute` is refused
(`swarm_template.go:304-307`). New tests: `swarm run --execute` with a
definition-bearing template under `COMMANDEM_AGENT_RUN=1` and under
`COMMANDEM_PLUGIN=1` is refused and spawns nothing; `swarm template save --file`
with `definition` keys is refused likewise.
**Honest limit:** ordinary file tools can still write
`.commandem/agents/*` or `<support>/agent_defs/*`, because nothing denies writes
to the project tree or support dir (the same limit stated at
`internal/policy/policy.go:250-255`). What this design guarantees is detection
and bounded effect, not prevention: a written definition changes its digest, so
the next preview shows it and an execute bound to an earlier `--plan-revision`
refuses; and the running swarm applies its in-memory snapshot, so a mid-run
edit cannot change a launched or pending worker.

**5.3 Existing self-gates unchanged.** No new verb, no new flag exempt from the
unattended and plugin gates. `swarm template` mutation gate and the execute
gate are reused as is.

**5.4 Caps stay per worker; no pretend aggregate.**
The definition schema has no turn or budget field (`compile/claude.go:21-25`
records this), so a definition cannot raise a cap. Caps come from the template
(`swarm_template.go:542-551`) and autopilot refuses an override above the
authorized caps (`internal/autopilot/autopilot.go:270-290`). Preview and
confirmation keep the wording "PER WORKER (zero is uncapped; no hard aggregate
cap)" (`swarm_template.go:564, 578`). The preview must not compute a team total
and present it as a bound. A definition naming an expensive model or high effort
changes cost, never the cap semantics; the model and effort are shown per
worker.

**5.5 Verify requirement unchanged.** Non-claude workers still need a verify
command (`autopilot_agent.go:74-76`, called for the roster at
`orchestrate.go:1211, 1228`); a definition never supplies or waives it. The
verifier-subversion guard stays on (`swarm_template.go:574`, `verifyGuard:
true`).

**5.6 Policy pin unchanged.** `policy.PinGlobal()` is taken before the first
worker (`swarm_template.go:540`); definitions cannot influence the global
policy file. Project policy is still re-read per turn from the project
manifest, a pre-existing exposure that this design does not widen or fix.

**5.7 Loadouts stay separate.** A Loadout is a routing preset the app expands
(`internal/swarm/swarm.go:228`); it is not a definition. `routing.loadout` stays
preview-only and cannot be combined with `definition`.

## 6. Pinning at preview; drift requires re-preview

**Today.** The compiled plan (project registry rows, task text, template ref)
is captured once per process and stays pinned across confirmation
(`swarm_template.go:358-366`, tests `swarm_template_execute_test.go:417-438,
821-`). There is no preview-to-execute binding across invocations: `swarm run`
and `swarm run --execute` are two independent compiles, and the preview output
carries only the template revision, not a plan revision
(`swarm_template.go:284-293`, flag set `swarm_template.go:511`).

**Proposed.**

1. **Snapshot at compile.** `swarmTemplateCompilePlan` resolves each
   `definition` through read-only loaders and stores in the compiled assignment
   the bytes, parsed definition, and a `DefinitionPin{ref, source,
   library_version, sha256, schema_version}`. Execution applies the stored
   snapshot, never a second disk read, so a TOCTOU edit between confirmation
   and launch (or between worker launches under a fanout limit) cannot change
   what runs.
2. **Plan revision.** `plan_revision = sha256` of canonical JSON of: template
   ref, rendered params, caps, and per worker (project, task, effective routing,
   definition pin, honoured/unhonoured lists). Printed by preview.
3. **Cross-invocation binding.** New `--plan-revision HEX` on `--execute`.
   Execute recompiles and compares; a mismatch refuses before any dispatch and
   names the first drifted worker and which of definition, task or routing
   changed. Required for `--json` or non-interactive `--yes` runs; optional for
   the interactive prompt (Decision 6).
4. **Recorded.** The pin is written to the swarm record's worker row and is
   included in `swarm.PlanRevision` (`internal/swarm/swarm.go:464-478`) only
   when present, so every existing roster hashes byte-identically (golden test).
5. **Read-only resolution.** Preview must not mutate. `LibraryStore.LoadLibrary`
   quarantines a syntactically corrupt source by creating `<path>.corrupt`
   (`internal/agentdef/store.go:949-1021`). Preview uses new
   `LoadLibraryReadOnly` / `LoadProjectReadOnly` that return a classified error
   and touch nothing, the same reason the template and swarm stores gained
   `LoadReadOnly` (`swarm_template.go:329`, `docs/design-772-swarm-readonly.md`).
   Whether `LoadProject` quarantines is **UNVERIFIED**; the read-only variant is
   needed regardless to give one tested contract.
6. **Newer schema.** A definition with `version` above `agentdef.CurrentVersion`
   (`agentdef.go:8`) is refused for execution: fields this binary cannot see
   cannot be honoured or disclosed (`validate.go:14-16` states future versions
   may be read, not applied).
7. **Detach dependency.** `swarm run` is foreground-only today
   (`swarm_template.go:506-508`), which is why an in-memory snapshot suffices.
   If detach is ever added, the snapshot must be persisted content-addressed
   before the launcher exits. Out of scope here; recorded so it is not
   forgotten.
8. **Added workers.** `swarm add` workers are pulled from the record at launch
   (`cmd/commandem/swarmlaunch.go:121-145`, `orchestrate.go:1572`). v1 gives
   them no definition and `swarm add` gets no definition flag, so no pin is
   needed there.

## 7. Record and contract changes

- `swarm.Worker` gains optional `definition` (`ref`, `source`,
  `library_version`, `sha256`). Worker is mirrored by the public contract
  (`internal/contract/swarm.go:100-134`, `Loadout` is already mirrored), so the
  contract-client regeneration and `python3 scripts/check_contract_clients.py`
  steps in lane-rules apply.
- **Schema stamp.** `write` stamps `CurrentSchemaVersion` on every write
  (`internal/swarm/store.go:199-200`) and `Update` refuses records newer than
  the binary (`store.go:86-89`). An older binary that rewrote a record would
  strip an unknown `definition` object. So a record containing any worker
  definition must be stamped 2 and records without one must stay 1. The stamp
  becomes a function of content, not a constant. This keeps `kill --swarm` on an
  older binary working for ordinary swarms (it already warns and continues when
  a record write is refused, `swarmlaunch.go:311-316`).
- `FromSwarm` (template capture, `internal/swarmtemplate/fromswarm.go:32`)
  carries the definition **ref** only, never the digest, so a re-run is
  re-pinned at its next preview. Capture of a worker with a `definition` and a
  `loadout` stays refused.
- Run-level provenance (`agents.AgentRun`) gets the same pin only if `replay` or
  `evidence` needs it; defer unless a unit proves the need.

## 8. Failure modes and what the owner sees

All of these fail before any worktree, run record or spend, except where noted.
The whole roster is all-or-nothing, matching the existing whole-roster
preflight (`orchestrate.go:1256-1262`, `swarm_template_execute_test.go:463`).

| Failure | Owner sees | Dispatch |
|---|---|---|
| ref not found (slug, project, or library version) | error naming worker N, project, ref | none |
| definition corrupt / `Validate` fails | classified error with the validator message; no `.corrupt` file created by preview | none |
| definition newer schema than binary | "definition schema N is newer than this commandem (supports 1); run `commandem update`" | none |
| safety field unhonoured on this engine | per-field line in preview, `execution_available=false`, `--execute` refuses naming each field | none |
| quality field unhonoured | per-field warning in preview and confirmation | proceeds |
| explicit template field conflicts with definition engine | error naming both | none |
| drift since preview (`--plan-revision` mismatch) | "worker 2 definition project:x changed (sha 7a1e -> 91bc); re-run preview" | none |
| engine CLI missing or unhealthy | existing `checkHealthy` / adapter errors (`swarm_template.go:556-558`, `orchestrate.go:1167-1250`) | none |
| claude-shaped model id on a non-claude engine | error (compile precedent) | none |
| verify missing on a non-claude worker | existing `validateAgentFlags` message (`autopilot_agent.go:74-76`) | none |
| definition edited after launch | no effect on this swarm; `swarm show` still prints the launch pin; a later preview shows the new digest | n/a |
| worker fails its verify or hits caps | unchanged: per-worker outcome in the report, now with the definition pin beside it | per worker |
| quota failover to another account | unchanged mechanism; the definition's model/effort stay as launched. Whether a fallback row can change the engine is **UNVERIFIED**; test must pin that it cannot | per worker |

## 9. Is a working demo feasible with existing pieces?

Verified by reading code only; nothing below was run.

- **Tier 0, today, no code.** A template whose `[[worker]]` rows differ in
  `role/agent/model/effort/account` and whose task text contains a persona
  paragraph runs now (`template.go:58-67`, `swarm_template.go:409-417`,
  `MaxTaskBytes` 8 KiB at `swarm.go:41`). That demonstrates a differently routed
  team. It is **not** this feature: no definition is referenced, nothing is
  pinned or projected, no tool or permission is mapped. Labelling it as "teams of
  custom agents" would overstate it.
- **Tier 1, preview-only, units 1-4.** Per-worker resolved definitions, digests,
  honoured/unhonoured per engine, plan revision. Pure Go, no model call, no
  provider, fully testable with temp HOME. This is the smallest honest
  demonstration of "a swarm preview showing each worker's definition".
  Realistic only if scheduled; the coordinator's current priority list puts
  op155b first (lane-rules.md header), so scheduling is not mine to promise and
  I do not claim Thursday.
- **Tier 2, execution, claude only, units 5-7.** Needs what is missing below.
  Argv is testable with a fake claude through `COMMANDEM_CLAUDE_BIN`
  (CLAUDE.md, `internal/claudebin`). Proving real claude honours the chosen
  flags needs at least one small paid canary, which needs owner approval.

**Exactly what is missing** (nothing here exists today):

1. template keys and grammar (`definition` on worker and routing);
2. a definition resolver with read-only loaders and a digest pin;
3. the projection function (definition + engine -> applied routing, preamble,
   narrowing, honoured/unhonoured);
4. preview rendering and `plan_revision`; `--plan-revision` on execute;
5. a per-assignment carrier in `initialWorkerRoute` for the applied definition
   (`orchestrate.go:1038-1051` has no such field) and application at the goal
   seam (`orchestrate.go:1493`);
6. for claude narrowing: a way to add deny entries or tool restrictions per
   worker. `claudeArgs(workingDir, task, mode, model, effort, allowWeb, allow)`
   (`internal/agents/agents.go:735-763`) has no parameter for it;
7. per-worker `plan`/read-only plumbing (`role_runtime.go:152` hard-codes the
   mode; `readOnly` is swarm-wide, `orchestrate.go:1109`);
8. the swarm record field, content-dependent schema stamp, contract mirror;
9. engine-specific refusal rules for codex/gemini/antigravity/local.

## 10. Phased build plan (small units, each with a test that fails first)

One coherent commit per unit, own workbench, no landing from this lane. Focused
tests only. Every "red" below is cheap to show because the symbol or key does
not exist yet.

| # | Unit | First failing test (red before green) | Notes |
|---|---|---|---|
| S0 | Spike, no product change: which claude flag set narrows tools and delivers a system prompt. Build candidate argv A (`--append-system-prompt` + complement `--disallowedTools`), B (`--tools`), C (`--agents` JSON + `--agent`) | A fake-claude test that asserts the argv each candidate builds | Real behaviour needs one owner-approved paid canary; do not run without it |
| U1 | `internal/swarmtemplate`: parse and validate `definition` on worker and routing; render substitution; refuse with loadout/decompose | `Parse` of a template with `definition = "project:x"` currently errors "unknown template key" (`template.go:115-117`); test expects success. Plus golden: a template with no `definition` has unchanged parse and revision hash | Pure package, no I/O |
| U2 | `internal/agentdef`: `LoadProjectReadOnly`, `LoadLibraryReadOnly`; new resolver returning `Snapshot{Definition, Data, Pin}` | Resolver does not exist. Cases: missing, corrupt (assert no `.corrupt` created and file bytes unchanged), newer schema, 1-byte edit changes sha, library version immutable, symlinked dir refused | Reuse store hardening |
| U3 | Pure `Project(def, engine, ctx) -> Applied` with honoured/unhonoured/class | Function does not exist. Table test over the five engines mirroring section 4.2; property test that no input yields a deny-set removal or an `allow_web` lift (fed definitions `Validate` rejects) | The invariant test lives here |
| U4 | Preview wiring: `swarmTemplatePreviewWorker.definition/applied/honoured/unhonoured`, `plan_revision`, `execution_available` | JSON field absent today. Tests: plan_revision stable across two runs; changes on a 1-byte definition edit; preview invokes no provider (tripwire fake claude/codex that fails if executed, as in the existing execute tests) | Golden `swarm_plan` JSON |
| U5 | `--plan-revision` on execute; drift refusal; required for `--json`/non-interactive | Flag unknown today. Test: preview, edit definition, execute with old revision -> refused naming worker, zero run records (store inspected) | Reuses compile-snapshot pattern |
| U6 | Claude execution: carrier in `initialWorkerRoute`, preamble at the goal seam, model/effort, narrowing via a new additive parameter on the claude arg builder (mechanism chosen by S0) | Fake-claude argv capture: with a definition, `--disallowedTools` is a superset of the baseline plus the complement; with no definition the argv is byte-identical to a golden recorded from current main | Purely additive |
| U7 | Swarm record: `Worker.definition`, content-dependent schema stamp, conditional `PlanRevision`, contract mirror and regen, `swarm show/report` rendering | A v2 record is refused by `Update` at ceiling 1 (existing store test pattern); `PlanRevision` for a no-definition roster equals the pre-change golden; contract check passes | Run the contract regen commands from lane-rules |
| U8 | Self-gate regression tests (can land with U5) | Under `COMMANDEM_AGENT_RUN=1` and `COMMANDEM_PLUGIN=1`, `swarm run X --execute --yes` and `swarm template save` with definition keys exit non-zero and spawn nothing | Asserts, does not add, behaviour |
| U9 | codex execution (model/effort, `plan` -> read-only sandbox, refuse `tools.allow`) | Fake codex adapter: argv shows `-s read-only` for `plan`; `tools.allow` refuses before spawn | Needs per-worker mode plumbing from U6 |
| U10 | gemini, antigravity, local rows; each starts as "refuse every safety-class field" and loosens only with evidence | Table-driven refusal test | Floors for antigravity and local must be read first (UNVERIFIED here) |
| U11 | `FromSwarm` carries refs; first consumer: built-in `bug-hunter` template using `bug-hunter-auditor` (`internal/agentdef/templates/bug-hunter-auditor.toml`) and the existing findings validator (`internal/agentdef/findings`) | Round-trip: capture a definition-bearing swarm, re-save, re-preview yields the same refs and a fresh digest | Closes the T2 dangling item in `docs/design-agent-builder.md` |

Each unit needs: roadmap Mission update on the lane's own workbench project,
Conventional Commit body with trigger -> evidence -> mechanism -> fix, and a
`commandem man --json` / golden refresh for U4 and U5 (new flag and JSON field;
lane-rules "NEW FLAGS" and "CLI HELP TEXT").

## 11. Measurement (so the claim can become "measured")

After U6, a declared-versus-honoured parity battery per engine: for each field
in 4.2 marked H, a definition that sets it and a fake or sandboxed adapter that
reports what it received; the score is the fraction of declared fields observed
in the child's argv or environment. This measures plumbing, not model behaviour,
and costs nothing. A separate paid test of whether a preamble changes behaviour
needs the "validate on a sample" directive's preregistration and owner
go-ahead; not proposed here.

## 12. Open decisions for the owner

Each decision lists the options, then my recommendation and what happens next.

**Decision 1. Which definition sources in v1?**
Recommended: both. Library versions are immutable and the safest pin; project
definitions are where the Agent Builder writes today (`.commandem/agents`) and
match the request as worded. Project ones are pinned by digest.
```options
Both library and project (recommended)
Library only
Project only
```

**Decision 2. An unhonoured safety field (for example `tools.allow` on codex).**
Recommended: refuse execution; preview explains the fix. Warning-only would let
a restriction the owner wrote vanish silently.
```options
Refuse execution (recommended)
Warn and proceed
Refuse unless the owner passes an explicit per-field accept flag
```

**Decision 3. `permissions.mode = ask` in a swarm worker.**
New definitions default to `ask` (`agentdef.go:219`), and an unattended worker
has no human. Recommended: refuse with a one-line fix ("set mode to edit or
plan"). Mapping `ask` to `edit` widens relative to the definition's intent;
mapping to `plan` surprises people with read-only workers.
```options
Refuse with a fix message (recommended)
Run as edit under the fleet floor, disclosed
Run as plan (read-only)
```

**Decision 4. `permissions.allow_web = true` in a definition.**
Recommended: refuse in v1. The per-run web exception is a named, confirmed,
logged escalation today; a file should not be able to grant it.
```options
Refuse in v1 (recommended)
Honour only with an explicit confirm-time flag, logged
Honour on claude only
```

**Decision 5. Explicit template field versus definition on the engine.**
Recommended: refuse the conflict; same-engine `model`/`effort` overrides are
allowed and shown.
```options
Refuse on engine conflict, allow same-engine overrides (recommended)
Explicit field always wins and drops the definition's model and effort
Definition always wins
```

**Decision 6. Bind execute to a previewed plan.**
Recommended: required for `--json` and non-interactive `--yes`, optional for the
interactive prompt (the prompt already shows the plan).
```options
Required for non-interactive runs, optional interactive (recommended)
Always required
Optional everywhere
```

**Decision 7. Engine scope of the first execution release.**
Recommended: claude first (the only engine with a deny floor, and the one the
Bug hunter flagship needs), codex second, the rest preview-only until their
floors are read and tested.
```options
Claude first, codex second, others preview-only (recommended)
Claude and codex together
All five engines at once
```

**Decision 8. How the system prompt reaches a claude worker.**
Recommended: task preamble now (no new CLI dependency, works on every engine),
and decide on `--append-system-prompt` or `--agents` after spike S0.
```options
Preamble now, revisit after the spike (recommended)
Use --append-system-prompt for claude from the start
Use --agents JSON with --agent for claude from the start
```

Lane-level decisions I will take unless told otherwise: conditional schema
stamp (section 7); capture carries refs not digests; no definition on `swarm
add`; preamble is not counted against the 8 KiB task bound because the swarm
record stores the template task, not the preamble (`swarm.go:41`).

## 12a. Owner decisions, resolved (2026-11-03)

The owner approved all eight recommendations in section 12 as written:
(1) both library and project sources; (2) refuse execution on an unhonoured
safety field; (3) refuse `permissions.mode = ask` with a fix message;
(4) refuse `allow_web` in v1; (5) refuse an engine conflict and allow same-engine
overrides; (6) plan binding required for non-interactive runs and optional at
the interactive prompt; (7) claude first, codex second, others preview-only;
(8) task preamble now, revisit after spike S0.

Build timing (owner, revised the same day): build the preview units (U1-U4) now,
for delivery on 2026-11-04, with parallel Sonnet agents: U1, U2 and U3 side by
side, then U4. Execution
units (U5 onward) and the paid canary stay unapproved.

## 13. Not verified in this pass

- Whether real `claude` composes `--tools`, `--allowedTools`/`--disallowedTools`,
  `--append-system-prompt`, `--agents` and `--agent` the way section 4.2
  assumes. Only the flags' existence and one-line help were read (`claude
  --help`, 2.1.317). No model call was made.
- Antigravity and local unattended floors, and their `plan` mapping. gemini's
  installed CLI reports 0.66.0 while the compile package's tool vocabulary was
  verified against 0.59.0 (`internal/agentdef/compile/caps.go` header); the
  drift was not examined.
- Whether `ProjectStore.LoadProject` quarantines (only the library store was
  read to the quarantine call at `store.go:978-981`).
- Whether a failover fallback row can change the engine
  (`resolveLimitFallbacks`, `orchestrate.go:1246`) and so evade a
  definition's engine; not read.
- Whether `.commandem/agents/` is normally committed or ignored, which decides
  if a throwaway worktree even contains the project definition; irrelevant to
  the design (resolution reads the registered working dir, not the worktree)
  but unconfirmed.
- Contract-client regeneration for the added Worker field was not attempted.
- No test, build or `go vet` was run: this lane produced a document only.
- The official-doc competitor matrix was not re-run (section 2).
