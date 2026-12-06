# Generic ACP agents (Mission 806)

Trigger: `2026-10-14-paseo-superiority` (internal, not in this repo) ("Agent CLI protocol
substrate") -- Commandem already had a working, generic Agent Client
Protocol (ACP, <https://agentclientprotocol.com>) wire engine, proven by the
built-in Gemini adapter (`internal/agents/geminiacp.go`), but it was wired to
exactly one CLI. `internal/agentdef.Engine` and `internal/agentcli`'s
dispatch registry were both closed, hardcoded lists -- adding a new
ACP-speaking CLI needed a Commandem code change per tool, which does not
scale against a 40+-agent ACP ecosystem (see "Real ACP CLIs" below) at
single-maintainer pace.

Mechanism: the session-lifecycle / tool-call / permission-request wire
handling in `internal/agents/acpengine.go` was extracted from
`geminiacp.go` almost unchanged (nearly none of it was actually
Gemini-specific; it is the ACP spec's own shapes). A new, small registry
package, `internal/acpagent`, lets an operator DECLARE an arbitrary CLI
(binary, launch args, env, sandbox posture) in a hand-edited TOML file.
`commandem chat <pattern> --agent acp:<name>` then drives it through the
exact same engine Gemini uses. Permission requests that the CLI actually
emits use the same shared-permission grants, approval-evidence journal and
`commandem policy`-gated deny checks, with zero Commandem code change per
CLI. This does not establish that every native tool emits such a request.

Change: `internal/agents/acpengine.go` (generic engine, `runACPApprovalTurn`
+ `acpConfig`), `internal/agents/acpcustom.go` (the `acp:<name>` binding),
`internal/acpagent/acpagent.go` (the registry), `internal/agents/geminiacp.go`
(trimmed to the gemini-specific launch/error-message bits, now a thin
`acpConfig` binding), plus the `LookupTurnAgent`/`runAgentTurnPreflighted`
wiring in `internal/agents/agentproxy.go` that every other chat/autopilot/
web-chat call site already routes through generically.

Effect (measured, not asserted): `go test ./internal/agents/... -run
'TestGeminiACP|TestGuardrailParity'` is unchanged (same pass/fail, same
measured guardrail-escape percentages) after the extraction -- the refactor
moved code, it did not change Gemini's observable behavior. The new
`internal/agents/acpcustom_test.go` drives a from-scratch fake ACP CLI (a
re-exec'd test binary, the same technique `geminiacp_test.go` already uses)
through message streaming, an approved tool-permission round trip, a denial,
and a two-turn session-resume-by-id -- proving the engine is not secretly
Gemini-shaped. Confirmed RED beforehand: with `acpengine.go`/`acpcustom.go`
temporarily removed, `internal/agents` does not compile at all (`undefined:
newACPCustomAgent`), so none of this is observable pipeline/plumbing passing
by accident.

Confidence: the refactor-preserves-Gemini claim is MEASURED (the exact same
test suite, same assertions, passes before and after). The custom-agent
claim is measured against one from-scratch fixture CLI, not a real published
ACP agent (none were installed, per the task's own instruction -- see
"Real ACP CLIs" for why that is a disclosed limit, not an oversight).

## Registry: `acp_agents.toml`

One profile per declared CLI, under the support dir (same location class as
`providers.toml`; `internal/acpagent.Load`/`Save`/`Remove`/`List`/`Get`).
**`commandem acp ls|add|rm` shipped** (wave 3 follow-up to this Mission;
`cmd/commandem/acp.go`, mirroring `cmd/commandem/provider.go` exactly as
"Deferred" below predicted) -- `acp add` validates the command exists and
refuses a `--command` containing a shell metacharacter before writing, and is
refused inside an unattended run or a plugin (see "Deferred" below for what
stays actually deferred). Hand-editing the TOML directly still works too, the
same way `providers.toml` stays hand-editable alongside `commandem provider`.

```toml
# ~/Library/Application Support/commandem/acp_agents.toml (macOS)
# or $XDG_DATA_HOME/commandem/acp_agents.toml (Linux)

[[agents]]
name = "mycli"                  # routing id -> --agent acp:mycli
label = "My ACP CLI"            # optional; display-only, defaults to name
command = "mycli"                # absolute path, or a bare name resolved on PATH
args = ["--acp"]                 # launch flags appended on every turn, verbatim
sandbox = "confined"             # "confined" | "none" -- no default; state it
egress_hosts = [".example.com"]  # confined only; empty = no proxy destinations; loopback remains reachable
# env = { MYCLI_HOME = "/custom/state/dir" }  # optional, non-secret only
```

Field reference (`internal/acpagent.Profile`):

| field          | meaning                                                                 |
|----------------|--------------------------------------------------------------------------|
| `name`         | routing id; lowercase letters/digits/`-`/`_`, must start alphanumeric    |
| `label`        | display label (notices, posture disclosure); defaults to `name`         |
| `command`      | absolute path, or a bare name resolved via `exec.LookPath` (never a shell) |
| `args`         | launch flags appended verbatim, every turn                              |
| `env`          | extra, **non-secret** environment entries merged over the inherited env |
| `sandbox`      | `"confined"` or `"none"` -- required, no default                        |
| `egress_hosts` | egress-proxy allow-list, `"confined"` only; empty permits no proxy destinations; loopback remains reachable |
| `account_home_env` | Optional native state-root variable for a custom ACP CLI. Named accounts created with `commandem account --agent acp:<name> add <account>` bind this variable to the selected managed directory. Verify the CLI’s sign-in storage separately. |

A credential belongs in the CLI's own native login/API-key storage, never in
this file -- `acp_agents.toml` is plain, non-gitignored-by-convention
metadata, read back verbatim by any future `acp ls --json`.

## Passive launch presets

`commandem acp ls --presets --json` returns a separate, versioned object:
`{"schema_version":1,"presets":[...]}`. Each row contains `id`, `label`,
`command`, `args`, `documentation_url` and `native_qualification`. This is
static launch metadata: listing does not launch a CLI, inspect accounts or
contact a provider, and does not depend on the saved profile registry.
Ordinary `acp ls --json` retains its existing `{"agents":[...]}` profile
response, including its executable-availability check.

The documented recipes, reviewed 2026-10-28, are:

| Preset | Executable and argv | Primary source and qualification limit |
| --- | --- | --- |
| `cursor` | `cursor-agent acp` | [Cursor ACP](https://cursor.com/docs/cli/acp); `agent` is the primary entrypoint and `cursor-agent` its [documented compatibility alias](https://cursor.com/changelog/cli-jan-08-2026). |
| `copilot` | `copilot --acp` | [GitHub Copilot ACP](https://docs.github.com/en/copilot/reference/copilot-cli-reference/acp-server); stdio is the default, and ACP support is public preview. |
| `opencode` | `opencode acp` | [OpenCode ACP](https://opencode.ai/docs/acp/); the [versioned protocol reference](https://opencode.ai/v2/docs/cli/acp/) describes its permission options. Installed-version compatibility is unverified. |

All three carry `native_qualification: "unverified"`. A documented argv or
ACP initialize response does not prove native permission authority, tool
coverage, cancellation, state isolation or usable egress. Follow the
[qualification runbook](agent-qualification-runbook.md) before making those
claims; a vendor canary needs its own approval.

Register a recipe under an operator-chosen profile name:

```bash
commandem acp add cursor-work --preset cursor --sandbox confined
commandem acp add copilot-work --preset copilot --sandbox confined
commandem acp add opencode-work --preset opencode --sandbox confined
```

Registration validates the executable reference and requires that it resolves;
it does not start the vendor, sign in or run a model. Choose `--sandbox
confined` or `--sandbox none` explicitly: there is no default or fallback.
The examples have `egress_hosts = []`, so no outbound destinations are allowed through their egress proxy. Loopback
remains reachable; these are not ready-to-run provider configurations. Presets contain no
guessed hosts. Add only reviewed, explicit `--egress-host` entries when needed;
that flag is refused with `--sandbox none`. Unconfined `none` remains an
explicit opt-out, not a substitute when confinement cannot run the vendor.

`--label`, non-secret `--env` and confined `--egress-host` overrides retain
the existing profile validation. `--command` and `--arg` conflict with
`--preset`, including explicitly empty values; use a manual profile for
custom argv. Unknown or empty preset IDs, missing sandbox posture and the
new preset flags on incompatible actions are refused. The unattended/plugin
`acp add` self-gate remains in force.

The chosen name routes as `acp:<name>`; it need not match a preset ID.
Registration retains the registry's existing upsert behavior: reusing a saved
name replaces that profile, so choose names deliberately. The prefix keeps
this profile distinct from a built-in engine with the same bare name.
Presets do not add built-in engines or change `clis --catalog --json`, model
picker providers, model lists or account support.

## ACP preset agents in the app (Mission 1138)

Trigger: owner, 2026-11-18, "i want ACP fully developed". The engine already
ran `acp:<name>` profiles, but the app knew none of them: no picker row, an
install claim written as a note ("Copilot not installed") that went stale, and
no sign-in.

What shipped (Go owns every fact; the app renders):

- **Picker.** `acp:opencode`, `acp:copilot` and `acp:cursor` are selectable
  chat agents labeled "OpenCode (ACP, preview)", "Copilot CLI (ACP, preview)"
  and "Cursor CLI (ACP, preview)". They are not built-in engines. First pick
  asks once to register the profile with `sandbox = "none"` (the disclosed
  posture; no hosts are guessed for a confined one). The answer is the registry
  entry: Yes is remembered as the profile, Cancel changes nothing.
- **Installed check.** `commandem setup agents --json` carries rows `copilot`,
  `opencode` and `cursor` (binary `cursor-agent`). Setup, registration and
  launch search PATH, then `~/.local/bin`, `/opt/homebrew/bin` and
  `/usr/local/bin`. Launch also adds the executable's directory and these
  locations to the child PATH so Node-based tools can find their runtime.
  Install requests for an existing ACP preset report its installed status.
- **Sign-in.** `commandem model --agent copilot|opencode|cursor --sign-in`
  opens that vendor's own login in Terminal (`copilot login`,
  `opencode auth login`, `cursor-agent login`); `--agent goose` opens `goose
  configure`. Copilot's recipe was verified against copilot 1.0.109 `--help`;
  OpenCode's and Cursor's are from vendor documentation (neither is installed
  on the build machine) and need a live account check.
- **Account check.** None of the three has a verified status command, so the
  account state is `unverified` and the app says "sign-in not verified". Nothing
  reads a credential store.
- **Models.** No model list is shown: ACP's optional `models` field in
  `session/new` is not read by the engine yet, so the picker offers only the
  agent's own default. Reading it is a proposed change to the reserved
  `internal/agents` files.
- **Tests.** Fake peers `test/fakeagents/{copilot,opencode,cursor-agent}`
  (shared `fake_acp.py`) back `test/e2e/acp_presets_flow_test.go`: two messages
  share context, a relaunch replays history, Stop then a new message works, and
  Full auto raises zero cards where standard autonomy raises one.

Known gap: chat does not treat `acp:<name>` as having an approval bridge
(`interactive` in `internal/agents/agentproxy.go`), so a card shown under
standard autonomy cannot be answered. `TestACPPresetAgentsCardIsAnswerable`
holds the proof and is skipped until that reserved file takes the one-line fix.

## Mode mapping

Commandem's permission mode (`--mode plan|default|acceptEdits|
bypassPermissions`) governs **only Commandem's own ACP-session permission
resolution** for a custom agent. Unlike Gemini (`geminiACPArgs`) or Codex
(`codexSandbox`), it does **not** vendor-translate to a CLI flag, because an
arbitrary ACP CLI's own flag vocabulary for "read-only" / "auto-approve
edits" / "full access" is unknown and unverifiable from the registry schema
alone (`command`/`args`/`env`/`sandbox` says nothing about a CLI's own
permission flags).

| Commandem mode       | Custom ACP agent behavior                                                                   |
|-----------------------|-----------------------------------------------------------------------------------------------|
| `plan`                | **Refused outright** (`runCustomACPTurn` returns an error before any process spawns). Commandem cannot independently verify a declared CLI's own read-only mode the way it verified Gemini's `--approval-mode plan`, so it will not claim a read-only guarantee it cannot back. Declare the CLI's own read-only flag directly in `args` if one exists, and simply avoid `--mode plan`. |
| `default` / `acceptEdits` | The ACP engine runs normally: an existing shared grant or policy rule still auto-resolves a request with no human involved (same as every other agent); anything else needs a decision. |
| `bypassPermissions`   | With Full autonomy and a watching chat, ordinary reads, searches, lists, and commands can proceed automatically. Owner Deny, Ask, the unlifted hard floor, and invalid policy sources still constrain the request. Guarded autonomy keeps its scoped fast path. |

A live human watching (`--approve`, i.e. `ChatOpts.InteractiveApproval`)
gets the ordinary approval card for a permission request the vendor emits
and that a grant/policy rule has not already resolved, exactly like Gemini.
**With no one watching** --
`commandem autopilot --agent acp:<name>` (which sets `Unattended: true`,
`InteractiveApproval: false`), or an interactive chat session started
without `--approve` -- a request that would otherwise need a new card is
answered with its own reject option immediately: **ask folds into deny**,
the literal CLAUDE.md doctrine phrase for an unattended run with no human to
ask. This is new generic-engine behavior (`runACPApprovalTurn`'s
`!opts.InteractiveApproval` branch); it is a no-op for Gemini's existing
callers, which only ever reach the ACP engine when
`GeminiApprovalEnabled(opts)` is true, i.e. `InteractiveApproval` is always
already `true` there.

`commandem autopilot --agent acp:<name>` inherits every non-claude-agent
autopilot guardrail with zero extra code (`internal/agentcli`'s and
`cmd/commandem/autopilot_agent.go`'s dispatch is already generic over
`agents.LookupTurnAgent`): `--sandbox`/`--allow`/`--allow-web`/`--cap` are
refused as claude-only and inert (`validateAgentFlags`), and `--verify` is
REQUIRED unless `--force` is passed -- the standard "no claude tool floor
here, the verifier gate IS the guardrail" posture goose already holds.

## Honest limits: what Commandem can and cannot confine

State this precisely in any UI/docs; do not round up.

- **`sandbox = "confined"`** wraps the CLI in the exact seatbelt profile
  Gemini's adapter already uses (`internal/sandbox.WrapConfined`): writes
  confined to the project working dir, network confined to loopback and
  routed through an egress proxy (`internal/egressproxy`) that allows only
  the declared `egress_hosts` (empty = no proxy destinations; loopback remains reachable). This
  is a real, kernel-enforced floor, same class as Codex's `workspace-write`
  sandbox -- **for the directly-spawned process tree**. Like every other
  seatbelt-based confinement in this project (see geminiacp.go's own
  caveat and `internal/sandbox`'s package doc), it does **not** confine
  work done by an already-running or detached helper the CLI spawns outside
  its own process tree, and it does not inspect or limit *what* the CLI
  does within the sandbox -- only *where* it can write and *which hosts*
  it can reach.
- **`sandbox = "none"`** is the fully disclosed opt-out (the goose
  pattern): the CLI runs unconfined. Permission requests the vendor actually
  emits route through Commandem's approval/grant/policy gate; Commandem
  cannot gate an operation the vendor performs without requesting permission.
  Nothing stops an APPROVED call from doing anything the CLI's own process
  can do. The only guardrail for an unattended run in this posture
  is the mandatory `--verify` gate.
- **Commandem does not verify a declared profile's claims.** Unlike Gemini
  (hand-verified against a real `gemini --acp` binary: a real seatbelt
  profile, a real Google-API-only egress allow-list, a real
  `--approval-mode` flag vocabulary, re-verified on CLI upgrade per the
  project's "external contract" doctrine), a custom profile is exactly what
  the operator typed into `acp_agents.toml`. A `sandbox = "confined"` entry
  with a wide-open `egress_hosts` the operator wrote themselves is still
  "confined" as far as Commandem is concerned -- the posture is only as
  trustworthy as the person who declared it, which is why it is a disclosed,
  per-profile, hand-authored choice rather than an auto-detected one.
- **`plan` mode is refused, not degraded.** A silently-weaker-than-claimed
  read-only mode is worse than an honest refusal; see the mode table above.
- **No tool-UI-surface contribution.** Unlike Paseo's plugin-registered
  providers (`runAcpProvider`), a custom ACP agent cannot register new
  sidebar panes, composer pills, or settings screens -- it is a chat/
  autopilot engine binding only, matching Commandem's existing plugin-trust
  boundary (see CLAUDE.md's plugin-marketplace scope-evolution entry).
- **Resume is provider-owned.** Exactly like Gemini/Codex, Commandem never
  invents a session id; `session/load` with the wrong id is the declared
  CLI's own decision to accept, reject, or start fresh.

## Deferred (named, not silently dropped)

Two items this section originally deferred have since shipped (wave 3 follow-
up, recorded here rather than silently deleted, per CLAUDE.md's causal-design
directive):

- ~~A `commandem acp ls|add|rm` CLI verb~~ -- **shipped**, see the Registry
  section above.
- ~~`open --agent acp:<name>`~~ -- **shipped**: `internal/agentcli.Lookup`
  now resolves an `acp:<name>` routing id dynamically against
  `acp_agents.toml` (falling through to the static built-in registry first),
  so `open`, `ResolveWithDefault`, and `--print` all launch the identical
  declared binary a `chat`/`autopilot` session would, with zero new
  per-CLI code in `internal/agentcli` itself -- the Mission 806 plan's own
  "Wire it into: chat, autopilot, and agentcli's dispatch registry" is now
  fully closed. `autopilot --agent acp:<name>` already worked before this
  (it goes through `LookupTurnAgent`, not `internal/agentcli`); its own
  per-agent documentation string was not revisited in this follow-up and
  remains a smaller, independent polish item if it ever reads as stale.

Still actually deferred:

- **Plugin-distributed provider registration** (Paseo's `runAcpProvider`
  plugin contract). Explicitly named as a non-goal in the Mission 806 plan
  itself -- a bigger, separate lift against Commandem's stricter
  plugin-trust model.

## Real ACP CLIs that exist today

Per the task's own instruction, none of the following were installed or
executed -- this is desk research with dated citations, not a verified
compatibility claim for any specific CLI.

The canonical, maintained adopter list is Zed's own ACP page
(<https://zed.dev/acp>, fetched 2026-10-14), which names **47 agents**
under "Agents on ACP" as of that date, including (a representative subset):
Claude Agent (Anthropic's Claude Code, via the "Claude Code: Now in Zed"
integration), Codex CLI (OpenAI, "now available through ACP"), Gemini CLI
(Google, "Google's Gemini CLI Agent Comes to Zed"), Goose (Block), Cursor,
GitHub Copilot, Google Antigravity, JetBrains Junie, Qwen Code, Cline,
OpenHands, OpenCode, Devin, Factory Droid, and Docker's `cagent`. This
independently corroborates (and modestly exceeds) the 42-entry catalog
`paseo-analysis-2026-10-13` (internal, not in this repo) §1.3 cites from Paseo's own
`public-docs/supported-providers.md` (Paseo repo clone, 2026-10-13) --
two independently sourced lists naming largely the same ecosystem.

Provenance, per a 2026-10-14 web search (sources: `blog.marcnuri.com`,
`jetbrains.com/acp`, `goose-docs.ai`): ACP was originally published by Zed
Industries (August 2025) as an open standard for editor<->agent
communication; Google built an ACP-compatible Gemini CLI as the first
external integration used to validate the protocol design; Goose ships a
native `goose acp` subcommand; JetBrains announced co-developing ACP with
Zed (October 2025) and the two co-launched a shared public "ACP Agent
Registry" (January 2026, per the same search's summary -- not independently
fetched here, so treat that specific date as [reported], not [verified]).

None of this changes `internal/acpagent`'s design: it does not hardcode or
trust any name from the lists above (that would reintroduce the closed-list
problem Mission 806 exists to close) -- it is purely desk evidence that the
registry's target ecosystem is real, large, and growing, which is the
"asymmetric cost" case the Mission makes for a generic adapter over N
bespoke ones.

## Grok Build: current state (December 2026)

Grok runs live today under the workspace sandbox profile only
(`--sandbox workspace`). Commandem also passes `--add-dir` for its support
directory and the workbench folder, each when it exists; that flag adds context and does not
grant write access. The custom writable profile (a named Grok
profile that adds approved write roots on top of workspace confinement) is
qualified against fixtures only and does not run in live chats yet. No Grok
profile grants write access to the whole Commandem support directory.
Explicit reasoning effort is still refused on the Grok route: the default
omits the flag, and the effort picker presets are pending. See
`docs/provider-mode-contract.md` for the verified Grok CLI capabilities.

## Antigravity: current state (December 2026)

Antigravity (`agy`) is listed among ACP-capable CLIs above, while Commandem's
built-in `antigravity` engine (`internal/agents/antigravity.go`) currently
drives `agy --output-format stream-json --disable-slash-commands` (the native
Antigravity ACP route is **pending** review fixes). What is built and what is
still **pending** on `main`:

- **Live tool steps and approval journal:** watched PreToolUse decisions write
  to the durable approval journal (`policy_audit.jsonl`), and the proxy
  forwards Antigravity tool steps live (**pending** on `main`).
- **Opt-in `agy usage` lookup (**pending**, `c95cd54e4`):** gated by
  `antigravity_usage_refresh = true` in `settings.toml` (off by default),
  rate-limited with a 2-minute cooldown and exponential backoff (`1m` to `30m`).
  Models both `Gemini Models` and `Claude and GPT models` (`weekly` and `5h`
  windows each, with `source` and `as_of`), rendering unix epoch-0 resets as
  `--` / `n/a` (`not_applicable`) rather than 1969 or `0%`, and leaving missing
  fields `unknown`.
- **Seatbelt scope and gate disclosure (**pending**, `8eccec8c9`):** interactive
  Full access (`bypassPermissions`) confinement under macOS seatbelt is
  reviewed and held for the live four-row sandbox probe. Its writable roots are
  strictly the lane's own workbench, the project workspace, five store subpaths
  (`announce`, `announce_acks`, `announce_named`, `squadrons`, `slots`),
  provider state, and temp scratch (support root, policy files, and sibling
  workbenches remain read-only; fail closed), and `SpawnDisclosure` reports the
  approval gate as `none`.
