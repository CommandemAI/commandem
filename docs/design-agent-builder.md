# Agent Builder: Console-compatible agent definitions

Bounded T1 follow-up, 2026-10-18 (Mission `m-ad137ec2`, child
`t-05a5fb9e`): the optional `agents PROJECT --template-gate deep-researcher
--evidence-path RELATIVE` candidate exports the immutable builtin's authored,
unreviewed command/control bundle, with exact template/checker provenance and
an explicit literal report path. It does not replace the existing
`--export SLUG --to outcome-gate` manual draft from an editable local
definition. The actual baseline characterized that manual draft and the absent
optional entrypoint; it did not certify a checker or establish a regression.
The actual exported checker has qualified red/green delivery, production-guard
omission, exact restoration and affected-package race evidence. Its bounded
qualification and limits are recorded in the linked causal design. Rendering reads registry metadata
and shipped payloads, without evidence/source lookup, review, gate installation,
or command execution by the handler. Ordinary CLI startup still applies; this
is not a whole-process no-write guarantee. The strict bounded reader belongs to
this checker; existing Preflight first reads fixture bytes through its own
reader, so its tests use only owned regular small fixtures. Broad T1 template
coverage, project-specific gate review and runtime agent research remain open.
See [the bounded causal design](design-778-deep-researcher-gate-bundle.md).

Design, 2026-10-13. Status: draft, planning only. No product code ships
with this document. The Mission is "Agent Builder (Console-compatible agent
definitions)".

## Causal chain

- **Trigger.** On 2026-10-13 the owner shared the Claude Console "Create
  agent" page "for inspiration on creating agents". The page has a
  starting point (a template, or "describe"), General fields, a
  Rendered/Raw toggle, Tools with an "Auto" permission policy, Skills,
  and Multiagent (Workflows, Subagents, Advisor). The owner also shared:
  - two Managed Agents config YAMLs, verbatim (Appendix A);
  - the Console template list with its tags;
  - the decision to adapt every template to dev use;
  - the idea of agents that use Commandem's own MCP server.
- **Evidence (source at `d3e0332e`, docs fetched 2026-10-13).**
  - Commandem already writes agent definitions, in two places and for
    one engine.
    - `commandem agents --create/--edit/--rename/--delete/--show`
      (`cmd/commandem/agents.go`) reads and writes
      `.claude/agents/*.md` using a hand-rolled, line-based frontmatter
      parser with no YAML dependency. It knows only `name`,
      `description`, `model` and `tools`.
    - `internal/agents/tiergate.go` `EnsureWorkerSubagent` writes a
      second one (`worker.md`).
    - The app's Personas pane (`AgentPersonaSettings.swift`, Mission 660,
      `docs/design-agents-center.md`) is a form over those flags.
  - Effort, permissions, MCP servers, skills, multiagent, codex,
    gemini, antigravity, templates and import/export do not exist.
  - Every engine now has a native agent-file format, and the formats
    differ in kind, not only in syntax (section 2, verified against
    the installed CLIs and official docs).
  - Managed Agents is a hosted product with a versioned agent object, a
    session API and a `multiagent_20261001` block. It is billed to the
    Console API credits the owner already holds (section 5).
  - The hand-written 8-way Opus audit (`/tmp/cm-audit/run.sh`) found
    real bugs in "done" work on 2026-10-13. It is a dynamic-workflow
    agent written as a shell loop. The same day, the MCP security
    audit (`/tmp/cm-mcpaudit/`) convicted and fixed stdio-server
    defects (section 4).
- **Mechanism.** There is no neutral agent definition, so each engine's
  agent is a separate artifact.
  - The same reviewer must be rewritten per engine, and the fleet
    policy cannot travel with it.
  - A Console agent cannot be brought local, or sent back, without hand
    translation.
  - Fleet-shaped jobs like the audit stay shell scripts: unversioned,
    with no gate, no receipt grouping and no template.
- **Change.** Commandem gets one neutral, versioned agent definition
  (`commandem.agent` v1):
  - a superset of the Managed Agents config, with an exact field-level
    import/export map;
  - compiled to each engine's native file;
  - permissions drawn from the fleet policy, with the hard floor shown
    in place of "Auto";
  - multiagent mapped onto roles, handoff and swarm templates;
  - an optional Managed Agents execution surface folded into
    queue/attention/receipts through `internal/execsurface`.

  Commandem does not build an agent runtime. It routes to the engines'
  own runtimes, including Anthropic's hosted one.
- **Confidence.**
  - Engine formats, Managed Agents endpoints, pricing and the MCP audit
    are source-observed (citations inline).
  - Three facts are unverified and named as such: Gemini and
    Antigravity tool names beyond the doc examples, Codex per-server
    tool allowlists, and the exact serialization the Console's Raw
    view uses.
  - Every build unit names the red-before, green-after test that turns
    a claim into evidence.

## 0. Positioning: why this passes the power-user test

- **Can plain `claude` do this?** Plain `claude` reads one engine's agent
  files in one repo. It cannot:
  - emit the same agent to codex, gemini and antigravity;
  - carry a fleet policy floor into each;
  - run the agent as a fan-out across many repos with one report;
  - fold a hosted Managed Agents session into the same queue and
    attention view as local runs.

  Those four are the differentiators: heterogeneous, fleet-wide,
  user-owned, and measured.
- **Route, never rebuild.** Commandem never executes an agent loop
  itself, except the existing `local` adapter. Claude Code, Codex,
  Gemini, Antigravity and Managed Agents run the agents. Commandem
  owns:
  - the definition;
  - which engine it targets;
  - which rules apply;
  - what needs the owner now.
- **Scope.** Coding coordination. The four Console templates that sat
  outside scope (customer support, legal, finance, media) are adapted
  to dev use per the owner decision (section 3). Commandem does not
  ship non-coding templates. It still round-trips any imported Console
  agent losslessly, whatever its domain. That is data preservation,
  not a capability.
- **What this is not.**
  - Not a hosted agent store.
  - Not a new authority: a definition composes with the floor and
    never lifts it.
  - Not a self-starting scheduler: schedules stage only (section 3.2).
  - Not a second Personas pane: it extends the existing one.

## 1. The agent definition (`commandem.agent` v1)

### 1.1 Where definitions live

| Kind | Path | Mutability |
|---|---|---|
| Project instance (the agent a repo uses) | `<repo>/.commandem/agents/<slug>.toml`, committed beside `.commandem/gates/` | Edited in place; git is the history |
| Library (global, reusable) | `<support>/agent_defs/<slug>/v<N>.toml` | Immutable per version (the swarm-template rule): save writes v<N+1> |
| Built-in templates | embedded `internal/agentdef/templates/*.toml` | Read-only; `--create --template` copies one into a project instance |

**Precedence (owner decision D2, 2026-10-15): repo beats personal
library beats built-in.** When a slug resolves in more than one layer
(a project instance shadows a library definition of the same slug,
which in turn shadows a built-in template), the most LOCAL layer wins:
`.commandem/agents/<slug>.toml` first, then `<support>/agent_defs/
<slug>/v<N>.toml` (latest version), then the embedded template. This
mirrors the general rule that a repo's own committed state outranks the
owner's global defaults (e.g. a project manifest overriding
`settings.toml` elsewhere in this doc). `--create --template` always
copies a built-in INTO a project instance rather than reading through
the precedence chain, so the common path never needs it; the chain
exists for `--compile`/`--validate` resolving a bare slug.

The SCHEMA is canonical; the file format is not (owner decision D1,
2026-10-13: "use both, for more support of external standards"). One
`commandem.agent` model is read from and written to three encodings:

| Encoding | Extensions | Why |
|---|---|---|
| TOML | `.toml` | Commandem's house format; explicit types, no indentation traps |
| YAML | `.yaml`, `.yml` | Console Raw view, the Claude/Gemini/Antigravity agent and skill frontmatter |
| JSON | `.json` | the Managed Agents API and any machine producer |

Rules that keep two formats safe:

- **One definition, one file.** A slug present in two encodings in the
  same directory (`x.toml` and `x.yaml`) is refused as ambiguous, never
  merged.
- **Edits keep the source format.** An edit writes back in the file's own
  encoding, comment-preserving where the encoding allows (the TOML
  writer; YAML via the node API). Only a new definition picks a format:
  `--format toml|yaml|json`, default the `agent_format` pref (default
  `toml`). Conversion is the explicit `--convert --to <fmt>`, never a side
  effect of an edit.
- **Decode strictly into the typed schema.** Every encoding passes the
  same validator, so YAML's scalar guessing cannot leak into a run: a
  string field given a bare `no`/`yes`/`on`/`1.10` is refused with the
  quoted fix, never silently coerced (the "Norway problem" closed at
  import time, not discovered mid-run).
- **Published JSON Schema.** `schema/commandem.agent.v1.json` is
  generated from the Go types and tested against the fixtures, so editors
  validate and complete BOTH formats (Red Hat YAML and Taplo TOML both
  read JSON Schema). Each emitted file carries the schema reference
  (`# yaml-language-server: $schema=...` / `#:schema ...`).
- **Equivalence is tested, not asserted.** The same fixture in all three
  encodings must decode to deep-equal models, and TOML -> YAML -> JSON ->
  TOML must round-trip the model (`TestEncodingsEquivalent`).

Out of scope on purpose: Commandem's own config files (`commandem.toml`,
`settings.toml`, `policy.toml`) stay TOML-only. Commandem rewrites them
programmatically through a TOML-specific comment-preserving writer, and a
second encoding for those would double the surface of the corruption
class that already bit the roadmap block once. The agent definitions and
the marketplace front matter (below) are where external formats arrive.

**Marketplace front matter.** Recipes and plugins accept YAML front matter
(`---` ... `---`, the Claude skill / agent convention) in addition to the
existing TOML (`+++` ... `+++`), decoded into the same typed manifest, so
an ecosystem skill or agent file is accepted as written. Commandem keeps
writing TOML front matter for its own exports, `recipe export`'s PRF
bundle is unchanged, and the plugin hub's lint and lockfile hash the
SOURCE bytes as submitted, so accepting a second front-matter style moves
no security rail.

### 1.2 Shape

```toml
schema  = "commandem.agent"   # self-identifying, like PRF
version = 1                   # additive-only evolution; RMW ceiling
name        = "Deep researcher"      # display name, <=256 chars (Managed limit)
slug        = "deep-researcher"      # derived via normalizeAgentName; file stem everywhere
description = "Conducts multi-step research with source synthesis and citations."
system      = """..."""              # <=100,000 chars (Managed limit)

[model]                       # Managed: model {id, effort, speed?, inference_geo?}
id     = "claude-opus-5-5"    # optional; empty = resolve through [routing]
effort = "low"                # low|medium|high|xhigh|max (engine-mapped, 2.2)

[routing]                     # COMMANDEM-ONLY
role    = "research"          # resolves through `roles` (agent/model@effort;account=)
engine  = "claude"            # claude|codex|gemini|antigravity|local; overrides role's agent
account = "console"           # named Profile (agentaccount); never a credential

[persona]                     # COMMANDEM-ONLY, optional, additive (never exported)
role = "researcher"           # orchestrator|developer|debugger|reviewer|planner|tester|researcher
                              # TEAM ROLE shown on operator-note cards. NOT routing.role
                              # (that picks a model binding). Unknown id is refused.

[tools]                       # capabilities, engine-neutral (2.3)
allow = ["read", "grep", "glob", "web_fetch", "web_search", "write"]
custom = []                   # Managed custom tools: preserved, not runnable locally

[permissions]                 # COMMANDEM-ONLY, replaces "Auto"
mode      = "plan"            # plan|ask|edit (maps to permissionMode/sandbox/policy)
policy    = "fleet"           # always the effective fleet policy; never "none"
allow_web = true              # the existing named, logged web-fetch lift (allow-web)

[[mcp_servers]]               # Managed: mcp_servers[] {type:url,name,url}
name = "commandem"            # the built-in fleet server (section 4)
commandem = true              # stdio locally; tools = the allowlist below
tools = ["status", "roadmap", "recall", "search", "context", "board"]
projects = ["@self"]          # project scope enforced SERVER-side (4.2)

skills = ["causal-debugging"] # local skill names; Managed skill refs in [managed]

[multiagent]                  # Managed: multiagent_20261001
workflows = { enabled = false, swarm_template = "" }   # -> swarm templates
subagents = { enabled = true, inline = true, agents = [] }  # -> engine subagents / handoff
advisor   = { enabled = true, role = "super" }          # -> roles.super + ESCALATE

[properties]                  # COMMANDEM-ONLY: the Console tags, first-class
outcome  = { goal = "...", gate = ".commandem/gates/deep-researcher.json" }
schedule = { cron = "", mode = "stage" }   # stage-only, armed by the owner (3.2)
artifact = { kind = "markdown", path = "research/{{date}}-{{slug}}.md" }

[metadata]                    # Managed: metadata (<=16 keys); preserved verbatim
template = "deep-research"

[provenance]                  # COMMANDEM-ONLY
template = { name = "deep-researcher", version = 1 }
imported_from = "managed-agents"   # or "console-yaml"
source_sha256 = "..."
managed = { agent_id = "", version = 0 }   # set by deploy (section 5)

[managed]                     # PASSTHROUGH: unmodeled Managed fields, verbatim JSON
raw = '''{"tools":[{"type":"agent_toolset_20260401","default_config":{"permission_policy":{"type":"auto"}}}]}'''
```

