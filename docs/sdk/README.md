# SDK Preview

**PREVIEW.** This is the minimum extension surface that ships with the beta.
It documents and tests what already exists; it adds no new API. Nothing here
carries a version guarantee yet, and the title is a placeholder.

Commandem runs on your machine and plugins run as you. Read
[plugin-security.md](../plugin-security.md) before installing a third-party
plugin.

## Plugins

A plugin is any executable named `commandem-<name>` in the plugins directory
(`commandem plugins --path` prints it). `commandem <name> args...` runs it with
the remaining args. Exit 0 for success.

Commandem sets this environment for every plugin (`pluginContractEnv` in
`cmd/commandem/plugin.go`):

| Variable | Meaning |
|---|---|
| `COMMANDEM_PLUGIN=1` | Marks a process spawned by a plugin. A `commandem` child that sees it applies the plugin fleet gate: observe and stage only, and execution verbs (`autopilot`, `exec`, `deploy`, `runner`, ...) are refused. |
| `COMMANDEM_SUPPORT_DIR` | The support directory (state). |
| `COMMANDEM_REGISTRY_DIR` | The project registry directory. |
| `COMMANDEM_BIN` | Path to the `commandem` binary, for callbacks such as `"$COMMANDEM_BIN" projects --json`. |

Tools: `commandem plugins init <name>` scaffolds one, `plugins verify` checks
it, `plugins install|remove|search|show|official|publish` manage the registry
flow. Examples live in [examples/plugins](../../examples/plugins/README.md).

Limits today: plugins run unconfined as your user (a network-denial sandbox
applies where `sandbox-exec` exists, with a logged override), the environment
above has no version number, and the examples are being brought in line with
the `--json` shapes below.

## Marketplace

Today a plugin or recipe is shared through a registry (default registry, or
`--registry URL` / `COMMANDEM_RECIPE_REGISTRY`).

- Install a plugin: `commandem plugins install <name>`; pin with
  `--expect-sha` or `--version`. A capability expansion needs
  `--accept-capabilities`.
- Install a recipe: `commandem recipe install <name>`; browse with
  `recipe search`.
- Publish: `commandem plugins publish` and `commandem recipe publish`
  (GitHub sign-in, or `--anonymous --submitter`; anonymous is unverified).
- Share without a registry: `commandem recipe export|import`.

Parked: signed publisher identity, ratings, paid listings, and any stability
promise for the registry API. The storefront preview design is in
[design-marketplace-preview.md](../design-marketplace-preview.md).

## Agents

- **Add an ACP agent.** `commandem acp add <name> --command <exe> --sandbox
  confined|none` (or `--preset cursor|copilot|opencode`, which requires an
  explicit `--sandbox`). The profile routes as `--agent acp:<name>` for
  `chat`, `autopilot` and `open`. `acp ls --presets --json` lists the
  built-in launch recipes. Details: [acp-agents.md](../acp-agents.md).
- **Serve Commandem to an editor.** `commandem acp serve` speaks ACP over stdio;
  `--dry-run` prints the session plan.
- **MCP.** Bare `commandem mcp` runs Commandem's own MCP server over stdio;
  `--tools` and `--projects` restrict it, and a hard floor of tools (`open`,
  `board_post`, `monitor`, `approvals`, `plugin_*`) is never exposed.
  `mcp add|ls|rm <project>` attaches other MCP servers to a project;
  `mcp remote` is an optional loopback, read-only HTTP endpoint, off by default.

No conformance kit exists yet: whether a given ACP agent works is checked by
trying it.

## Workflow client

[`sdk/workflow`](../../sdk/workflow/README.md) is a stdlib-only Go client that
submits signed feedback to Commandem Server. The server is a loopback-only
preview (one owner, one source, one project, one workflow). Its Go API may
change; its wire format only grows additively. See its README for the full
limits.

## Stable commands (preview)

These `--json` verbs are preview-stable: top-level keys are not renamed or
removed without a release note.

`status`, `projects`, `queue`, `roadmap`, `sessions`, `health`, `usage`,
`debrief`, `agents`, `search`, `recall`, `acp ls`, `recipe ls`, `plugins`.

Enforcement is partial and honest. Shape goldens (keys only, not values) exist
for three: `status`, `projects` and `queue`
(`test/e2e/sdk_preview_json_test.go`). The rest rely on the project rule that
existing `--json` shapes are frozen, which is not yet tested per verb.
`projects --json` emits the registry's Go field names (PascalCase) in each
item, unlike the other verbs; that is pinned as it is, and cleaning it up is
an open owner decision.

## What's next

The full SDK plan has these stages, none of them shipped:

1. Truth-up of the example plugins (tests, name-collision guard).
2. Stability tiers and the Stable verb list.
3. Contract enforcement: populated goldens and schemas for `--json`.
4. Plugin API v1: a versioned handshake (`COMMANDEM_PLUGIN_API=1`), a
   template, containment, third-party plugins off in MCP.
5. Agent and engine conformance kit (ACP, MCP `tools/list` golden).
6. A separate `sdk/` Go module (v0).
7. A client API, then docs and publishing, each needing owner approval.
