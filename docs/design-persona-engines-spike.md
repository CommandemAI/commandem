# Persona delivery to Codex, Gemini and Antigravity: investigation spike

> Status (2026-11-12): the owner-approved live checks in
> `docs/data-persona-live-checks.md` ran after this spike. They confirmed the
> Codex and Gemini fake-receiver findings on real models, and CHANGED the
> Antigravity plan: `--agent` is applied only when a conversation is created and
> is ignored on `--conversation` resume, so a persona pick on an open Antigravity
> chat starts a new conversation (owner-confirmed) or is left unchanged. Gemini's
> overlay works only on the API-key route (the Google sign-in was rejected with
> it). Sections 3 and 5 below are read with that correction; the build follows
> the live results, not the READ-grade Antigravity rows.

Mission `m-ff91ecf0`, 2026-11-12. Question: can Commandem deliver a full chat-tab
persona (instructions plus enforced tool limits) to Codex, Gemini and
Antigravity itself, without waiting on the vendors? Context: the Claude seam is
`10a606bfd` (`--append-system-prompt`, `--tools`); the Teams design
(`b7dd4e86c:docs/design-teams-personas.md`) requires instructions AND tool limits
for every member and says "refuse the engine rather than guess".

Versions: `codex-cli 0.167.0`, `gemini 0.66.0`, `agy --version` 1.5.6 (the `agy acp`
server reported itself as 1.5.7 in its initialize reply; unexplained, record both).

## Evidence grades

- **RUN**: observed by running the installed binary against a fake receiver or
  a local sandbox (reproducible with `docs/persona-spike-tools/`).
- **READ**: read from `--help`, a generated schema, a config/feature list, or an
  adapter source file. Not exercised.
- **INFER**: reasoned from the above. Needs a check.

## Method, and the limits that applied (read this before trusting RUN)

- Codex: a throwaway `CODEX_HOME` whose only provider is a fake Responses
  receiver on 127.0.0.1 (`fake_responses.py`), `requires_openai_auth=false`, no
  account. The receiver records the exact request body (`instructions`, `input`
  items, `tools`). A fake model can also emit a function call so tool and
  approval behavior is observable without a real model.
- Gemini: throwaway `GEMINI_CLI_HOME`, fake key, `GOOGLE_GEMINI_BASE_URL` pointed
  at a fake receiver (`fake_gemini.py`), proxy variables pointed at a dead port.
- Antigravity: see its section. Part of that evidence was gathered in a way the
  coordinator later ruled out (it used `session/prompt` against a fake receiver,
  and one probe opened a sign-in). It is labelled and the owner may discard it.
- The coordinator's later rule (no prompt invocations at all, nothing that can
  start a login) was applied from that point only. The list of commands that
  could have contacted an account or opened a browser is at the end.
- No real provider turn was sent. No real model received any prompt text. The
  Codex and Gemini "turns" went to local fakes.

## 1. Codex

### 1a. Codex app-server, watched (`thread/start|resume`, `turn/start`)

| Persona part | Mechanism | Enforced or instructed | Grade |
|---|---|---|---|
| Instructions, NEW thread | `thread/start` param `developerInstructions` arrives as a developer-role input message | Instructed | RUN (marker found in request `input`, tools also changed by the same call) |
| Instructions on RESUME of an existing thread | `thread/resume` `developerInstructions` is accepted but NOT applied; the persona frozen at creation stays in history | n/a | RUN (red: new marker absent, old marker still present) |
| Instructions swap on an existing thread | `thread/inject_items` with a raw developer message item is appended to model-visible history and reaches the model; old persona text remains in history | Instructed, additive (old persona not removed) | RUN (marker at input[19], role developer) |
| Instructions size limit | none in schema (`string or null`) | | READ; actual limit not measured |
| Read/write level | `thread/start|resume` `sandbox`, `turn/start` `sandboxPolicy` ("for this turn and subsequent turns") | Enforced by kernel sandbox (seatbelt) | READ for the RPC fields; kernel behavior RUN under `codex sandbox` (below) |
| Mid-session change of sandbox | `turn/start.sandboxPolicy` and `thread/resume.sandbox` per turn; Commandem already sends both each turn | Enforced | READ + INFER (a context-update developer message appeared on resume with a changed sandbox) |
| Network level | `sandboxPolicy.networkAccess` / `sandbox_workspace_write.network_access` | Enforced by kernel sandbox | RUN under `codex sandbox` (workspace-write: curl cannot resolve; with `network_access=true`: 200) |
| MCP servers on/off | `config` object on `thread/start|resume`, or `-c mcp_servers.X.enabled=false`; user's global config untouched | Enforced (server not offered) | RUN (`enabled=false` removed `mcp__fk`); thread-level `config` mcp RUN for loading only |
| MCP per-tool allow/deny | `enabled_tools` / `disabled_tools` on the server entry | Enforced (tool not offered) | RUN with `-c` on `codex exec`; on app-server `config`: INFER (same config layer) |
| Built-in tool removal | `config: {features:{shell_tool:false}, web_search:"disabled"}` on `thread/resume` removed `exec_command`, `write_stdin` and `web_search` from the request `tools` of an existing thread | Enforced (tool not offered) | RUN |
| Other built-ins | `view_image`, `request_user_input`, `multi_agent_v1`, goal tools stayed in every probe; no key tried | | RUN (still present). `apply_patch` was not offered by the fake model, so it could not be tested |
| Command limits, watched | See "Approval path" below | Mixed | RUN |

