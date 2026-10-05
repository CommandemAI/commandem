# Design: Agents center (persona presets) + Guardrail profile rename

## Trigger
Owner: wants custom-agent support like VS Code's, but flagged it reads
more like personas (role + instructions + tools + model) than independent
agents, and wants the existing `commandem persona` (security postures:
regulated/balanced/oss/solo) made more discoverable without colliding on
the word "persona." Owner also referenced ChatGPT desktop's first-run
"which best describes your work?" onboarding (screenshot, 2026-10-05) as
a pattern worth borrowing for suggesting a tailored starter set.

## Research summary (VS Code custom agents, verified against official docs)
A VS Code "custom agent" is a Markdown file (`.agent.md`, workspace
`.github/agents/` or user `~/.copilot/agents`, **and it already reads
`.claude/agents/*.md`** — confirmed direct interop) with frontmatter:
`description`, `tools`, `model`, `agents` (allowed subagents), `handoffs`
(buttons that switch agent + prefill a prompt), `target`. Selected via a
chat dropdown or the Agents window (VS Code 1.120). Verdict: these are
genuinely personas (instructions + tool allowlist + model preset) riding
the same agent-mode loop, not independent runtimes — one exception is
`runSubagent`, which does spawn an isolated context per call.

## Current Commandem state (confirmed by inspection, file:line)
Agent-preset-like surfaces are scattered and none let a user define
instructions + tools in-app:
- Role bindings (super/worker/research/trivial): editable in Settings ▸
  Profiles ▸ Roles (`RolesSettings.swift:132`). Bindings only — no
  instructions, no tool list.
- Loadouts (`WorkModes.swift:68-100`): agent/model/effort/account/
  permission-mode/autonomy, user-creatable and editable in-app
  (`:555-556`). No instructions, no tools.
- `.claude/agents/*.md` (Commander, fable, any subagent): listed and
  renamed via CLI only (`agents.go:3-18,47,107,219`); no in-app view.
  Frontmatter `tools` is parsed but not shown.
- `commandem persona` (security bundle): CLI (`persona.go:30`) + an
  in-app picker inside `DirectivesEditorSheet`
  (`DirectivesSettingsPane.swift:58-97`) that can only apply a built-in
  preset, not create one.
- Nothing reads `.github/agents/*.agent.md`.

## Design

### 1. Rename, display-layer only (no CLI breaking change)
Change the Settings label from "Security posture" to **"Guardrail
profile"** (`DirectivesSettingsPane.swift:58-97` and
`SettingsWindow.swift:877`). The `commandem persona` CLI verb, its flags,
and `--json` shape are UNCHANGED — this project's CLI-conventions
doctrine treats the verb surface as a frozen contract; a verb rename is a
separate, deliberate decision this mission does not make. Internal Go
identifiers (`internal/persona`) are untouched; only the Swift-side
display string changes.

### 2. New Agents view
A new top-level Settings/sidebar surface, "Agents," listing:
- Built-in: Super, Commander, and any `.claude/agents/*.md` present.
- User-created: name, description, instructions (free text), tool
  allowlist (reuse the existing per-tool allow/deny vocabulary from
  `internal/policy`), model + effort (reuse `AgentModelPreferences`
  pickers), optional handoffs to another defined agent.
- Create/Edit/Duplicate/Delete in-app, backed by writing/reading
  `.claude/agents/*.md` frontmatter (reuse `agents.go`'s existing parser
  rather than a second one) — so an agent defined in Commandem is
  immediately usable from raw `claude`/VS Code too, and vice versa.
- Also READ (not write) `.github/agents/*.agent.md` on open, converting
  recognized fields (description/tools/model) into the same list —
  additive, never overwrites a `.claude/agents` file of the same name.

### 3. Onboarding (ChatGPT-pattern, adapted)
First time the Agents view is opened with zero user-created agents, show
a lightweight picker: "What's most of your work?" with power-dev-shaped
options (Backend / Frontend / Infra-DevOps / Data-ML / Mobile / Other,
free-text escape hatch matching ChatGPT's "describe something else"), plus
a "suggest starter agents" checkbox (on by default). Selecting one
pre-populates 2-3 starter agent personas tailored to that answer (e.g.
Backend -> "Code reviewer," "Test writer," "Debugger"). This is a
convenience shown once per fresh install, not a gate — per the existing
"guided wizard stays a convenience, never the front door" doctrine, it
must be skippable with zero agents created and the Agents view still
fully usable empty.

## Scope boundary
No change to the autopilot/runner UNATTENDED runtime's guardrail floor
(`RiskyToolDenylist`) — an agent definition's "tool allowlist" composes
with that floor, never lifts it. This is a UI/authoring feature, not a
new authority.

## Tasks
1. Settings label rename (Security posture -> Guardrail profile),
   CLI untouched. Verify no other UI string says "persona" for the
   security feature.
2. `AgentDefinition` model (Swift) reading/writing `.claude/agents/*.md`
   frontmatter via the same parser `agents.go` already has (port or
   share, don't reimplement).
3. Read-only `.github/agents/*.agent.md` ingestion into the same list.
4. Agents view: list + create/edit/duplicate/delete sheet.
5. First-run "what's your work" onboarding, skippable, starter-agent
   suggestion set per category.
6. `make live-snapshots` for the new view (it's a new window-level
   surface) + `make snapshots` for the create/edit sheet.