**Contract resilience.**
- `schema` and `version` self-identify the file.
- Evolution is additive-only. A read-modify-write refuses a file
  stamped with a newer version (the schema-version ceiling).
- A corrupt project definition is reported. It is never silently
  rewritten, because it is a committed user file, which is
  stricter than state-file quarantine.
- A corrupt library version is quarantined to `<file>.corrupt`.
- Unknown TOML keys survive edits, because writes go through
  `tomledit` field patches, the `manifest --write` pattern.
- The enum-like strings cross to Swift, so they join
  `contract/vocab.json` with Go consts and the Swift `WireVocab`
  assertion:
  - engines;
  - permission modes;
  - property kinds;
  - artifact kinds;
  - compile target names;
  - mapping row classes.

### 1.3 Import/export map (exact)

Classes:
- **exact**: lossless both ways.
- **mapped**: lossless through a defined translation.
- **lossy-export**: Commandem richness drops or degrades going to
  Managed Agents.
- **lossy-import**: Managed semantics with no local equivalent; kept in
  passthrough so export restores them.
- **cmd-only**: never exported.
- **passthrough**: unmodeled, stored verbatim in `[managed].raw`.

| Managed Agents field (wire JSON) | Commandem field | Class | Notes |
|---|---|---|---|
| `name` | `name` (+ derived `slug`) | exact | Managed allows spaces and 256 chars; engine files use `slug` |
| `description` | `description` | exact | <=2048 |
| `system` | `system` | exact | `\|-` block vs plain scalar is a serialization choice, not data |
| `model` (string form) | `model.id` | exact | Re-exported in the form it was imported (string vs object) |
| `model.id` | `model.id` | exact | Non-claude engines translate (2.2) |
| `model.effort` (string or `{type}`) | `model.effort` | exact | Form preserved for round-trip |
| `model.speed`, `model.inference_geo` | `[managed].raw` | passthrough | No local meaning |
| `tools[agent_toolset_20260401]` enabled tools | `tools.allow` | mapped | bash/read/write/edit/glob/grep/web_fetch/web_search are 1:1 capabilities (2.3) |
| toolset `default_config.permission_policy.type` | `permissions.mode` + raw | lossy-import | `auto` is a server-side classifier with no local analogue (section 5). Import keeps the original in raw and sets `mode` from the template (default `ask`). Export restores it when the owner has not edited permissions; otherwise D7 applies |
| toolset `configs[]` per-tool policy, `allowed_domains`, `blocked_domains`, `max_content_tokens`, `user_location` | `[managed].raw` | passthrough | Domain lists are not enforced locally (claude permission-rule parity is unverified, section 7) |
| `tools[mcp_toolset]` | `mcp_servers[].tools` + raw | mapped | Per-tool `permission_policy` goes to passthrough |
| `tools[custom]` | `tools.custom` | lossy-import | Commandem has no executor for a hosted custom tool; it is shown as "not runnable locally" |
| `mcp_servers[] {type:url,name,url}` | `mcp_servers[]` | exact | Auth lives in Managed vaults and is never imported |
| (stdio MCP, the `commandem` server) | `mcp_servers[].commandem` | cmd-only | A hosted agent cannot reach stdio. Export omits it with a warning unless D4 provides a remote endpoint |
| `skills[] {type:custom,skill_id,version}` | `[managed].raw` + `skills` when mapped | lossy-import | A custom skill id maps to a local name only through an explicit link table. Unlinked ids stay passthrough |
| `skills[] {type:anthropic,...}` | `[managed].raw` | passthrough | No local file exists |
| `multiagent.type` | (implied) | exact | Only `multiagent_20261001` is modeled. The legacy `coordinator` type is passthrough-only |
| `multiagent.workflows.type` | `multiagent.workflows.enabled` | exact | Omitted means default enabled (Managed default), and absence is preserved: an absent block stays absent on export |
| `workflows.inline_agents.type` | `multiagent.workflows.inline` | exact | |
| `workflows.predefined_agents[]` | `multiagent.workflows.agents` | mapped | Local slug <-> `{type:agent,id,version}` via `provenance.managed` after deploy. Unresolvable ids stay raw |
| `multiagent.subagents.*` | `multiagent.subagents.*` | mapped | Same as workflows |
| `multiagent.advisor {type,model}` | `multiagent.advisor` + `model` in raw | lossy-export | Locally the advisor is `roles.super` reached via ESCALATE / Summon super (a turn, not a mid-turn consult). Export emits the bound super model id, or the imported model if unchanged |
| `metadata` (<=16 keys) | `metadata` | exact | `template` preserved byte-for-byte |
| server fields `id`, `version`, `created_at`, ... | `provenance.managed` | mapped | Never sent on create |
| none | `routing.*`, `persona.role`, `permissions.policy/allow_web`, `properties.*`, `provenance.*`, `mcp_servers[].projects/tools` | cmd-only | |

**Round-trip contract.**
- The two owner fixtures (Appendix A) are the goldens. The gate is
  `import(f) -> export -> parse` deep-equal to `parse(f)`, with
  absent fields staying absent and value forms preserved:
  - string vs object `model`;
  - `effort` string vs `{type}`.
- Byte-identical YAML is not claimed. Indentation and quoting style
  are not data, and claiming them would need a node-level YAML
  library (D1).
- Two facts pin the "absent stays absent" rule:
  - The Blank fixture carries an empty `mcp_servers: []` and
    `skills: []`, and a full `multiagent` block.
  - The Deep researcher fixture has no `mcp_servers`, `skills` or
    `multiagent` keys, plus a `metadata.template`.

  Emitting a default for Deep researcher would change its meaning:
  absent `multiagent` means Managed's defaults, with workflows and
  subagents on.

**Two documented inconsistencies the importer must tolerate, never
"fix".**
1. The Managed docs require the advisor to be at least as capable as
   the agent's model, yet the Console's default Blank agent pairs
   `claude-opus-5-5` with a `claude-haiku-5-5` advisor (Appendix A.1).
   Import preserves the field verbatim and leaves validation to the
   server, which re-validates at save.
2. The `ant apply` convention puts the system prompt in a markdown
   body. The Console Raw view puts it in a `system:` key. The importer
   accepts the Console form (the fixtures). The `ant` markdown form is
   a later adapter, not v1.

## 2. Compile targets per engine

### 2.1 Files and ownership

