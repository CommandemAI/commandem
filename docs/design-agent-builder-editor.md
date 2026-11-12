# Agent Builder editor (Mission m-ad137ec2, round 2)

Trigger: an owner's-eye review found the Agent Builder Inspector is read-only
(Raw source, compile preview). An agent can be created and compiled but not
edited without leaving the app. Evidence: no field is editable in
`AgentBuilderSheet.inspectorSection`; `agents --edit` only rewrites the legacy
`.claude/agents` frontmatter, not a `commandem.agent` definition.

## Fields

| Form field | Definition key | Control |
|---|---|---|
| Name | `name` | text (display name only; the invoked slug changes through Rename) |
| Description | `description` | text |
| Engine | `routing.engine` | picker (default, or one engine) |
| Model, effort | `model.id`, `model.effort` | text, picker |
| Routing role | `routing.role` | text (role-based routing when no model id) |
| Team role | `persona.role` | picker over `agentdef_persona_roles` |
| Instructions | `system` | `CommandemSourceEditor` (markdown) |
| Capabilities | `tools.allow` | one checkbox per core capability; entries outside the core set are kept and shown read-only |
| Permission mode, web | `permissions.mode`, `permissions.allow_web` | picker, toggle |
| Outcome check | `properties.outcome.goal`, `.gate` | text, text |
| Schedule | `properties.schedule.cron` (`.mode` fixed to `stage`) | text |
| MCP servers | `mcp_servers` | READ-ONLY list (see ledger) |

## Save path

`commandem agents <project> --set <name> [--apply] [--json]` (new). JSON patch
on stdin, flat dotted keys to text, true/false or a list of text, mirroring
`manifest --write`. It goes through `agentdef.PatchProject`, the existing
comment- and encoding-preserving writer (TOML via tomledit line edits, YAML via
the node tree, JSON via the canonical codec). Additions: the keys above join
`patchKinds`; a `[]string` kind; deep section keys (`properties.outcome.goal`)
in the TOML editor. Dry-run by default (`--apply` writes, CLI convention).
Refused inside an unattended run when `--apply`. Source fields come from
`--source --json` (`fields`, additive), so Swift never parses TOML/YAML/JSON.

## Validation flow

The draft is judged by Go before saving: `--set` without `--apply` runs
`agentdef.PatchPreview` (the same code `PatchProject` runs, minus the write),
then the same outcome-check verdict `--validate` gives. The app sends only the
CHANGED keys, debounced (500 ms), off the main thread. Save is enabled only for
a changed, valid, not-in-flight draft. The same call refuses on `--apply`, so a
draft that previewed invalid cannot be written. Refusals the editors raise
(multi-line TOML, a comment on the edited line) arrive as plain sentences.

## State

`AgentEditorModel` (`@Observable`): `baseline` (loaded fields), `draft`,
`verdict`, `saving`, `saveError`. Dirty = draft differs from baseline. Nothing
writes on keystroke; Save and Revert are explicit. After a save the baseline
reloads and the Compile tab opens, since engine files generated from the old
definition are now stale (`recompile_needed`). Switching agent with unsaved
changes asks first.

## Affordance ledger

Kept: Raw tab (now read-only source beside the form, toggle), compile preview,
rename/delete, import. Moved: nothing. Lost / not done: MCP server editing
(array-of-tables has no comment-preserving edit; shown read-only, edit the
file), artifact properties, metadata, multi-line TOML sources (refused with an
explanation rather than reserialized), clearing an outcome or schedule
(structural removal; blank values are written, not deleted). Render doctrine:
form is a short flat list; instructions use the TextKit editor at a fixed
height; no nested ScrollView is added to the sheet.