Approval path (RUN, fake model emitting an `exec_command` call, decline reply):

| approvalPolicy + sandbox | Result |
|---|---|
| `on-request` + `workspace-write` | write inside workspace ran, NO approval request reached the client (file created) |
| `untrusted` + `workspace-write` | `item/commandExecution/requestApproval` arrived; decline left no file |
| `on-request` or `never` + `read-only` | no file; no request |
| MCP tool call (unannotated tool), either policy | `mcpServer/elicitation/request` arrived; decline gave `mcpToolCall failed: user rejected` |

Consequence: Commandem's normal watched Codex policy (`on-request`) lets in-sandbox
commands run without ever asking, so a persona command allow-list applied "in
the approval callback" would miss them. Full autonomy already uses `untrusted`
for exactly this reason (`codexapproval.go`). A persona allow-list needs
`untrusted` plus the existing `sharedDenied` check, or inventory removal. Codex's
own known-safe command set still skips the request under `untrusted` (READ from the
`codexapproval.go` comments; not enumerated here). Requests Commandem answers
`-32601` today (anything other than command/file-change approvals) never grant.
`item/fileChange/requestApproval` exists (READ in code, not exercised).

### 1b. Codex exec / resume, unwatched

| Persona part | Mechanism | Enforced or instructed | Grade |
|---|---|---|---|
| Instructions, first turn | `-c developer_instructions="..."` becomes a developer message | Instructed | RUN |
| Instructions on `exec resume` | `-c developer_instructions` is IGNORED; the first-turn text persists from the session file | n/a | RUN (red) |
| Base-instruction override on resume | `-c model_instructions_file=<path>` IS applied on resume but REPLACES Codex's own base prompt (input[0] became the file only) | Instructed, and removes the vendor prompt | RUN. Not recommended as "append" |
| Project file route | `AGENTS.md` in the cwd is re-read on resume | Instructed | RUN; writes into the user's project, so rejected |
| Read/write | `-s` first turn; resume uses `-c sandbox_mode=...` (existing code `agentproxy.go`) | Enforced (kernel) | READ (code) + RUN for the kernel behavior |
| Network | `-c sandbox_workspace_write.network_access` | Enforced | RUN under `codex sandbox` |
| MCP / built-in tools | `-c mcp_servers.X.enabled|enabled_tools|disabled_tools`, `-c features.shell_tool=false`, `-c web_search="disabled"` | Enforced (inventory) | RUN on first turn. On resume `-c` is honored (shown by `sandbox_mode` and `model_instructions_file`), so features on resume are INFER |
| Command limits | No approval channel exists in `exec`. Only sandbox level, inventory removal, and `approval_policy="never"` | Enforced only coarsely | READ |

Codex `codex sandbox` red/green (RUN, no model): `-c sandbox_mode="read-only"`:
`echo > w.txt` gave `Operation not permitted`. `workspace-write`: write succeeded.
`workspace-write` network: `curl` failed `Could not resolve host`; with
`sandbox_workspace_write.network_access=true`: HTTP 200 (this one command made a
real HTTPS request to example.com, no account).

### 1c. What Codex cannot do without the vendor

- Replace or edit a persona already stored in a thread (resume ignores both
  `developerInstructions` and `-c developer_instructions`). Only an appended developer
  message (`thread/inject_items`) or a new thread works, and the old persona stays
  in history, so "persona swap" is instruction-only and never clean.
- Append (not replace) a base prompt per invocation.
- Remove a specific built-in tool other than shell and web search by a known key
  (view_image, multi_agent, goal tools, apply_patch were not addressable).