| Engine | Target file | Verified format (2026-10-13) |
|---|---|---|
| claude (2.1.281) | `.claude/agents/<slug>.md` | YAML frontmatter + body; `name, description, tools, disallowedTools, model, effort, permissionMode, maxTurns, skills, mcpServers, isolation, memory, ...` ([sub-agents](https://code.claude.com/docs/en/sub-agents)) |
| codex (0.160.0) | `.codex/agents/<slug>.toml` | TOML table; required `name, description, developer_instructions`; optional `model, model_reasoning_effort, model_reasoning_summary, model_verbosity, features.{shell_tool,apps,plugins,memories,request_permissions_tool}, skills.config, skills.bundled.enabled, skills.include_instructions` ([subagents](https://learn.chatgpt.com/docs/agent-configuration/subagents); `developers.openai.com` 308-redirects there as of this date). **A3 CORRECTION:** `sandbox_mode`, `approval_policy`, `model_provider` and `mcp_servers` are NOT valid optional fields of this file -- the docs state verbatim that these "don't override the parent configuration when placed in a custom agent file" and "[a] custom agent file can't replace those settings." Independently confirmed against the installed codex-darwin-arm64 0.160.0 native binary's own validation-error strings ("agent role file at <path> must contain a TOML table", "must define a non-empty `name`", "% must define `developer_instructions`"). |
| gemini (0.59.0) | `.gemini/agents/<slug>.md` | YAML frontmatter; `name, description, kind, tools, mcpServers, model, temperature, max_turns, timeout_mins` ([subagents](https://geminicli.com/docs/core/subagents/)) |
| antigravity (agy 1.3.4) | `.agents/agents/<slug>/agent.md` | YAML frontmatter; `name, description, tools, mainAgent, subagent, model (inherit\|flash\|pro), commandExecutionPolicy, mcpServers, skills, plugins` ([subagents](https://antigravity.google/docs/subagents/)). **A3 CORRECTION:** the target is a PER-AGENT DIRECTORY, not a flat `<slug>.md` file -- confirmed against the installed agy binary's own format string `"{workspace}/.agents/agents/{agent_name}/"` plus its `"failed to write agent.md"`/`"failed to format agent.md"` error strings; the file inside that directory is always literally named `agent.md`. (Also note: the design doc's Appendix A cited agy 1.2.3; this install had auto-updated to 1.3.4 by the time A3 verified it, recorded rather than silently overwritten.) |
| local | none | Compiled at dispatch into the system prompt plus the tool schemas Commandem owns (the `local` adapter) |
| Managed Agents | `POST /v1/agents` JSON | section 5 |

`AGENTS.md` and `GEMINI.md` are **not** agent-definition targets. They are
project-instruction files: Codex concatenates `AGENTS.md` root-down, and
Gemini reads `GEMINI.md`. They stay owned by `brief --mirrors`. This
corrects the coordinator's first mapping, and it matters: putting one
agent's system prompt into `AGENTS.md` would make every Codex session in
the repo that agent.

**Ownership rules for generated files.**
- Each file carries a marker: a TOML comment for codex, a frontmatter
  comment line for the md targets. For example:
  `# commandem:agent deep-researcher rev <sha256-12> (generated; edit .commandem/agents/deep-researcher.toml)`.
- Compile refuses to overwrite a target that lacks the marker, which
  means a hand-authored file, unless `--force` is given.
- Compile reports drift when the target's body hash differs from the
  marker. This reuses the `skills` drift pattern.
- Compile is dry-run by default and writes with `--apply`, following
  the file-writing verb convention.
- Writes are atomic.

### 2.2 Field by engine

Honesty column: "n/a" means the engine cannot express the field. The
compiler emits a warning row for it rather than dropping it silently.

| Field | claude | codex | gemini | antigravity | local |
|---|---|---|---|---|---|
| name / slug | `name: <slug>` | `name = "<slug>"` | `name: <slug>` | `name: <slug>` | prompt header |
| description | `description` | `description` | `description` | `description` | n/a |
| system | body | `developer_instructions` | body | body | system message |
| model.id | full id or alias | model string (a claude id is refused: engine mismatch) | model string, else `inherit` | `inherit\|flash\|pro` only; other ids become `inherit` + warning | local model |
| effort | `effort` (low..max) | `model_reasoning_effort` (low..max; `ultra` unused) | n/a (warning) | n/a in file; `--effort` at spawn | n/a |
| tools.allow | `tools:` translated (2.3) | n/a: no per-tool capability list at all (**A3 CORRECTION:** not `sandbox_mode`, which cannot be set here -- see 2.1; the only real lever is the boolean `features.shell_tool`) | `tools:` translated | `tools:` translated | Commandem's own schemas, filtered |
| permissions.mode plan | `permissionMode: plan` | `features.shell_tool = false` (**A3 CORRECTION**, replaces the design's original `sandbox_mode = "read-only"`, which is not a settable field -- see 2.1) | n/a: no per-agent field; session policy applies (warning) | `commandExecutionPolicy: off` (A3-verified: the field and its four values -- off/auto/eager/sandbox -- are docs-confirmed; the off/sandbox MAPPING is the design's own choice, not independently re-derived) | no tools sent |
| permissions.mode ask/edit | `permissionMode: default` | n/a in file: approval_policy inherits the parent session unchanged for both (**A3 CORRECTION**, replaces `sandbox_mode = "workspace-write"`, which cannot be set here) | n/a (session) | `commandExecutionPolicy: sandbox` | Commandem confirms each call |
| fleet floor (deny set) | `disallowedTools:` = effective deny (floor + project deny), so the floor travels with the file into raw `claude --agent` | n/a in file; inherits whatever sandbox the PARENT session was spawned under (Commandem's own spawn-time `-s` flag, unrelated to this file) | n/a in file | n/a in file | enforced by Commandem |
| allow_web | drops WebFetch from `disallowedTools`; disclosed as a comment line in the generated file | n/a: no sandbox_mode here to lift; network access is controlled by the inherited parent-session sandbox | n/a | n/a | n/a |
| mcp_servers | `mcpServers:` inline | **A3 CORRECTION:** NOT settable here either -- the same docs sentence names `mcp_servers` alongside `sandbox_mode` as inherited-and-unoverridable; a definition's MCP servers are not applied to this target (warned), and must instead be configured in `~/.codex/config.toml` / the project's `.codex/config.toml` | `mcpServers:` inline | `mcpServers:` inline | n/a v1 |
| skills | `skills:` (preloaded) | n/a: `skills.config` DISABLES specific bundled skills (default on); it has no mechanism to preload an additional named one, so commandem's skills list (which names skills to enable) has no faithful translation here (warned) | n/a in agent file (`.gemini/skills/` exists, separate) | `skills:` -- A3 note: the official docs describe this as file PATHS, not bare names; the exact path convention was not verified, so names are emitted as-is with a warning | n/a |
| subagents | `tools: Agent(<slugs>)` (A3 note: the name-list ONLY restricts spawning when the file runs as `claude --agent`'s main thread, per the docs' own documented limitation; as an ordinary Task-dispatched subagent the list is ignored, which the compiler discloses as a warning) | parent fan-out only (n/a) | n/a: subagents cannot call subagents | `subagent: true` (A3 note: docs give no way to scope which NAMED subagents may be invoked, only whether this agent itself is invokable; warned) | n/a |
| advisor | n/a in file; `roles.super` + ESCALATE at runtime | same | same | same | same |
| workflows | n/a in file; a swarm template link (3.3) | same | same | same | same |
| maxTurns | `maxTurns` | n/a | `max_turns` | n/a | Commandem cap |

**A3 note on maxTurns:** none of the five columns above actually emit this
field, for every engine, because `internal/agentdef`'s shipped v1
`Definition` (A1) has no corresponding value to read -- a schema gap the
compiler found rather than a translation loss, so it is never emitted and
never warned about. Revisit if/when a future schema revision adds it.

Two invariants:
1. **When Commandem launches a run, the fleet policy applies at spawn
   exactly as today**:
   - claude `--disallowedTools`;
   - codex `-s`;
   - gemini watched ACP seatbelt;
   - Commandem-executed local tools.

   A compiled file never weakens that.
2. **A compiled file used outside Commandem carries whatever floor its
   engine can express, and the gap is disclosed in the compile
   report.**
   - claude can carry it (`disallowedTools`).
   - codex carries NOTHING in the file itself (**A3 CORRECTION**: the
     original wording here said codex "carries network isolation via
     `sandbox_mode`", conflating the subagent FILE with Commandem's own
     spawn-time `-s` flag from bullet 1 above. The file cannot set
     `sandbox_mode` at all -- section 2.1/2.2. A codex agent file used
     standalone, outside Commandem, inherits whatever sandbox the user's
     own `codex` session happens to be running under at the time, which is
     exactly as strong or weak as that session's OWN posture, not
     something this file contributes).
   - gemini and antigravity cannot carry a deny list.

### 2.3 Capability vocabulary

All cells below are now A3-VERIFIED (2026-10-13) -- against the installed
CLI itself, not only its docs, per the "never a guessed name" instruction.
Method per engine: claude and antigravity's four already-verified cells
came from official docs plus this repo's own `.claude/agents/commander.md`;
gemini's full eight-capability row was re-verified against the INSTALLED
gemini-cli 0.59.0 bundle's own exported `*_TOOL_NAME` constants
(`/opt/homebrew/lib/node_modules/@google/gemini-cli/bundle/*.js`), the
strongest possible evidence since it is the exact code that runs; `write`
for antigravity came from the installed agy 1.3.4 binary's own embedded
system-prompt text and a literal few-shot tool-call example (the official
docs do not name it). `glob`/`web_fetch`/`web_search` for antigravity
remain UNVERIFIED and are deliberately left blank: neither the official
docs nor the binary's own canonical tool enumeration
("grep_search, find_by_name, view_file, write_to_file, edit_file,
multi_replace_file_content, and list_dir") names them, so the compiler
warns instead of guessing (candidates glimpsed once in the binary outside
that list -- `find_by_name`, `search_web` -- were not strong enough
evidence to call verified).

| Capability | claude | gemini | antigravity | Managed toolset |
|---|---|---|---|---|
| read | `Read` | `read_file` (verified) | `view_file` (verified) | `read` |
| grep | `Grep` | `grep_search` (verified) | `grep_search` (verified) | `grep` |
| glob | `Glob` | `glob` (verified via `GLOB_TOOL_NAME`) | unverified -- no literal "glob" tool found; the closest analogue is `find_by_name`, not interchangeable, so the compiler warns rather than emitting either | `glob` |
| edit | `Edit` | `replace` (verified via `EDIT_TOOL_NAME`; NOT "replace_file_content" -- that is Antigravity's name, a different product) | `replace_file_content` (verified, official docs example) | `edit` |
| write | `Write` | `write_file` (verified via `WRITE_FILE_TOOL_NAME`) | `write_to_file` (verified via the installed binary; absent from the official docs) | `write` |
| bash | `Bash` (+ `Bash(cmd:*)` patterns) | `run_shell_command` (verified via `SHELL_TOOL_NAME`; NOT "run_command", which is antigravity's name) | `run_command` (verified) | `bash` |
| web_fetch | `WebFetch` | `web_fetch` (verified via `WEB_FETCH_TOOL_NAME`) | unverified -- no single fetch-a-URL tool was found; antigravity's browser-page tools (`read_browser_page`, ...) are a different shape, not a drop-in equivalent, so the compiler warns | `web_fetch` |
| web_search | `WebSearch` | `google_web_search` (verified via `WEB_SEARCH_TOOL_NAME`; NOT the literal string "web_search") | unverified -- the one candidate seen (`search_web`, in a safety-monitor's read-only tool allowlist) was not corroborated by the docs or the canonical tool-enumeration string, so the compiler warns rather than emit it | `web_search` |

Codex has no per-agent tool list (A3-confirmed; see 2.1/2.2 -- its own
docs state the inherited parent session's tools apply unchanged, with no
file-level list at all). Bash patterns (`Bash(git show:*)`, as in the
audit script) are claude-only; a `Bash(...)` entry has no equivalent on
gemini or antigravity (their shell capability is a single flat tool, no
pattern syntax) and is warned rather than passed through or collapsed to
a guessed bare name. Other engines get the bare capability plus a
warning. An unverified cell is emitted as a warning, never as a guessed
name (TestUnverifiedCapabilityIsWarningNotName,
`internal/agentdef/compile`).

## 3. Templates

### 3.1 Console tags become first-class properties

| Console tag | Commandem property | Machinery reused | Doctrine held |
|---|---|---|---|
| Outcome-optimizing | `properties.outcome {goal, gate}` | `autopilot --verify` + a `.commandem/gates/<slug>.json` gate contract (`internal/gatecontract`) | The gate must assert the deliverable, not repo health (the fan-out policy). Every template gate ships with a red control |
| Recurring | `properties.schedule {cron, mode="stage"}` | a `triggers` schedule rule (`internal/triggers` `Schedule`) with `do = "enqueue"` (plan-only) and `profile` | Stage-only and armed by the owner (`triggers --watch` / automations). Never self-executing. A Recurring agent cannot launch a swarm (Swarms doc §1) |
| Dynamic workflow | `multiagent.workflows.swarm_template` | `internal/swarmtemplate` (Mission 772); `swarm run <template> --execute` | Fan-out starts only on an owner `--execute`. Never on a schedule |
| docx | `properties.artifact {kind, path}` | Artifact kinds are `markdown`, `json`, `csv`, `png` | `docx` is accepted only as an export: pandoc is routed to the owner's own install, never built in. Artifacts are coding-relevant (reports, retro docs, data) |

### 3.2 The template set

**Owner decision D3, 2026-10-15: ship 13 in v1 (12 Console-derived +
Blank); HOLD Swarm lead.** Swarm lead (row 13, Commandem-native) is not
shipped until the swarm runner (Mission 772 S8 / `swarm run`) lands --
its own gate depends on that verb existing, the same dependency T2's Bug
hunter swarm launch already carries (section 8, section 10). The table
below still documents all 14 for completeness; row 13 is marked HELD.
**Measured reconciliation, 2026-10-18.** The already-landed source embeds
all 14 templates, including Swarm lead; the historical D3 hold above must
not be read as a count of current payloads or as proof that its condition
was respected before shipment. Its named `swarm run` prerequisite now has
a separately qualified foreground path requiring explicit owner
confirmation at `89661895`.
Detached execution, decomposition and public merge remain unavailable.

The existing template validation/compiler checks passed 21 test nodes in
each of normal and race runs on that source. They include the exact
14-template list, local-engine compilation with the documented Claude-model
mismatch refusals, and 13 red/green fixture pairs through the real
`gatecontract` evaluator. Those contracts and check scripts are constructed
by tests: they are not provisioned by production `agents --create
--template`, `--compile --apply` or `--deploy`. `RenderOutcomeGate` remains
an unreviewed manual-review skeleton. The explicit stdout export below
makes it available without provisioning a project contract, and
`agents --validate` still refuses an absent referenced gate. Thus T1 remains
pending for usable gate provisioning/adoption. No provider/model readiness,
live workflow, automatic gate approval or complete T1 acceptance follows
from these fixture checks. The remaining Bug hunter fan-out/validator
wiring is still T2; a strict parser boundary alone does not implement it.

**Bounded follow-up, 2026-10-18.** Create/compile now disclose properties
from the already-loaded definition: outcome gates are
`not_provisioned_by_this_command`; schedules are
`not_installed_or_armed_by_this_command`. Existing gate/schedule state and
readiness stay `NOT_CHECKED`. No extra path probe, contract evaluation,
provisioning or schedule activation follows. See
[the disclosure evidence](design-778-agent-property-disclosure.md).
The explicit `--export <name> --to outcome-gate [--json]` target now
exports the existing renderer's unreviewed manual skeleton to stdout;
[its measured boundary](design-778-agent-outcome-gate-export.md) does not
supply the thirteen curated scripts, inspect a declared gate or write
anything. Explicit empty export values and mixed effect flags refuse
before mode dispatch; without an export marker, ordinary rename
destinations retain their semantics.
The findings library also pins one observed full HEAD commit across all
blob reads, after a real-Git control convicted mixed-revision admission;
[that repair](design-778-findings-head-snapshot.md) does not supply the
remaining production T2 caller or its resource/error guarantees.

Each template sets a role, not a fixed model, where possible. The
engine comes from the owner's `roles` bindings, which is the
layer-above posture. Templates that were Console fixtures keep the
fixture's model as their default.

| # | Template | Console origin [tags] | Adaptation | Routing default | Tools / permissions | Advisor | Multiagent | Properties / verify gate | Reuses | Commandem MCP |
|---|---|---|---|---|---|---|---|---|---|---|
| 0 | **Blank** | Blank agent | Core toolset under the fleet policy | role `worker` | read/grep/glob/edit/write/bash; mode `ask` | off | off | none | `agents --create` | optional |
| 1 | **Deep researcher** | Deep researcher [Outcome-optimizing] | The fixture's method kept verbatim (decompose 3-5 sub-questions, primary sources, read in full, inline citations, "confidence & gaps", citation upgrade). Web through the `allow_web` subset, explicit and disclosed. Repo context through context/recall/search | `claude/claude-opus-5-5@low` (fixture) | read/grep/glob/web_fetch/web_search/write(artifact); mode `edit` scoped to the artifact; `allow_web = true` | on (super) | subagents on (one per sub-question); workflows off | artifact markdown; gate: report exists AND has one section per sub-question AND a "Confidence & gaps" section AND >= 1 citation per section AND no bare aggregator cites. Red control: a report without "Confidence & gaps" fails | `autopilot --verify`, `--allow-web` | recall, search, context |
| 2 | **Spec extractor** | Structured extractor [-] | Issues, notes and chats to typed tasks or JSON (the roadmap task shape, or a user JSON Schema). Proposes; the owner applies with `roadmap --add` | role `trivial` -> `worker` floor | read/grep/glob; mode `plan` | off | off | artifact json; gate: validates against the declared schema. Red control: a fixture with a missing required field fails | `issue`, `roadmap` | roadmap |
| 3 | **Stack monitor** | Field monitor [Recurring] | Weekly what-changed brief over deps, agent CLIs, vulns, and the release notes of the tools you use. Never fixes | role `research` | read/grep/glob/bash(`commandem clis\|vulns\|deps --json`)/web_fetch; `allow_web`; mode `plan` | off | off | schedule `@weekly` (stage); artifact markdown + board note | `clis`, `vulns`, `deps`, `digest`, `version --check` | status, repos, health |
| 4 | **Incident responder** | Incident commander [-] | Failing monitor, CI or deploy -> triage -> a STAGED plan-only fix + a board note or a drafted issue. Sentry/Linear/Slack only as optional MCP connectors (`mcp add`) | role `super` | read/grep/glob/bash(read-only git + `commandem monitor\|log\|issue --check`); mode `plan` | on | subagents on | optional event trigger (attention contains `monitor-down`/failing checks), `do = "enqueue"`; never auto-executes | `monitor`, `issue --check`, `enqueue`, `tell` | status, health, activity |
| 5 | **Bug repro** | Support-to-eng escalator [-] | A GitHub issue or report -> a reproduced FAILING test in a worktree + repro steps + a linked issue draft. The fix stays plan-only | role `worker` | read/grep/glob/edit/write/bash(test runner); mode `edit`; `--worktree` | on | off | outcome gate INVERTED: the new named test must FAIL on the base revision and exist (`grep -q`). Red control: a no-op branch (no new test) fails the gate | `issue`, `autopilot --worktree --verify` | context, search |
| 6 | **Weekly retro** | Sprint retro facilitator [docx, Recurring] | Synthesizes the week's roadmap Missions, receipts and merges into a retro doc. Single-user, not a PM system | role `research` | read/grep/glob/bash(`commandem week --json`, `git log`); mode `plan`, then the owner's approve writes the doc | off | off | schedule `@weekly` (stage); artifact markdown (docx via the owner's pandoc, optional) | `week`, `digest`, `queue --receipts`, `roadmap` | activity, roadmap, tokens, queue |
| 7 | **Data analyst** | Data analyst [-] | Research and experiment repos: load, explore and chart `docs/data-*.jsonl`. The validate-before-scaling directive is in the system prompt: it never launches a full run, only proposes one with pre-registered criteria | role `worker` | read/grep/glob/edit/write/bash(python in worktree); no web; mode `edit`; `--worktree` | on | off | artifact markdown + png; gate: the analysis script re-runs and regenerates every referenced chart | `experiment`, `measure --history` | context |
| 8 | **Bug hunter** (flagship) | Bug hunter [Dynamic workflow] | Today's `/tmp/cm-audit/run.sh`, made declarative. Split recent merges into slices -> parallel read-only auditors -> merge ranked findings. "Reports only the bugs it can prove": every finding is CONFIRMED or PLAUSIBLE with file:line at HEAD and the verification method | auditors `claude/claude-opus-5-5@high;account=console`; lead role `super` | auditor: Read/Grep/Glob + `Bash(git show:*)`, `Bash(git log:*)`, `Bash(git diff:*)`, `Bash(git blame:*)`, `Bash(nice go test:*)`, `Bash(go vet:*)`; mode `plan` (never edits) | on (lead) | workflows on -> swarm template `bug-hunter` (one worker per slice, $7 cap, the script's value); subagents off | gate per worker: findings JSON parses, every file:line exists at HEAD, grade in {confirmed, plausible}. Red control: a finding citing a nonexistent line fails | `swarm run`, `swarm report`, `evidence --swarm` | recall, roadmap, board |
| 9 | **Docs & issue responder** | Support agent [-] (adapted) | Answers dev questions and incoming GitHub issues/discussions from the repo's docs, code and memory. Escalates to Bug repro (staged `handoff`) or a board note when it can't. Drafts replies; never posts (`gh` is floor) | role `research` | read/grep/glob + `commandem issue`/`context`/`recall`/`search`; mode `plan` | off | subagents on (handoff to Bug repro) | artifact markdown (draft reply); gate: every answer cites a repo path or doc URL | `context`, `recall`, `search`, `issue`, `handoff` | context, search, recall |
| 10 | **Contract & deadline tracker** | Contract tracker [-] (adapted) | Tracks API contracts (frozen `--json` shapes, `contract/vocab.json`, golden tests), deprecations, dependency licenses, and expiries: tokens, certs (`monitor ssl_expiry_days`), CLI versions (`clis`), EOLs, credits. It turns obligations into **due-dated roadmap tasks** (`roadmap --add-task ... --due`), which already surface overdue/due-soon, rather than an agent-owned reminder (D6 added that general capability 2026-10-15; this template keeps the roadmap-task mechanism since it already does the job) | role `research` | read/grep/glob/bash(`commandem clis\|monitor --json`, golden test run); mode `plan` | off | off | optional schedule `@weekly` (stage); artifact json (obligations) | `roadmap --due`, `monitor`, `clis`, golden tests | roadmap, health |
| 11 | **Upstream watchlist** | Stock watchlist scanner [Dynamic workflow] (adapted) | What changed since the last check for each watched upstream repo or package (releases, breaking changes, CVEs), and optionally your own fleet (new PRs, branches, failing runs). One worker per watched item; the Stack monitor def is the worker | lead role `super`, workers role `research` | worker: read + web_fetch (`allow_web`) + `commandem vulns\|reviews\|repos --json`; mode `plan` | on (lead) | workflows on -> swarm template `upstream-watchlist` | no schedule by default. If the owner adds one, it STAGES one plan-only lead run; the fan-out still needs `swarm run --execute` | Stack monitor, `repos`, `reviews`, `vulns` | status, repos, queue |
| 12 | **Demo & changelog video** | Video explainer maker [Dynamic workflow] (adapted) | A release or merged feature -> a script + captions + a scripted capture through the live-snapshot harness and the demo fixture (Mission 312 `m-101be462`; the private demo CLI `m-3a1095a4`). Encode and music go to an external tool the owner runs, never built in. macOS only | lead role `super`, workers role `worker` | read/grep/glob/write + bash(`make live-snapshots`, the demo CLI); mode `edit`; `--worktree` | off | workflows on (one segment per feature) | artifact markdown (script + captions) + png frames; gate: every captioned step has a frame file | `LiveSnapshot`, private demo CLI | activity |
| 13 | **Swarm lead** (Commandem-native) **[historical D3 hold; current status above]** | none | Goal -> a previewed swarm (conduct decompose or a template) -> report. The orchestrator the Dynamic-workflow templates hand to | role `super` | read/grep/glob + `commandem swarm\|conduct\|queue --json` (preview verbs only); mode `plan` | on | workflows on (selects a template) | gate: `swarm report --json` verdict present; it never `--execute`s itself (agentSelfGate refuses it) | `conduct`, `swarm`, `evidence` | status, queue, roadmap, board |

Scope note, recorded as owner decision D3: the owner first triaged
Support agent, Contract tracker, Stock watchlist and Video explainer OUT,
then decided on 2026-10-13 to adapt all four to dev use (rows 9-12). The
originals stay importable and round-trip losslessly, but are not shipped.

A second D3 decision followed on 2026-10-15: ship 13 of the 14 (rows
0-12) in v1; HOLD row 13 (Swarm lead) until the swarm runner (Mission
772 S8 / `swarm run`) lands. This closes the `options` block section 9
originally posed (ship all 14 / ship 13 / ship the flagship three
first) in favor of the middle option.

### 3.3 How multiagent maps

- **Advisor** maps to `roles.super`. Locally there is no mid-turn
  server consult. The worker's `ESCALATE:` line (or Summon super /
  `@super`) runs one super turn within the existing run caps. The
  builder labels the field "Advisor (super role, consulted on
  ESCALATE)", so nobody reads it as Managed's semantics.
- **Subagents** map to the engine's native subagent mechanism where one
  exists:
  - claude: `Agent(<slugs>)` in `tools`, with each saved subagent
    compiled to its own file;
  - antigravity: `subagent: true`;
  - gemini: none (warning);
  - codex: none (parent-only fan-out; warning).

  Across projects, subagents use `handoff`: staged, pull-based, never
  auto-run.
- **Workflows** map to a swarm template, so the fan-out is bounded,
  previewed, isolated per worktree, killable and reported. The worker
  definitions a template uses are saved agent definitions, the
  equivalent of `predefined_agents`. "Inline agents" map to conduct's
  previewed decompose: the plan is shown before `--execute`, and the
  executed plan is byte-for-byte the previewed one (`--assign`).

## 4. Agents that use Commandem's MCP server

### 4.1 Local engines (stdio)

- Compile adds the `commandem` server (`commandem mcp`, stdio) to the
  agent's MCP block for every engine whose PER-AGENT FILE can actually
  carry one: claude and gemini and antigravity's `mcpServers`. **A3
  CORRECTION:** codex is NOT in that list -- a codex subagent TOML file
  cannot scope MCP servers at all (section 2.1/2.2; they inherit the
  parent session's and "can't override" them), so compile emits a
  warning instead of a `[mcp_servers.commandem]` table that would have no
  effect. Reaching codex sessions needs the server configured once in
  `~/.codex/config.toml` or the project's `.codex/config.toml`, outside
  any individual agent file -- out of this unit's scope, noted for
  whichever unit owns codex MCP wiring.
- An agent in any repo can then orient on the fleet:
  - tools: status, roadmap, board, recall, search;
  - recipes as prompts;
  - `commandem://` resources.
- The audit's fixes are on main:
  - `f560520a` refuses plugin-name traversal and makes the plugin bridge
    opt-in.
  - `83683ebd` strips the approval socket and nonce.
  - `57d700a9` stops board posts defaulting to the owner.
  - `5d44139b` keeps the server alive on bad input.
  - `c5933498` redacts, bounds and labels output with `content_notice`.
  - `0fd02f00` keeps `open` output off the protocol stream.

  Source: `/tmp/cm-mcpaudit/out-{0,1,2}.json` and `fix{A,B}.json`.

### 4.2 Per-project read-only allowlist, enforced by the server

A client-side tool list is advisory, because the client chooses what to
call. So the allowlist is enforced in the server, through new flags the
compiler writes into the server's launch args:

```
commandem mcp --tools status,roadmap,board,recall,search,context --projects <slug-of-repo>
```

- `tools/list` returns only allowlisted tools. A call to anything else
  gets `-32601`. Prompts and resources are filtered the same way:
  `commandem://roadmap/<p>` only for allowed projects.
- Tools that take a project (search, context, roadmap, board, health,
  repos, queue, activity) are clamped to `--projects`. A request for
  another project is refused, not silently widened.
- `recall` is the cross-project moat. **Owner decision D10, 2026-10-15:
  fleet-wide BY DEFAULT**, reversing the original "own project plus
  untagged lessons" default -- with a PREFERENCE to narrow it, composed
  three ways: a global `settings.toml` default (e.g. an owner who wants
  every agent scoped down without editing each definition), a
  per-definition `projects` override (an explicit narrower list, or
  `projects = ["@self"]` for the old own-project-only behavior), and a
  per-project OPT-OUT of being recalled (a project can keep its own
  lessons out of another agent's fleet-wide recall even when that
  agent's own scope is unrestricted). `projects = ["*"]` stays the
  explicit fleet-wide form for a definition overriding a narrower global
  default. A separate lane is building this scope control and improving
  retrieval quality concurrently; this decision fixes the default
  direction, not the ranking/retrieval implementation.

D10 was generalized fleet-wide 2026-10-15 (same owner decision number,
widened scope): recall now has a NAMED `internal/memory.Scope` enum
(`fleet`/`project`/`project+general`) shared by every surface
(`commandem recall`, `buildMemorySeed`/`autopilot --seed`, and this MCP
tool), a global `recall_scope` settings.toml preference (default `fleet`),
and a per-project `[memory] share=false` visibility opt-out
(`registry.MemorySharedOrDefault`, defaulting to unshared for a
confidential/restricted `[privacy]` classification). The agent-definition
`--projects` clamp described above remains this surface's OWN precedence
layer (it is keyed on a project SET, which `internal/memory.SearchScoped`'s
single-caller-project signature does not model) and is also where the
share=false opt-out is enforced here -- `mcpClampRecallResults`'s doc
comment explains why a separate filter would be dead code on this surface.
See CLAUDE.md's "How commandem recall scope works" and
`docs/retrieval-quality.md` for the full precedence chain and the measured
retrieval-quality baseline.

| Allowlist class | Tools |
|---|---|
| Default read-only set | status, projects (clamped), roadmap, board (read), recall, search, context, health, activity, repos, skills, tokens, stalled, inbox, saturate (never stages over MCP), measure (verdicts only) |
| Read with a benign local side effect, opt-in | queue (`ReconcileStaleRuns` writes `agents.json`) |
| Excluded from every agent allowlist | `open` (dispatch), `board_post` (write), `plugin_*` (execution), `monitor` (outbound HTTP + writes `monitor.json`), `approvals` (sensitive even without the nonce) |

On the claude side, the compiler also lists the explicit names
(`mcp__commandem__commandem_status`, ...) in `tools`, never a
`mcp__commandem__*` wildcard. That is defense in depth, not the boundary.
Codex per-server tool filtering is unverified. The server-side flag is
the boundary for every engine.

**T4 implementation notes (corrections against reality, recorded per the
unit's working agreement).** `--tools`/`--projects` shipped as
`cmd/commandem/mcp_allowlist.go` + an additive `AllowTool` gate in
`internal/mcp` (the only way to get a real `-32601` from `tools/call`
without a tool body being able to set it -- `CallTool` only ever returns a
`ToolResult`, never `*RPCError`). Three facts in this section's prose did
not match the actual tool schemas/bodies in `cmd/commandem/mcp.go`:

- `commandem_search` and `commandem_repos` have **no `project` field** --
  both already iterate every registered project with no per-call scope.
  They are clamped by restricting the SET of projects they iterate
  (pre-filtering the registry before the loop), not by refusing a
  `project` argument that doesn't exist.
- `commandem_tokens`, `commandem_stalled`, and `commandem_skills` DO carry
  an optional `project` field despite not being named in the "Tools that
  take a project" sentence above. They are clamped like `health`/
  `activity`/`roadmap`.
- `commandem_status` has no `project` field and is not marked
  "(clamped)" in the table the way `commandem_projects` is, but it is also
  the single richest-detail fleet-wide view (full git/check/PR state per
  project) -- leaving it open would make a project allowlist pointless for
  an agent that reads status instead of a scoped tool. It is clamped too
  (snapshot + `gitData`/`ghData` filtered to the allowed project set),
  beyond the letter of this table.

Also closed, beyond the table: `commandem_queue` (opt-in; output filtered
by each run's `Project`), `commandem_stalled` (output filtered by each
session's `Project`), the `commandem://memory` resource (without this, an
agent could bypass `recall`'s D10 clamp by reading the resource instead of
calling the tool -- same clamp, same helper), the `commandem://projects`
and `commandem://roadmap` (rollup) resources (mirror their tool
siblings), and `commandem_board`'s unscoped (no `project` arg) listing
(filtered to messages addressed to/from an allowed project, or broadcast
to `all`). The project clamp is enforced by pre-filtering the CANDIDATE
project list before any name resolution runs
(`mcpAllowlistConfigs`/`mcpAllowlistResolveProject`), not by resolving
against the full registry and checking membership after -- the latter
would leave the prefix/substring project-name matcher
(`internal/match.Match`) able to resolve a pattern through to an excluded
project (e.g. a request for `"oobar"` resolving to an excluded `foobar`
when only `foo` is allowed); test-pinned in
`TestMCPProjectClampResolveRefusesExcluded`.

**Fail-closed backstop (coordinator review, 2026-10-13).** The clamp above
closes every tool this unit taught to respect `--projects`, but said nothing
about a tool it DIDN'T touch -- `commandem_inbox`, `commandem_saturate`,
`commandem_measure`, `commandem_swarms`, or any FUTURE tool shipped without
its own clamp. Naming one of those in `--tools` would have silently admitted
it, fleet-wide data and all, under a real project scope. `mcpToolAllowed`
now has a second, independent gate: under a REAL (non-fleet-wide) `--projects`
scope, a tool is admitted only if it is in the explicit
`mcpProjectClampAwareTools` set (`cmd/commandem/mcp_allowlist.go`) --
`--tools` naming it is necessary but no longer sufficient. Everything else
is refused (`-32601`, absent from `tools/list`) even when `--tools` names it
explicitly. `commandem_inbox` turned out cheap to clamp properly instead
(every `inboxItem` already carries its own `Project`, same
`mcpClampByProjectField` helper as `queue`/`stalled`) and moved into the
aware set; `saturate`/`measure`/`swarms` stay fail-closed in the explicit
`mcpProjectUnclampedTools` set (a verdict/proposal/roster that doesn't
decompose per project) -- deliberately documented rather than left as "not
in the aware set" so `TestMCPEveryToolCategorized` can tell "deliberately
unclamped" from "a new tool nobody categorized yet" (every registered
builtin tool must be in exactly one of the two sets, or that test fails).
`--projects "*"` is the explicit fleet-wide escape hatch and bypasses this
gate entirely, same token as D10. Test-pinned in
`TestMCPAllowlistFailsClosedForUnawareTool`,
`TestMCPEveryToolCategorized`, `TestMCPAllowlistInboxClamp`, and
`TestMCPAllowlistStalledClamp` (the last seeds a real, backdated
`internal/localchat` session rather than a claude transcript -- cheaper to
construct, and `mcpToolStalled` has no injectable clock to synthesize "now"
the way `collectStalledLocal`'s own unit tests do).

Templates that benefit:
- **Bug hunter**: recall prior lessons; roadmap of the audited project.
- **Weekly retro**: activity, roadmap, tokens, queue.
- **Docs & issue responder**: context, search, recall.
- **Stack monitor**: status, repos, health.
- **Swarm lead**: status, queue, roadmap, board.
- Also Incident responder and Spec extractor.

### 4.3 Cloud agents need a remote endpoint (DECIDED 2026-10-15, D4: build, after an audit)

Managed Agents `mcp_servers` entries are `{type:"url", name, url}` with
auth in vaults ([agent-setup](https://platform.claude.com/docs/en/managed-agents/agent-setup),
fetched 2026-10-13), so stdio is unreachable. Three options were posed;
the owner chose to BUILD option 2, sequenced strictly:

1. **Defer (recommended for v1, NOT taken).** Export omits the
   `commandem` server with a warning row.
2. **CHOSEN: a Streamable-HTTP `/mcp` on `commandem web`.** A per-agent
   token minted like `pair` devices (revocable, hash-only, scoped to a
   project set and the read-only allowlist), with no dispatch and no
   writes. The owner's sequencing is strict and ordered -- each step
   gates the next, and nothing ships until the step before it is done:
   1. **Design + threat model first.** A dedicated design doc naming
      the attack surface (token theft/replay, SSRF via a malicious
      `url`, reachability exposure) before any server code.
   2. **Then the audit.** A dedicated security audit against that
      threat model -- the existing stdio MCP audit (section 4.1) did
      NOT cover HTTP transport, session handling or reachability, so it
      cannot stand in for this one.
   3. **Then the build, READ-ONLY to start.** The first shipped version
      exposes only status, memory (recall), and board READ -- no
      mutating tool. It sits BEHIND the existing `--allow-dispatch`
      ceiling (the same gate `commandem web`'s other mutating routes
      already require), with scoped per-agent tokens (project set +
      read-only allowlist, same shape as `pair` devices).
   4. **Mutating tools need a second review**, not folded into the
      first build. This is a second, later decision, not part of v1.
   - **Reachability** (unchanged gate). The hosted agent must reach the
     endpoint from Anthropic's cloud, which means exposing `commandem
     web` publicly (Tailscale Funnel or Cloudflare Tunnel). That is a
     posture change, not a config tweak, and stays the owner's to make
     per-deployment.
   - **Sovereignty** (unchanged gate). search, context and recall would
     send code and cross-project memory to a hosted agent. That is
     legitimate when the owner chooses it, but it must be per-project
     and disclosed. The default stays off until the owner opts a
     project in.
   - Maps to task **M5** (section 8), which now carries this sequence
     rather than "none until decided."
3. **A self-hosted Managed environment (NOT taken for v1).** Managed
   Agents supports `environment.config.type = "self_hosted"`, where
   tools run on your infrastructure while the loop runs on Anthropic's
   side. The agent's `bash` could call the local `commandem` CLI
   directly, with no remote MCP endpoint. This also needs its own
   audit: a hosted loop would drive local tool execution. Left on the
   table as a later alternative if option 2's reachability/sovereignty
   gates prove too costly.

## 5. Managed Agents as an execution surface

### 5.1 What the API offers

All verified 2026-10-13 from platform.claude.com:
[agent-setup](https://platform.claude.com/docs/en/managed-agents/agent-setup),
[multiagent-orchestration](https://platform.claude.com/docs/en/managed-agents/multiagent-orchestration),
[permission-policies](https://platform.claude.com/docs/en/managed-agents/permission-policies),
[reference](https://platform.claude.com/docs/en/managed-agents/reference),
[budgets](https://platform.claude.com/docs/en/managed-agents/budgets),
[github](https://platform.claude.com/docs/en/managed-agents/github),
[webhooks](https://platform.claude.com/docs/en/managed-agents/webhooks),
[models](https://platform.claude.com/docs/en/models/overview),
[API credits](https://platform.claude.com/docs/en/about-claude/api-credits-for-subscribers).

**M1 corrections (re-verified 2026-10-13 against
platform.claude.com/docs/en/managed-agents/{agent-setup,sessions,
session-operations,events-and-streaming,reference} while building
`internal/managedagents`; hard rule "if a design fact turns out false
against reality, follow reality and record the correction").** Three
facts in this section's first draft didn't survive a docs re-check, and
the client follows the docs, not the draft:

1. **Session creation also requires an `environment_id`,** which the
   draft never named at all. `POST /v1/sessions` needs both `agent` and
   `environment_id` (an environment is a separate resource, created
   before the session); `managedagents.CreateSession` refuses
   client-side, no HTTP call made, when either is missing. Environment
   creation/management itself is out of M1's scope (no acceptance test
   named it); M2/M3 need to decide where a commandem-managed
   environment comes from.
2. **The budget is a nested object, not a flat integer-cents field.**
   The draft said `budget.max_list_cost` in integer USD cents. The real
   shape is `budget: {type: "limit", max_list_cost: {amount: "<cents
   as a decimal STRING>", currency: "USD"}}`; `amount` is a string
   specifically so no float ever rounds real money (sessions.md: "so
   no floating-point rounding is ever applied"). `managedagents.Budget`
   / `NewUSDBudget` match the real shape. Separately: **the budget
   requirement itself is a commandem policy, not an Anthropic one.**
   The API accepts a session with no budget at all; `CreateSession`'s
   client-side refusal (`ErrBudgetRequired`, zero requests reach the
   server) is commandem choosing never to open an unbounded-spend
   session, per section 5.2's "always set and never removed" and
   CLAUDE.md's guardrails-before-autonomy doctrine. A future reader
   should not cite the API docs as requiring this; they don't.
3. **There is no documented `Last-Event-ID` stream resumption.** Every
   example on events-and-streaming.md's "Reconnect without missing
   events" does the same three steps: open a brand-new stream (events
   before the open are never delivered to it), separately `GET
   .../events` for the full history, and tail the new stream while
   skipping any event id already in that history. Nothing in the docs
   suggests the server honors a `Last-Event-ID` header or replays
   anything on reconnect. `managedagents.Deduper` + `FollowSession`
   implement exactly the documented procedure (history-seeded seen-set,
   then live dedupe by id) rather than a header-based resume that
   isn't documented to exist.

One more finding worth recording even though it didn't change a design
decision: the `/v1/sessions/{id}/events`, `.../events/stream`, and
`.../events` (send) endpoints all append a `?beta=true` query parameter
in every documented example, in addition to the `anthropic-beta`
header; no other endpoint in this section (agents, session create/get/
archive/delete, session budget update) carries it. `managedagents`
sends `?beta=true` on exactly those three event endpoints and nowhere
else, matching the docs literally rather than assuming it is needed
everywhere or nowhere.

- **Transport.** Raw HTTPS with headers `x-api-key`,
  `anthropic-version: 2023-06-01` and
  `anthropic-beta: managed-agents-2026-04-01`. Commandem uses stdlib
  HTTP only. A Go SDK exists and is not taken, per the no-SDK
  doctrine.
- **Agents.** `POST /v1/agents` (create), `GET`, `POST /v1/agents/{id}`
  (update, with optimistic `version` -> 409), `POST .../archive`
  (permanent; there is no delete), and `GET .../versions`. The config
  lives only on the agent, never on the session.
- **Sessions.**
  - Calls: `POST /v1/sessions` (requires `agent` + `environment_id`,
    correction 1 above); events via `GET/POST .../events?beta=true`; an
    SSE `.../events/stream?beta=true` with no replay on reconnect
    (correction 3 above: open a new stream, separately list history,
    dedupe by event id -- not a `Last-Event-ID` resume); `user.interrupt`;
    archive and delete.
  - Status values: `idle | running | rescheduling | terminated`, with
    `stop_reason` on idle (`end_turn`, `requires_action`,
    `budget_reached`).
- **Outputs.** `agent.message` events; files written to
  `/mnt/session/outputs/` (via the Files API, `scope_id=session`); and,
  for GitHub, commits/PRs through an Anthropic-side git proxy. Creating
  a PR additionally needs the GitHub MCP server plus a vault credential.
- **Permissions.**
  - `always_allow` (the toolset default), `always_ask` (the MCP
    default), and `auto`, a server classifier that runs, denies or
    pauses.
  - An `auto` deny cannot be overridden by the client.
  - Confirmations are `user.tool_confirmation {tool_use_id, result}`.
- **Budgets.** `budget: {type: "limit", max_list_cost: {amount, currency}}`,
  `amount` a decimal string of US cents (correction 2 above), set at
  session creation. It is a pre-request gate, so overshoot is bounded
  to about one request per thread. On reaching the cap the session
  goes `idle/budget_reached`. **Removing a budget is one-way:** the API
  accepts a non-null `budget` update only on a session that currently
  has one, so a removed or never-set budget can't be added back.
  Commandem requires a budget at creation as its own policy (correction
  2 above), so a commandem-created session is never in the "never had
  one" state in practice.
- **Deployments.** Cron-fired sessions (`/v1/deployments`).
- **Webhooks.** These need a public HTTPS:443 endpoint, with no
  guaranteed ordering and at most three attempts.
- **Limits.** Create calls 300/min and reads 1,200/min per
  organization; multiagent allows one delegation level, at most 20
  predefined agents and 25 concurrent threads.
- **Cost.**
  - Tokens are billed at list price (Opus 5.5 $4/$20 per million
    input/output; Sonnet 5.5 $2/$10; Haiku 5.5 from $0.10/$0.50; Fable
    5.1 $10/$50).
  - Session running time costs $0.08 per active hour, web search $10
    per 1,000, and web fetch is currently unmetered.
  - Usage is billed to Console API credits. Since October 2026, Max and
    Team plans include monthly API credits that cover Managed Agents.
    They do not roll over and are spent before purchased balance.
  - Today's owner example: $100 of credits expiring 2026-10-15, which
    is also a Contract & deadline tracker obligation.

### 5.2 Fold-in through `internal/execsurface`

**M2 corrections (recorded 2026-10-13 while building
`internal/execsurface/managed.go`; same hard rule as M1's section 5.1
corrections: follow reality, record it here).**

1. **Runs() namespaces by `<name>:<session_id>`, not `<name>:<run_id>`.**
   The session is the thing ManagedSurface actually enumerates (there is no
   API to list "runs"; see finding 2 below), so its id is the Anthropic-side
   remote identifier -- the same role `NodeSurface`'s `<node>:<run_id>`
   plays with the node's OWN run id. `commandem_run_id` (the LOCAL id M3
   stamps into session metadata at creation, step 3 below) stays a
   correlation key read out of `Metadata`, not the namespaced id itself.
2. **M1 shipped no way to list sessions at all** (`CreateSession`/
   `GetSession`/`ArchiveSession`/`DeleteSession` each need an id the caller
   already has), so `Runs()`/`Receipts()` could not be implemented as
   written without one. `internal/managedagents` gained `ListSessions`
   (`GET /v1/sessions`, auto-paginating, verified 2026-10-13 against
   session-operations.md: query params are `agent_id`/`limit`/`page`/
   `order`, no `?beta=true`, and no documented metadata filter) -- a
   disclosed, test-covered addition to M1's package, not a rewrite of it.
   `ManagedSurface` filters the (potentially org-wide) listing to sessions
   carrying `commandem_run_id` client-side.
3. **`Receipts()` does not need to price tokens itself.** The first draft
   below ("derives cost as tokens at list price, plus `active_seconds` x
   $0.08/h, plus searches x $0.01") assumed Commandem must replicate
   Anthropic's per-model pricing table. In reality the session resource
   carries its own computed `usage.list_cost` (whole cents, the same
   `{amount, currency}` shape as `budget.max_list_cost`; verified
   2026-10-13 against session-observability.md's "Track usage", which gives
   the exact JSON). `internal/managedagents.SessionUsage` is a second
   disclosed M1-package addition; `Receipts()` reads `usage.list_cost`
   directly rather than re-deriving it.
4. **"`terminated`: done or failed, per a session GET" is underspecified.**
   No field on the Session resource documents WHY a session terminated (no
   error code, no "archived by" marker) -- session-operations.md's full
   statement is "ended, either because of an unrecoverable error or because
   it was archived." `ManagedSurface.managedPhase` falls back to the
   session's last-reported `stop_reason` (`end_turn` -> done,
   `budget_reached` -> failed/budget, anything else including absent ->
   failed with an explicit "outcome undetermined" reason) rather than
   guessing done. Whether a terminated session's `GetSession`/`ListSessions`
   response still echoes its pre-termination `stop_reason` is UNVERIFIED (no
   live terminated session was available to check); this is the one place
   in M2 where the behavior is a documented best-effort default, not a
   confirmed mapping.

- **Registration.** `commandem fleet add anthropic --kind managed-agents
  --credential-ref <ref> --environment <environment_id>` registers a
  deliberately undeployed surface; `--agent-id <id>` can link an existing
  agent. This reuses the fleet registry. The credential is a *reference*
  (resolved like `provider` profiles), never a key at rest in `nodes.json`.
- **Deploy.** The current entry point is `commandem agents <project>
  --export <slug> --to managed-agents --deploy`. It previews the create
  request by default. With `--execute`, it creates the agent on the one
  registered Managed surface and links the returned id as that surface's
  default agent. It confirms the outward write once unless `--yes`.
  Dry-run, refusal, failed creation, or a response without an id preserves
  the registered surfaces. An undeployed surface cannot create a session;
  the runner refuses before the session request. After successful creation,
  a local link failure reports the created id for recovery rather than
  claiming deployment completed.
- **Stage.** `commandem enqueue anthropic:<project> "<task>" --agent-def
  <slug>` STAGES a run (phase `queued`), exactly like
  `enqueue <node>:<project>`. Nothing spends yet.
- **Execute.** `commandem runner` (owner-started) drains it:
  1. `POST /v1/sessions` with the agent id+version;
  2. `budget.max_list_cost` from the run's `--max-budget-usd` (default
     10). It is always set and never removed;
  3. `metadata.commandem_run_id`;
  4. optional `github_repository` resources;
  5. then the task as `user.message`.

  The phase transition commits before the POST (crash-safe discipline).
- **`ManagedSurface`** (`internal/execsurface/managed.go`) implements
  `Surface`:
  - `Name()` defaults to "anthropic" (the fleet registration's own name is
    echoed back, like `NodeSurface`) and `Kind()` is "managed".
  - `Runs()` lists sessions carrying `commandem_run_id` and maps them to
    `agents.AgentRun`, namespaced `anthropic:<session_id>` (correction 1
    above):

    | Session state | Phase |
    |---|---|
    | `running` / `rescheduling` | executing |
    | `idle`, `requires_action` | awaiting-approval (enters attention and the inbox) |
    | `idle`, `end_turn` | done |
    | `idle`, `budget_reached` | failed, reason `budget` |
    | `terminated`, last `stop_reason` `end_turn` | done |
    | `terminated`, last `stop_reason` `budget_reached` | failed, reason `budget` |
    | `terminated`, absent/other `stop_reason` | failed, reason "outcome undetermined" (correction 4 above) |

  - `Receipts()` reads cost from the session's own `usage.list_cost`
    (correction 3 above), labelled an estimate as in `tokens`/`cost`.
  - Pulls are bounded and offline-tolerant at the existing
    `fleetPullInterval` (20s). There are no webhooks: they need a
    public endpoint. A surface with no credential configured makes no
    HTTP call at all (a registered-but-not-yet-credentialed `fleet add`).
- **Approve and kill.**
  - An awaiting-approval Managed run appears in `inbox`. The owner's
    approve sends `user.tool_confirmation`. This is never automatic:
    an unattended loop never answers a hosted confirmation.
  - `kill --run anthropic:<id>` sends `user.interrupt`, then archives
    the session.
- **Artifacts.** Outputs download into the run's artifact directory.
  Pushed branches surface through `reviews`, never auto-merged.
- **Policy mapping.**
  - The hosted agent's egress is Anthropic's environment config, not
    the local floor. Commandem therefore exports agents with
    `networking: limited` by default, plus an explicit `allowed_hosts`
    list derived from `allow_web`.
  - The GitHub token defaults to a fine-grained, contents read-only
    PAT. Push needs the owner's explicit, disclosed opt-in, mirroring
    the liftable `git push` floor (D9).
  - The local hard floor cannot be enforced inside Anthropic's
    container. The builder says so in place.
- **Deployments (hosted cron) are ALLOWED for Recurring agents, with
  guardrails (owner decision D5, 2026-10-15, reversing the original
  "refuse in v1" recommendation below this bullet's history).** A
  Deployment executes and spends on Anthropic's own schedule, so the
  guardrails are load-bearing, not cosmetic:
  - **Both a per-run AND a daily budget cap are required.** Creating or
    updating a schedule is refused client-side if either is missing --
    never an unbounded-spend schedule, the same "always set and never
    removed" discipline as the per-session budget in section 5.1.
  - **Creating or changing a schedule is refused inside an unattended
    run or a plugin** (`agentSelfGate`/`pluginFleetGate`), the same
    self-escalation class as `fleet add --kind managed-agents`: minting
    a new standing spend commitment is not something a run may do to
    itself.
  - **Scheduled runs fold into the existing surfaces**: they appear in
    `queue`/`activity` like any other Managed session (section 5.2's
    `ManagedSurface`), and a failed or over-budget scheduled run raises
    ATTENTION exactly like a failed/over-budget ordinary run.
  - **The existing stop mechanisms reach it**: `commandem kill` and
    `op pause` both stop a running scheduled session.
  - **Hitting the daily cap PAUSES the schedule**, not just the single
    run -- it stays paused until the owner explicitly resumes it. A
    daily-cap trip is never silently retried the next day.
  - **Every schedule is off by default.** Creating a Recurring agent
    definition does not, by itself, create a Deployment; arming one is
    a separate, explicit step.

  This is the Managed-specific case. A Recurring agent NOT targeting the
  Managed surface is unaffected: it still stages locally through
  `internal/triggers` (section 3.1's Recurring row), never executing on
  its own.

## 6. UX

### 6.1 CLI (conventions-checked)

`agents` is an existing verb using mode flags with a positional
`<project>`. Adding positional subcommands (`agents new`) would collide
with project names and create a third idiom, so the builder extends the
mode flags:

```
commandem agents --templates [--json]                      # {"templates":[...]}
commandem agents <project> --create <name> [--template T] [--engine E] [--role R]
                                                             # writes .commandem/agents/<slug>.toml (+ claude target, as --create does today)
commandem agents <project> --compile [<name>] [--engine claude,codex,gemini,antigravity|all] [--apply] [--force] [--json]
                                                             # dry-run preview + warning rows; --apply writes
commandem agents <project> --check                           # drift/marker audit; exit 1 on drift (health check hook)
commandem agents <project> --validate <name> [--json]        # schema + policy + gate validation (the app's live check)
commandem agents <project> --import <file|-> [--name N] [--apply] [--json]
                                                             # Managed JSON (and YAML per D1); preview = mapping table
commandem agents <project> --export <name> --to managed-agents [--yaml] [--output F]
                                                             # JSON by default (the canonical wire format)
commandem agents <project> --deploy <name> --to <surface> [--yes]   # phase 4
```

- `--to` names a target, not an output format. JSON output stays
  `--json` (never `--format`).
- New JSON is an object: `{"compile":{...}}`, `{"import":{"mapping":[...]}}`.
  The existing bare-array `agents --json` is frozen and unchanged.
- Self-gate: inside an unattended run or a plugin, `--compile --apply`,
  `--import --apply`, `--deploy` and `--create` are refused
  (`agentSelfGate`/`pluginFleetGate`). A run must not author or widen
  agents for itself.

### 6.2 App builder page

The builder extends the Personas pane (`AgentPersonaSettings.swift`) into
an **Agent Builder** sheet. The Console's layout is borrowed; its
semantics are not. Every validation and preview shells to the Go core
(`agents --validate/--compile --json`). Swift owns no business logic.

Sections:
- **Starting point.** A template gallery (14 cards) or "Describe": a
  free on-device/local draft, never cloud by default.
- **General.**
  - name, description and system prompt;
  - an engine picker with the local badge, plus a role picker showing
    the resolved `agent/model@effort`;
  - an explicit model and effort override.
- **Rendered / Raw.**
  - Raw shows the canonical TOML in `CommandemSourceEditor`.
  - A second read-only Raw tab previews the Managed Agents export.
- **Tools.**
  - the capability checklist, with per-engine availability dots;
  - MCP servers (`mcp ls` and the catalog);
  - a **Commandem fleet** toggle with allowlist chips and a project
    scope;
  - custom tools shown disabled, with the reason.
- **Permissions (replaces "Auto").**
  - The effective policy for this project (`policy ls --json`) as three
    tiers: never, ask-first and allowed.
  - **Hard-floor rows render locked**, with the reason.
  - Liftable rows show their lift state.
  - `allow_web` is a disclosed toggle.
  - For a Managed export, the hosted policy (`always_ask`, `auto`,
    `always_allow`) is shown alongside with "not enforceable locally"
    stated.
- **Skills.** From `skills --json`.
- **Multiagent.**
  - Workflows: a swarm template picker.
  - Subagents: saved definitions.
  - Advisor: the super-role binding, captioned "consulted on
    ESCALATE".
- **Properties.** Outcome (gate editor link to the Gate Composer),
  Schedule (stage-only, with an arm hint) and Artifact.
- **Compile targets.** Per-engine checkboxes with warning rows. The
  preview diff renders through `DiffDoc`.
- **Actions.** Save, Compile (preview), Export, Deploy (phase 4).

**Affordance ledger, written before any Swift:**

| Affordance | Where it lives | Render form | Kept / moved / lost |
|---|---|---|---|
| Template gallery | Starting point | short static grid (14), the short-list exception | kept per card |
| Field editing | General / Tools / Properties | `Form` of short shallow sections | kept |
| Raw TOML / Managed preview | Raw toggle | one TextKit `CommandemSourceEditor` document | kept (find, select) |
| Policy tiers + floor | Permissions | one document (`AttributedString`) with link runs for "explain" and "edit policy"; locked rows are text, not controls | per-row toggles move to link runs that open the existing policy editor; nothing lost |
| Compile preview | Compile | `DiffDoc` (one document) | per-file collapse becomes headers in one document |
| Warning rows (lossy fields) | Compile / Import | one document, capped at 200 rows with a "+N more" line | kept |
| MCP allowlist chips | Tools | <=16 chips in a flow | kept |

**Render doctrine held.**
- Draft state lives in `@State` per sheet (`.id(slug)`), never in
  `@AppStorage`.
- There are no writes per keystroke. Validation debounces in a `.task`,
  not in the body, and the body does no subprocess or file reads.
- Rows are Equatable child structs.
- The sheet gets a `Snapshot.renderAll` case, a `LiveSnapshot` state,
  and a probe test.

## 7. Honest limits

- **Not a security boundary beyond the existing ones.**
  - A compiled file used outside Commandem carries only what its
    engine can express. claude carries the deny list; codex, gemini,
    and antigravity carry NOTHING in the file itself (**A3
    CORRECTION:** the original wording said codex "carries network
    isolation via sandbox_mode" -- that field cannot be set in a codex
    subagent file at all, section 2.1/2.2; a codex agent file used
    standalone inherits whatever sandbox the invoking session happens
    to be running under, contributing no isolation of its own). The
    compile report says this per file.
- **Managed `auto` permissions and hosted egress are Anthropic's.**
  Commandem shows them and cannot enforce the local hard floor inside a
  hosted container.
- **The advisor is not the same mechanism locally.** Super-on-ESCALATE
  is a turn, not a mid-turn consult. Export carries the model id, not
  the behavior.
- **Some engine fields remain unverified, by design rather than
  oversight (A3, 2026-10-13).** Gemini's full capability vocabulary is
  now verified against the installed CLI's own bundled source, and
  antigravity's `commandExecutionPolicy` field + its four values
  (off/auto/eager/sandbox) are docs-confirmed. What is STILL
  unverified: antigravity's glob/web_fetch/web_search tool names (no
  equivalent was found with enough confidence to call verified --
  section 2.3), and the exact file-path convention antigravity's
  `skills:` field expects (names are emitted as-is, with a warning).
  Codex per-server tool filtering is now moot rather than unverified: a
  codex subagent file has no per-tool list OR per-agent MCP servers at
  all (section 2.1/2.2), so there is no filtering surface to verify.
  An unverified mapping is a warning, never a guessed name
  (`TestUnverifiedCapabilityIsWarningNotName`).
- **Gemini CLI's future is uncertain.** Its docs banner says the unpaid
  and Google One tiers moved to Antigravity CLI on 2026-06-18 (D8).
- **Byte-identical YAML round-trip is not claimed.** Semantic equality
  with value-form preservation is the gate.
- **Custom skill ids and Anthropic skills don't map to local files**
  without an explicit link table. They round-trip as passthrough.
- **Hosted cost is an estimate** at list price, as for `tokens`. Credit
  balance and expiry are not readable by Commandem
  (`docs/known-limitations.md`). The owner enters them as due-dated
  obligations.
- **Recurring is stage-only, EXCEPT a Managed Agents Deployment (D5,
  2026-10-15).** A Recurring agent targeting a non-Managed engine never
  executes and never launches a swarm on its own -- it only stages. A
  Recurring agent explicitly deployed to Managed Agents DOES execute on
  Anthropic's own schedule, under the guardrails in section 5.2: both a
  per-run and a daily budget cap required, schedule creation/changes
  refused inside unattended runs and plugins, failed/over-budget runs
  raise attention, `kill`/`op pause` stop it, the daily cap pauses
  rather than retries, and every schedule is off by default. It still
  never launches a swarm on its own.

## 8. Work breakdown

The owner type follows the standing rule: claude for judgment-heavy and
security units, httptest packages, and all Swift; codex for spec-tight
pure packages. Codex sandboxes block loopback, so `httptest` units are
claude's. Each unit lists disjoint files and a red/green test.

### Phase 1: schema + import/export (Go)

| Unit | Owner | Files | Red-before, green-after acceptance |
|---|---|---|---|
| **A1** agentdef core | codex | `internal/agentdef/{agentdef,store,validate}.go`, `contract/vocab.json` (+ Go consts, Swift `WireVocab` follow-up in U1) | `TestLoadSaveRoundTrip`, `TestRefusesNewerSchemaOnWrite`, `TestLibraryVersionImmutable` (save twice gives v1 and v2, never an overwrite), `TestValidateRejectsHardFloorLift` (a def whose tools name `ssh` with `allow` fails validation). Each test fails on a stub returning nil |
| **A2** Managed import/export | codex | `internal/agentdef/managed.go`, `internal/agentdef/testdata/managed/{blank-agent,deep-researcher}.yaml` + `.json` twins (Appendix A, byte-exact) | `TestManagedRoundTripGolden` (both fixtures deep-equal after import->export, absent stays absent, model and effort forms preserved). `TestDeepResearcherNoMultiagentEmitted` (red if export adds default `multiagent`). `TestAdvisorPairingPreserved` (the opus+haiku pair survives unvalidated). `TestUnknownFieldPassthrough` (an invented `tools[0].configs[0].foo` survives). YAML and JSON cases both ship (D1 decided: both) |
| **A3** engine compilers | claude | `internal/agentdef/compile/{claude,codex,gemini,antigravity,local,caps}.go` + `testdata/compile/*` goldens | SHIPPED (`internal/agentdef/compile`). Per-engine golden files (`blank`/`deep-researcher` fixtures x 5 targets, `COMMANDEM_UPDATE_GOLDEN=1` to regenerate). `TestCodexRefusesClaudeModel`. `TestCompileRefusesUnmarkedTarget`. `TestClaudeCarriesFloorInDisallowedTools` (red if a floor entry is missing). `TestUnverifiedCapabilityIsWarningNotName`. The CLI verification of every "to verify" cell is recorded in `caps.go`'s package doc comment and section 2.3 above; it found three real corrections against this doc (codex's `sandbox_mode`/`mcp_servers` are not settable per-agent; antigravity's target is a per-agent directory, not a flat file; gemini's full 8-capability vocabulary is now binary-verified), each fixed in place rather than silently shipped wrong. Exposes `Compile`/`CompileMany` (pure: `Definition` -> `Plan{Files, Warnings}`, paths relative to the project root) and `ClassifyExisting`/`FileStatus.Writable` (the refuse-unmarked/report-drift decision); A4 owns the actual disk write |
| **A4** CLI modes | claude | `cmd/commandem/agentsdef.go`, `cmd/commandem/cobracmd.go` (flags once), `test/e2e/agentdef_test.go`, CLAUDE.md verb index | e2e: `--templates --json` is an object; `--import fixture --json` maps rows; `--compile --engine all` without `--apply` writes nothing (red if any file appears); `--compile --apply` writes four marked files; a second run is idempotent; `--check` exits 1 after a hand edit; self-gate refuses `--apply` under `COMMANDEM_AGENT_RUN=1`. `TestEveryVerbDocumented` and the flag-naming test stay green |

### Phase 2: templates

| Unit | Owner | Files | Acceptance |
|---|---|---|---|
| **T1** template set (14) | claude | `internal/agentdef/templates/*.toml` + `templates_test.go` | Every template validates and compiles for claude. Each template with a gate has a red control fixture that its gate FAILS and a green fixture that passes, run through the real `gatecontract` evaluator. Deep researcher's prompt contains the fixture method verbatim |
| **T2** Bug hunter flagship | claude | `internal/swarmtemplate/builtin/bug-hunter.toml`, `internal/agentdef/findings.go` (+ test) | `TestFindingsValidator`: a finding citing a nonexistent file:line fails, an ungraded finding fails, a well-formed set passes. Depends on Mission 772 S8 (`swarm run`) for launch. Until then, `--preview` renders the roster from `git log` slices |
| **T3** property glue | codex | `internal/agentdef/properties.go` | `schedule` renders a `triggers` rule with `do = "enqueue"` and never another action (red if an execute-shaped action can be produced). `outcome` renders a gate contract file that validates via `gate validate`. `artifact` paths are confined to the repo |
| **T4** MCP server allowlist | claude | `cmd/commandem/mcp_allowlist.go`, `cmd/commandem/mcp.go` (flag wiring), tests | `TestMCPAllowlistListsOnly` (unlisted tools absent from `tools/list`). `TestMCPAllowlistRefusesCall` (-32601). `TestMCPProjectClamp` (search for another project refused). `TestMCPAllowlistNeverAdmitsExcluded` (open/board_post/plugin_*/monitor/approvals refused even if named) |

### Phase 3: app builder (Swift; serialized claude slot)

| Unit | Owner | Files | Acceptance |
|---|---|---|---|
| **U1** builder model + sheet | claude | `AgentBuilderModel.swift`, `AgentBuilderSheet.swift`, `WireVocab` additions | `AgentBuilderModelTests` (decodes `--validate/--compile --json`; tolerant decode drops one bad row, not the sheet); `WireVocabTests` green; a snapshot case; a probe test that typing in the system prompt does not re-render the template gallery |
| **U2** gallery, Raw, compile preview | claude | `AgentBuilderGallery.swift`, `AgentBuilderCompileView.swift` | `make live-snapshots` state for the sheet (eyeballed); compile preview renders through `DiffDoc`; `make soak` x3 green with the sheet open |
| **U3** import/export | claude | `AgentBuilderImport.swift` | Paste a fixture to get the mapping document with lossy rows; export preview matches `--export --json` byte-for-byte |

### Phase 4: Managed Agents surface

| Unit | Owner | Files | Acceptance |
|---|---|---|---|
| **M1** stdlib client | claude | `internal/managedagents/{client,agents,sessions,events}.go` | `httptest`: the beta header and version are sent; a 409 on a stale `version` surfaces as a conflict; a session create without a budget is refused client-side (red if POSTed); SSE dedupe by event id across reconnect |
| **M2** ManagedSurface | claude | `internal/execsurface/managed.go` | Phase-mapping table test (each `status`/`stop_reason` row). `requires_action` yields awaiting-approval and an attention item. An unreachable API is noted, never blocking `MergeRuns` |
| **M3** verbs | claude | `cmd/commandem/{fleet,agentq,agentkill}.go` deltas, `agentsdef.go --deploy` | e2e against a fake server: `enqueue anthropic:p` stages with no POST; the runner POSTs a session with a budget; `kill --run anthropic:<id>` sends interrupt then archive; `--deploy` records `provenance.managed` |
| **M4** live validation sample | claude + owner go-ahead | `docs/data-managed-sample.md` (pre-registered) | Criteria written first. One Deep researcher session with a $1 budget. Discrimination control: a session forced into `requires_action` must appear in `inbox`, and a budget of $0.05 must end `budget_reached` and fail the run. Spends credits, so owner go-ahead first |
| **M5** remote MCP endpoint | gated on a dedicated design+threat-model doc, then a dedicated security audit (D4, DECIDED 2026-10-15: build after audit, section 4.3) | TBD: a design+threat-model doc first (no code), then the audit's own fix set, then `cmd/commandem/web_mcp.go` (Streamable-HTTP `/mcp`, read-only tools only: status, memory/recall, board read) + per-agent token minting alongside `pair` | Sequenced, not a single unit: (1) the design+threat-model doc is reviewed before any server code; (2) the audit runs against that threat model, not the stdio audit's findings; (3) the build ships READ-ONLY, behind the existing `--allow-dispatch` ceiling, with scoped per-agent tokens (project set + read-only allowlist); (4) a mutating tool is an explicit, later, second review -- never folded into this unit |

## 9. Open owner decisions

**D1. YAML. DECIDED 2026-10-13 (owner): support both.** TOML, YAML and
JSON are all first-class encodings of one schema (section 1.1 has the
rules). This takes `go.yaml.in/yaml/v3` (the maintained successor of
`gopkg.in/yaml.v3`) as a direct dependency on the BurntSushi/toml
precedent: a real parser for a format with a large spec is the "don't
hand-roll it" case, and the node API is what lets a YAML edit keep its
comments. The unit that adds it also adds the entry to CLAUDE.md's
Dependencies section. The hand-rolled subset was rejected (YAML edge cases
are exactly where a partial parser fails silently), as was TOML-only
(Console YAML would have to be converted outside Commandem).

New units this adds (Go, all claude-built; each test red before the change
and green after):

| Unit | Scope | Test |
|---|---|---|
| **F1** codec layer | `internal/agentdef/codec.go`: decode/encode TOML, YAML, JSON into the one model; strict scalar typing; ambiguous-slug refusal | `TestEncodingsEquivalent`, `TestYAMLNorwayRefused` (`model: no` refused with the quoted fix), `TestAmbiguousSlugRefused` |
| **F2** format-preserving edit | edits write back in the source encoding; YAML comments survive through the node API; `--format`, `--convert --to`, the `agent_format` pref | `TestYAMLEditKeepsComments`, `TestEditNeverConverts` |
| **F3** JSON Schema | `schema/commandem.agent.v1.json` generated from the types and checked in; drift fails the test; emitted files carry the schema reference | `TestAgentSchemaInSync`, fixtures validate against it |
| **F4** marketplace YAML front matter | recipe + plugin parsers accept `---` YAML alongside `+++` TOML into the same manifest; `build-gallery.py` mirrors it | `TestRecipeYAMLFrontMatter`, `TestPluginYAMLFrontMatterSameLint`, the gallery parser test |

**D2. Where definitions live. DECIDED 2026-10-15 (owner): three layers,
as recommended.** Project instances in-repo (`.commandem/agents/`), a
versioned PERSONAL library in the support dir, and embedded built-in
templates (section 1.1). Precedence when a slug resolves in more than
one layer: repo beats personal library beats built-in (added to section
1.1, which previously left the order implicit).

**D3. Template set. DECIDED 2026-10-15 (owner): ship 13 (drop Swarm
lead until swarm run lands).** 12 Console-derived (all adapted, per the
2026-10-13 decision) plus Blank ship in v1 (section 3.2). Swarm lead
(the 14th, Commandem-native) is HELD: it does not ship until the swarm
runner (Mission 772 S8 / `swarm run`) lands, since its own launch and
gate both depend on that verb existing -- the same dependency T2's Bug
hunter swarm launch already carries (section 8). This was the middle of
three posed options (ship all 14 / ship 13 / ship the flagship three
first); the options block is resolved and removed. The measured current
payload and gate-provisioning status is recorded in section 3.2; this
paragraph preserves the historical owner decision.

**D4. Remote MCP for cloud agents. DECIDED 2026-10-15 (owner): BUILD
it, but only after a dedicated security audit.** This chooses the
second of three posed options (build a Streamable-HTTP `/mcp` on
`commandem web` with scoped per-agent tokens) over deferring (the
original v1 recommendation) or a self-hosted Managed environment. The
sequence is strict, section 4.3 has the full detail: design + threat
model first, then the dedicated audit (the existing stdio MCP audit,
section 4.1, does not cover this new HTTP transport), then the build.
The build starts READ-ONLY (status, memory/recall, board read) with
scoped per-agent tokens, behind the existing `--allow-dispatch`
ceiling. A mutating tool is explicitly out of this decision and needs
its own, later, second review. Maps to task **M5** (section 8).

**D5. Managed Deployments (hosted cron) for Recurring agents. DECIDED
2026-10-15 (owner): ALLOW, with guardrails -- reverses the original
"refuse in v1" recommendation.** Section 5.2 and section 7 carry the
full guardrail list; in summary:
- both a per-run AND a daily budget cap are required (refused
  client-side if either is missing -- never unbounded);
- creating or changing a schedule is refused inside an unattended run
  or a plugin (the same self-escalation class as `fleet add --kind
  managed-agents`);
- scheduled runs appear in `queue`/`activity` like any other Managed
  session, and a failed or over-budget run raises attention;
- `commandem kill` / `op pause` stop a running scheduled session;
- hitting the daily cap PAUSES the schedule until the owner explicitly
  resumes it, never a silent next-day retry;
- every schedule is off by default.

A Recurring agent NOT targeting Managed is unaffected: it still stages
locally through `internal/triggers`, never executing on its own.

**D6. Contract & deadline reminders. DECIDED 2026-10-15 (owner): ADD
agent-owned reminders -- a scope evolution, not the original "keep
`reminders` list/cancel-only" recommendation.** Red lines: every
reminder belongs to an agent AND a project/Mission (no free-floating
personal reminder); delivery is through commandem's existing
`notify`/`inbox` only, never a new channel; no calendar or email
integration, ever; every reminder is listed and cancellable through the
existing `reminders` verb (widened scope, same surface, same
`--disable <id>` convention). Recorded as a new bullet under CLAUDE.md's
"Scope evolution (recorded honestly, not implicit)" section, and the
`reminders` verb description there is updated -- it previously said
commandem's own reminders only. The Contract & deadline tracker
template (section 3.2, row 10) is unchanged: it still prefers due-dated
roadmap tasks for obligations, since those already surface
overdue/due-soon; the new capability is the general one other agent
definitions can use.

**D7. Permission policy on export when the owner edited permissions.
DECIDED 2026-10-15 (owner): as recommended.** `always_ask` for
edit/run-capable tools (`ask`/`edit` modes), `always_allow` only for
read-only capability sets, never emit `auto` unless it was imported
that way and left untouched (section 1.3's "Otherwise D7 applies" note
is unchanged).

**D8. Gemini CLI as a compile target. DECIDED 2026-10-15 (owner): keep
both gemini and antigravity, as recommended.** Both stay compile
targets (section 2.1, section 2.2); nothing in section 2 changes.

**D9. GitHub access for hosted sessions. DECIDED 2026-10-15 (owner): as
recommended.** Read-only fine-grained token by default; push is an
explicit, disclosed per-agent opt-in (section 5.2 already states this
unchanged).

**D10. `recall` scope over MCP. DECIDED 2026-10-15 (owner): fleet-wide
BY DEFAULT, with a PREFERENCE to narrow -- reverses the original "the
agent's own project plus untagged lessons by default" recommendation.**
Narrowing composes three ways (section 4.2 has the full detail): a
global `settings.toml` default, a per-definition `projects` override
(including the old own-project-only behavior via `projects =
["@self"]`), and a per-project OPT-OUT of being recalled (so a project
can keep its own lessons out of another agent's fleet-wide recall even
when that agent's own scope is unrestricted). A separate lane is
building this scope control and improving retrieval quality
concurrently; this decision fixes the default direction, not the
ranking/retrieval implementation.

## 10. Recommended first slice

A1 + F1 + A2 (TOML, YAML and JSON per D1) + the claude emitter
from A3 + the A4 modes `--import`, `--export --to managed-agents`,
`--compile --engine claude`, `--validate`, and template T1's three
flagship definitions (Blank, Deep researcher, Bug hunter auditor as a
claude subagent).

Why this slice:
- It proves the round-trip on the owner's own fixtures.
- It makes today's hand-written audit a versioned definition.
- It touches no Swift, no network and no new trust surface.

The remaining Bug hunter swarm launch is still T2. Its named `swarm run`
prerequisite now has the bounded foreground implementation recorded in
section 3.2; that does not wire the built-in roster or findings validator
into an executed workflow.

Historical scope of that original flagship slice, under the 2026-10-15 owner decisions (section 9):
it already excludes Swarm lead (D3), touches no remote MCP surface
(D4/M5), no Managed Deployments (D5), no reminders work (D6), and no
`recall` scope change (D10).

## Appendix A: owner fixtures (byte-exact goldens for A2)

### A.1 `internal/agentdef/testdata/managed/blank-agent.yaml`

```yaml
name: Untitled agent
description: A blank starting point with the core toolset.
model:
  id: claude-opus-5-5
  effort: low
system: You are a general-purpose agent that can research, write code, run commands, and use connected tools to complete the user's task end to end.
mcp_servers: []
tools:
  - type: agent_toolset_20260401
    default_config:
      permission_policy:
        type: auto
skills: []
multiagent:
  type: multiagent_20261001
  workflows:
    type: enabled
    inline_agents:
      type: enabled
    predefined_agents: []
  subagents:
    type: enabled
    inline_agents:
      type: enabled
    predefined_agents: []
  advisor:
    type: enabled
    model: claude-haiku-5-5
```

### A.2 `internal/agentdef/testdata/managed/deep-researcher.yaml`

```yaml
name: Deep researcher
description: Conducts multi-step web research with source synthesis and citations.
model:
  id: claude-opus-5-5
  effort: low
system: |-
  You are a research agent. Given a question or topic:

  1. Decompose it into 3-5 concrete sub-questions that, answered together, cover the topic.
  2. For each sub-question, run targeted web searches and fetch the most authoritative sources (prefer primary sources, official docs, peer-reviewed work over blog posts and aggregators).
  3. Read the sources in full — don't skim. Extract specific claims, data points, and direct quotes with attribution.
  4. Synthesize a report that answers the original question. Structure it by sub-question, cite every non-obvious claim inline, and close with a "confidence & gaps" section noting where sources disagreed or where you couldn't find good coverage.
  5. Before you send the report, check every citation: replace blog posts, aggregators and encyclopedia pages with the primary source behind them, and name any claim where no stronger source exists.

  Be skeptical. If sources conflict, say so and explain which you find more credible and why. Don't paper over uncertainty with confident-sounding prose.
tools:
  - type: agent_toolset_20260401
    default_config:
      permission_policy:
        type: auto
metadata:
  template: deep-research
```

The fixture's em-dash ("in full — don't skim") is owner data and is
preserved byte-for-byte; the no-em-dash rule applies to Commandem's own
user-facing strings, not to imported content.

## Appendix B: sources

- Engine formats, fetched 2026-10-13:
  - claude: [sub-agents](https://code.claude.com/docs/en/sub-agents),
    [advisor](https://code.claude.com/docs/en/advisor);
  - codex: [subagents](https://developers.openai.com/codex/agent-configuration/subagents),
    [AGENTS.md](https://developers.openai.com/codex/agent-configuration/agents-md);
  - gemini: [subagents](https://geminicli.com/docs/core/subagents/),
    [skills](https://geminicli.com/docs/cli/creating-skills/);
  - antigravity: [subagents](https://antigravity.google/docs/subagents/),
    [skills](https://antigravity.google/docs/skills/).
- Installed versions: claude 2.1.281, codex-cli 0.160.0, gemini 0.59.0,
  agy 1.2.3, ollama 0.40.2. (A3, re-verifying 2026-10-13: agy had
  auto-updated to 1.3.4 by then; codex-darwin-arm64 confirmed at 0.160.0.)
- A3's verification sources (2026-10-13, for section 2 and Appendix B):
  code.claude.com/docs/en/sub-agents;
  learn.chatgpt.com/docs/agent-configuration/subagents (developers.openai.com
  308-redirects here as of this date); geminicli.com/docs/core/subagents/;
  antigravity.google/docs/subagents/; the installed gemini-cli 0.59.0
  bundle's own source
  (`/opt/homebrew/lib/node_modules/@google/gemini-cli/bundle/*.js`); `strings`
  over the installed agy 1.3.4 and codex-darwin-arm64 0.160.0 native
  binaries.
- Managed Agents: the section 5.1 links, fetched 2026-10-13.
- Commandem source at `d3e0332e`:
  - `cmd/commandem/agents.go`, `internal/agents/tiergate.go`;
  - `internal/roles`, `internal/policy`, `internal/execsurface`;
  - `internal/swarmtemplate`, `internal/triggers/schedule.go`,
    `internal/gatecontract/types.go`;
  - `cmd/commandem/mcp.go`, `cmd/commandem/mcpattach.go`;
  - `docs/design-swarms-workspace.md`, `docs/design-agents-center.md`.
- MCP audit and fixes: `/tmp/cm-mcpaudit/out-{0,1,2}.json`,
  `fix{A,B}.json`; main commits `f560520a`..`87c1cf77`.
- Bug hunter source pattern: `/tmp/cm-audit/run.sh`.

### M3 plan-only spend boundary correction

The integrated M3 real fake-API test originally ran default `runner` and
expected a session POST. The source intercepted a Managed node before the
existing `autoExec` branch, bypassing the documented plan-only boundary.
A new real-CLI negative observed one hosted request and a dispatched task
where zero requests and a preserved pending task were required. This is a
convicted spend boundary defect, independently confirmed by the coordinator.

Default runner now records a visible credit-spend disclosure and leaves the
claimed task awaiting approval without touching the hosted API. Explicit
`approve --run` uses the existing atomic approval claim then the same budgeted
Managed dispatch helper. Bulk, plugin and unattended hosted approvals refuse
before claiming; duplicate approval cannot post again. `runner --auto-execute`
continues dispatching newly queued tasks with the required configured budget.
An already approval-pending task uses its exact `approve --run` action; simply
starting the auto runner does not re-queue that task. This is session-start
approval only: responding to a live hosted tool confirmation and locally
originated deployment remain separate open tasks. Acceptance uses local fake
API fixtures, not real credits or hosted permission certification.