- Make commands Codex considers safe or in-sandbox visible to a Commandem
  allow-list under `on-request`.
- Guarantee `inject_items` persistence semantics across `thread/resume` and
  compaction: not tested (INFER).

## 2. Gemini 0.66.0

### 2a. Gemini headless (`gemini -o stream-json -p`, `--resume <id>`)

| Persona part | Mechanism | Enforced or instructed | Grade |
|---|---|---|---|
| Instructions | `GEMINI.md` under `$GEMINI_CLI_HOME/.gemini/` lands in the request `systemInstruction` (appended to Gemini's own); a project `GEMINI.md` instead lands in the first user content | Instructed | RUN |
| Instructions on resume | Re-read every run: after `--resume <id>` the NEW file text replaced the old one, and history (turn 1 and 2) was in `contents` | Instructed, replaced cleanly, resent each turn | RUN |
| Full system prompt replacement | `GEMINI_SYSTEM_MD=<file>` replaces the whole system instruction (73 chars) | Instructed, drops the vendor prompt | RUN. Not recommended |
| Size | a 31 KB system instruction was accepted by the CLI; no limit measured | | RUN (accepted), limit unknown |
| Read/write level | `--approval-mode plan|default|auto_edit|yolo`, `-s` seatbelt (existing adapter) | `plan`: write tools stay in the inventory but a write outside the plans dir was denied (engine). Headless `default`: write tools absent from inventory and the call failed. `yolo`/`auto_edit` wrote the file | RUN (approval modes, red/green by a fake `write_file` call); `-s` READ |
| Mid-session change | flags are per process and Commandem spawns one per turn | | RUN by construction (resume used different flags) |
| MCP servers | `--allowed-mcp-server-names` (per invocation) | Enforced (0 server tools offered) | RUN |
| MCP per-tool | settings `mcpServers.X.includeTools` / `excludeTools` | Enforced (inventory) | RUN (includeTools). Needs a settings file, i.e. an overlay `GEMINI_CLI_HOME`, not a flag |
| Built-in tools | settings `tools.core` (allowlist) and `tools.exclude` | Enforced (inventory) | RUN |
| Policy engine | `--policy <file>`; a TOML `[[rule]] toolName/decision="deny"/priority` removed `run_shell_command` and `write_file` from the inventory and the call failed even under `--approval-mode yolo`; per invocation, no settings write | Enforced | RUN. `--allowed-tools` is marked deprecated in favor of this (READ) |
| Command limits | No approval channel in headless. Policy files with `toolName` rules work. Argument or command-prefix rules were not tested | Enforced for whole tools | RUN (tool level); command level not tested |

### 2b. Gemini ACP, watched (`gemini --acp`, `session/load`, `session/prompt`)

| Persona part | Mechanism | Enforced or instructed | Grade |
|---|---|---|---|
| Instructions | same `GEMINI.md` in `GEMINI_CLI_HOME`; `session/load` of an existing session, then `session/prompt`: new text in `systemInstruction`, old text absent, prior turns plus the new one in `contents` | Instructed | RUN |
| Alternative | a typed context block in the next `session/prompt` (the Teams design's proposal) | Instructed, lands in history | INFER, not run |
| Read/write | `--approval-mode` launch arg; `session/load` also returns `modes.availableModes` (default, autoEdit, yolo, plan) | Enforced | RUN for arg; a per-session mode switch was not exercised (READ) |
| MCP | `session/new|load` `mcpServers` (Commandem passes `[]`), `--allowed-mcp-server-names`, settings | Enforced | INFER from headless; not run on ACP |
| Built-in tools | `tools.core`/`tools.exclude`/`--policy` | Enforced | `--policy` RUN on ACP (no permission request, no file); settings variants INFER |
| Commands | In `default` mode a `run_shell_command` call produced `session/request_permission` (cancel left no file). A `read_file` call produced NO request. `auto_edit` writes need no request (headless RUN; ACP INFER) | Mixed | RUN |

Gemini cannot: add persona text without a file under `GEMINI_CLI_HOME` or the project
(no flag or env that appends; `GEMINI_SYSTEM_MD` replaces). Commandem already builds a
throwaway `GEMINI_CLI_HOME` with symlinked sessions for the API-key route
(`geminikeyhome.go`, READ); the persona file and a `settings.json` slice would live
there. Honest limit: that overlay must exist on every Gemini route, including OAuth,
and must not lose history or credentials (not tested). Read-class tools never ask in ACP,
so an allow-list for reads needs `--policy` or `tools.core`, not the approval hook.

## 3. Antigravity (`agy`)

Offline surface actually allowed: `--help`, `--version`, `agy agents`,
`agy mcp ... --help`, `agy acp --help`, `agy --settings` validation, the adapter
docs, and the existing Commandem hook design. Everything below the RUN-labelled
rows is from help text and the adapter assessment.

| Persona part | Mechanism | Enforced or instructed | Grade |
|---|---|---|---|
| Instructions, headless print mode | `--agent <slug>` ("Agent for the current CLI session") selects `.agents/agents/<slug>/agent.md` (the compiler's output path); body is the persona | Instructed | READ (help + compiler). Whether print mode loads it, and whether it applies on `--conversation` resume: NOT verified |
| Instructions, ACP | `agy acp --agent <slug>` and `session/new|load` `_meta.antigravity.systemPrompt.append`; `initialize` advertises `systemPrompt: {append: true}` | Instructed | READ for the capability flag (initialize reply, RUN). Delivery to the model: see below |
| Tool limits | agent.md `tools:` frontmatter; `commandExecutionPolicy` frontmatter (`off`, `sandbox`); per-session `--sandbox`, `--mode accept-edits|auto|plan`, `--dangerously-skip-permissions` | Inventory and policy | READ. See below for the fake-receiver observation |
| Per-session settings | `--settings '<json or file>'` "never saved"; unknown keys are rejected. Accepted: `model`, `permissions`. Rejected: `mode`, `sandbox`, `allowedTools`, `mcpServers`, `systemPrompt`, `customInstructions`, `tools`, `agent`, `commandExecutionPolicy`. The shape of `permissions` was not read | | RUN (key validation only) |
| MCP | `agy mcp add|remove|enable|disable` writes the user's `mcp_config.json` under the agy home (global, not per invocation). A per-agent `mcpServers` frontmatter exists in the compiler | Global config | READ. A per-invocation MCP limit was not found |
| Rules files | `GEMINI.md`, `AGENTS.md`, `.agents/rules/*.md` named in the binary's own strings | Instructed | READ (strings only, weak) |
| Commands and tools, watched | Commandem-owned `PreToolUse` hook in `.agents/hooks.json` (existing, `antigravityapproval.go`): matcher `*`, sole gate under `--dangerously-skip-permissions`, subagent calls reached it in one sample | Enforced by Commandem at the hook | READ from `docs/antigravity-adapter-assessment.md` (earlier live evidence on agy 1.5.1, not this spike). A persona allow-list check at the hook is INFER |
| Unwatched | Plan is inert in headless; print mode cannot answer approvals; `--sandbox` has a second native layer that denies headless shell | | READ (assessment) |
| `--add-dir` | Required for workspace access (owner-known) | | READ |

Fake-receiver observation, with the caveat above: `agy acp` accepts
`authenticate{methodId:"gemini-api-key"}` offline and honors
`GOOGLE_GEMINI_BASE_URL`. Run kernel-confined to loopback with a fake key, a
`session/prompt` reached the fake receiver and its request showed: the `--agent`
body text, the `_meta.antigravity.systemPrompt.append` marker, and a tool
inventory of only `read_file` and `manage_task` (agent.md had `tools: [read_file]`). A
`session/load` of the same session with a different `append` replaced the old append,
kept both turns of history, and re-applied the agent. Grade: RUN, but the method is
now disallowed. Treat as a lead, and re-run only under owner approval.
This is the ACP server, not the print-mode path the current adapter uses.

Cannot do without the vendor (or not shown): confirm `--agent` and `--settings` in print
mode; per-invocation MCP limits; a persona that does not require writing an agent.md
into the project workspace (the compiler's destination; a private location is
unknown); any shared-policy translation beyond the existing hook (the assessment
already says no generic file-deny parity); an approval channel in print mode.

## 4. Summary of what the evidence supports

| Engine path | Instructions on resume | Tool inventory limit | Level limit | Per-call command gate |
|---|---|---|---|---|
| Codex app-server (watched) | Only by appending (`thread/inject_items`); resume-time field ignored. RUN | shell, web search, MCP servers and MCP tools: yes. Other built-ins: no. RUN | yes, kernel. RUN | only with `untrusted`; in-sandbox commands skip it under `on-request`. RUN |
| Codex exec/resume (unwatched) | First turn only (frozen); `model_instructions_file` replaces the base. RUN | same keys via `-c`. RUN first turn; resume INFER | yes | none |
| Gemini headless | Yes, re-read each run via `GEMINI_CLI_HOME` GEMINI.md. RUN | `tools.core`, `tools.exclude`, `--policy`, `--allowed-mcp-server-names`, MCP include/exclude. RUN | `--approval-mode`, `-s` | none, but policy denies are engine-enforced. RUN |
| Gemini ACP (watched) | Yes, same file, after `session/load`. RUN | same. `--policy` RUN on ACP, rest INFER | `--approval-mode` | shell asks, reads never ask. RUN |
| Antigravity print mode (current adapter) | unknown; `--agent` READ | agent.md `tools:` READ | `--sandbox`/`--mode` READ | existing hook (READ) |
| Antigravity ACP (not used today) | `_meta` append and `--agent`, observed once (RUN, disallowed method) | agent.md `tools:` (same observation) | `--sandbox` READ | READ |

## 5. Recommended build plan, smallest first slice per engine

Shared rule from the Teams design: resolve one persona snapshot (instructions hash plus
canonical tool set), pin it at the next idle turn boundary, show "pending" until the
receiver evidence confirms, and refuse the engine/definition pair when a limit cannot
be enforced. Build each slice with a fake receiver control that goes red when the
persona field or the restriction is removed (the harness here is the starting point).

**Gemini (smallest, strongest evidence). First slice: instructions + tool inventory
for headless, then ACP.**
1. Add a per-turn overlay `GEMINI_CLI_HOME` (extend `geminikeyhome.go`) holding the
   persona as `.gemini/GEMINI.md` and, for tool limits, pass `--policy <generated
   deny file>` and `--allowed-mcp-server-names` (per invocation, no settings write).
   Keep the sessions symlink so `--resume` keeps history. RED control: drop the file
   and require the marker missing; drop the policy and require the tool back.
2. Same overlay for ACP before `session/load`.
3. Deny read-class tools via `--policy`, not the approval hook.
4. Later: `tools.core` allowlist for definitions that name an explicit set.

**Codex app-server (watched). First slice: new threads get `developerInstructions`
and the tool config on `thread/start`; resumed threads get the config on every
`thread/resume` and the persona once via `thread/inject_items`.**
1. Tool limits first: `config` on `thread/start|resume` with `features.shell_tool`,
   `web_search`, and `mcp_servers.<id>.enabled|enabled_tools|disabled_tools`.
2. Switch the persona turn to `approvalPolicy="untrusted"` so a Commandem allow-list
   sees commands; keep the existing deny check.
3. Persona swap by inject: pending until receiver evidence (the fake records the
   item). Disclose that the old persona stays in history.
4. Admit only definitions whose limits map entirely to those keys; otherwise refuse
   with the label below.

**Codex exec (unwatched).** First slice: new sessions only, via
`-c developer_instructions` plus `-c features/mcp` keys; refuse a persona change on an
existing exec session ("start a new session") because resume ignores it. Do not use
`model_instructions_file`.

**Antigravity.** First slice is a live check, not code. Until the owner-approved check
confirms `--agent` in print mode with `--conversation`, do not wire anything. If it
passes: write the compiled agent.md to a Commandem-private workspace location
(location unknown; confirm), pass `--agent`, and extend the existing PreToolUse hook
to deny any tool not in the persona allow-list. If the print-mode path fails but
`agy acp` works, the ACP route needs its own adapter project (permission exchange
unqualified per the assessment).

## 6. Label text each path would still need

- Codex (all): "Built-in tool limits are partial: shell, web search and MCP are enforced; image viewing, sub-agents and other built-in tools are not."
- Codex app-server swap: "Persona changes are added to the conversation. The previous persona text stays in the history."
- Codex exec resume: "Codex cannot change the persona of an existing background session. Start a new session."
- Codex under `on-request`: "Commands inside the sandbox run without asking. Only `untrusted` shows every command."
- Gemini headless: "Persona instructions are sent each turn and can be ignored by the model. Tool limits are enforced by the engine."
- Gemini ACP: "Read-only tools never ask for approval; limit them with the tool list, not approvals."
- Gemini (all): "Command-level limits inside a tool are not enforced. Whole tools are."
- Antigravity (print mode): "Persona and tool limits are not verified for this engine." (current state)
- Antigravity (after a passing check): "Tool limits are enforced at Commandem's tool check. Persona instructions are not guaranteed to be followed."
- Everywhere: "A hostile local program running as you can edit these settings. This is not protection against that."

## 7. Owner-approved live checks still needed (each needs a real provider turn or sign-in)

1. Codex: a real-model turn on a persona thread confirming the model follows an appended
   developer message after `thread/resume`; that `thread/inject_items` survives a
   second `thread/resume` and compaction.
2. Codex: which real-model built-in tools exist (apply_patch, view_image) and whether a
   key removes them; and the safe-command set that skips `untrusted`.
3. Codex: `features.*` via `exec resume -c` against a real session file.
4. Gemini: a real OAuth account with the overlay `GEMINI_CLI_HOME` (history preserved,
   credentials intact, sessions resume).
5. Gemini ACP: `session/new|load` `mcpServers`, `tools.core` and a per-session mode
   switch; whether `auto_edit` writes ask in ACP.
6. Gemini: `--policy` rules with argument or command-prefix patterns.
7. Antigravity: print mode with `--agent` on a new project and on `--conversation`
   resume; that agent.md `tools:` really removes tools in print mode; the accepted
   shape of `--settings permissions`; where a private agent.md may live; whether a
   hook-denied tool also appears in subagents; the 1.5.6 vs 1.5.7 version question.
8. Antigravity ACP (optional): repeat the `_meta.antigravity.systemPrompt.append`
   observation under owner approval if an ACP adapter is ever considered.

## 8. Commands run that could have contacted an account or opened a browser

No command used a real account on purpose. In the order they could matter:

- `agy --agent pers --sandbox --output-format stream-json --disable-slash-commands
  --new-project -p "headless hello"` (print mode, throwaway HOME, kernel
  loopback-only sandbox): it started an Antigravity OAuth sign-in and printed the
  Google authorization URL, which appeared on the owner's screen. Killed by the
  coordinator. This violated the hard limit.
- `agy acp` four times: initialize only (no sandbox, dead proxy variables);
  `authenticate gemini-api-key` + `session/new` (same); then two runs with
  `session/prompt` (and one with `session/load`) under a loopback-only `sandbox-exec`.
  The key was a fake string. The `session/prompt` runs sent a prompt, but only to the
  local fake receiver; no external connection was possible. The first two runs were
  not network-confined, only pointed at a dead proxy.
- `agy agents`, `agy mcp --help`, `agy --settings ...`, `agy --version`,
  `agy acp --help`: in a throwaway HOME. `agy` created state under
  `ah/.gemini/` there. It has an updater directory; I did not check whether any
  command made an update or analytics request (it is a Go binary, and the first
  runs had no network guard).
- `gemini -p ...` many times and `gemini --acp` several times: `GEMINI_API_KEY=fake-key`,
  `GOOGLE_GEMINI_BASE_URL` to the local fake, `HTTPS_PROXY`/`HTTP_PROXY`/`ALL_PROXY`
  to a dead port, throwaway `GEMINI_CLI_HOME` with `selectedType: gemini-api-key`
  and auto-update off. No sign-in URL appeared. These were not kernel-confined, so a
  code path that ignores proxies could have reached the network; the receiver log
  shows only loopback requests, which does not prove nothing else was attempted.
- `codex exec`, `codex exec resume` and `codex app-server` many times: throwaway
  `CODEX_HOME`, fake provider with `requires_openai_auth=false`, no login command run.
  No kernel network guard. `codex app-server` start-up can do its own background
  work (e.g. plugin or remote-control status); not inspected.
- `codex sandbox ... curl https://example.com` and an unsandboxed control `curl
  https://example.com`: real HTTPS requests to example.com, no account.
- `codex features list`, `codex app-server generate-json-schema`, `--help`, `--version`
  for all three: local only as far as known.
- No command opened a browser by design. The Antigravity sign-in above printed a URL and
  waited for a pasted code; whether it also launched a browser is unknown (the
  coordinator reports it appeared on screen).

## 9. Reproduction

`docs/persona-spike-tools/`: `fake_responses.py` (Codex receiver, optional canned tool
call via `FAKE_CALL_FILE`), `fake_gemini.py` (Gemini receiver, `FAKE_GCALL`),
`fake_mcp.py`, `appserver_client.py`, `appsrv_approval.py`, `acp_client.py`,
`show.py`, `gshow.py`, `netguard.sb` (loopback-only seatbelt profile; verified to block
example.com and allow loopback), and the Gemini deny policy. Only use the Codex and
Gemini harnesses without a prompt-free alternative if the owner re-approves prompts to
fakes. The Antigravity ACP use of `acp_client.py` is the disallowed method.
