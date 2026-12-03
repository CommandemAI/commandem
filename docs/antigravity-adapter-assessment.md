# Antigravity CLI adapter assessment

> Current contract (owner decision, 2026-11-15): watched non-Plan approvals use
> the [workspace-hook transport](#implemented-hooksjson-backed-live-approvals-2026-10-27).
> Default asks unless a known read or eligible shared grant applies. Accept edits
> auto-approves only resolved mapped edits inside the workspace; outside, missing
> or unresolvable targets ask once without grants. Full access auto-approves
> ordinary calls only when no resolved explicit policy restriction requires
> otherwise. After existing explicit consent is resolved, owner and repository
> Ask rules require a live owner's decision, including in Full; without an armed
> interactive owner they deny by name.
> Resolved Deny rules preempt reuse. Existing explicit eligible saved/session
> consent retains its reuse order; adding an Ask alone does not revoke it.
> Protected gate controls and unclassifiable shell execution ask once in every
> hooked mode. Recognized hard-floor commands deny before grants.
> This is best effort by name, not an OS boundary. Native hook reload and failure,
> scripts and path races remain unverified. Plan has no effect under the headless
> flags and does not arm the hook. Native-only turns have no Commandem cards.
> The wildcard matcher covers current and future names. The recorded live agy
> 1.5.1 samples cover `run_command`, `write_file` and `edit_file` (`Path`); they
> do not establish Full-mode owner/repository Ask behavior. Five older file-tool
> spellings were not verified on that version. This summary states the rule,
> not a new native/provider qualification. Earlier dated observations and negative
> receipts retain their original scope below.

2026-09-13: feasible for chat and owned-session resume; approval parity is not
established. Local `agy --version` reports 1.2.2; `agy --help` confirms print,
stream JSON input/output, explicit `--conversation`, model/effort selection,
plan/accept-edits modes, and sandbox flags. No installation is needed here.

Official references:

- [Installation and authentication](https://antigravity.google/docs/cli/install/)
- [Headless protocol](https://antigravity.google/docs/cli/headless/)
- [Permissions](https://antigravity.google/docs/cli/permissions/)

Proposed Commandem implementation:

1. Add a distinct `antigravity` provider with executable discovery including
   the GUI fallback `~/.local/bin/agy`. Retain Gemini as the API/enterprise adapter.
2. Map vendor events to ChatEvent, preserving conversation ownership, tool
   activity, terminal failures, and cumulative-usage semantics. Add protocol
   fixtures before wiring the provider picker.
3. Use explicit conversation IDs across turns and model changes. Keep old
   Gemini history readable; do not feed Gemini IDs to Antigravity or claim a
   native history migration without testing one.
4. Begin with disclosed native permissions. The documented stream rejects
   approval control messages, and unapproved headless tools can be soft-denied
   without a failing process exit. Surface those denials instead of presenting
   successful text generation as successful tool execution. Shared policy
   translation needs a separate, verified mechanism; blanket permission bypass
   is not a substitute for Guarded auto.

A live, read-only headless probe was requested but the execution tool returned
`Rejected("rejected by user")`. No live authentication, response, or resume was
verified during this assessment. That does not establish an authentication
failure. CLI support is not yet implemented or exposed in Commandem.

## Implemented adapter (2026-09-13)

The separate `antigravity` chat provider locates `agy` on PATH or the GUI
fallback paths; `COMMANDEM_ANTIGRAVITY_BIN` is an explicit executable override.
It requests streaming output and disables slash-command expansion. A fresh chat
uses native `--new-project` while running in the registered repository; without
that flag Antigravity ignores the process working directory and gives file
tools its global scratch project. Default,
Accept edits, and Plan retain terminal sandboxing. The explicitly selected Full
access mode maps to native `--dangerously-skip-permissions` with no sandbox;
Commandem never infers that flag from its separate autonomy tier. Each subsequent
turn uses the exact returned conversation ID through
`--conversation`, never the account's most recent conversation. Gemini IDs and
credentials are not reused.

The composer offers Default, Accept edits, Plan, and an explicit Full access
choice, plus the provider default or a custom model ID and low/medium/high
effort. Unsupported inherited modes resolve visibly to Default in the composer;
an explicit unsupported CLI mode is rejected. Plan is read-only, enforced by
Commandem's own PreToolUse gate in every path (watched, unwatched, unattended):
agy's native `--mode plan` is inert while slash-command expansion is disabled
(live retest 2026-11-10), so Commandem no longer passes it and never treats it as
the enforcement. The plan gate denies every mapped file write and edit, every
shell command not classified read-only (a literal `git status` with plain output flags, or `command -v`; env prefixes, wrappers, redirects and git config overrides such as `-c`/`GIT_CONFIG_*` are denied), and every
unrecognized or state-changing tool, without a card; reads pass. `--sandbox`
stays on so a native hook failure leaves headless auto-deny in place. Limits:
best effort and lexical, not an OS boundary (repository config already on disk, e.g. core.fsmonitor, could still run code under `git status`); writes to `.agents/hooks.json` are denied in every mode; the hook installs
`.agents/hooks.json` in the workspace (git-excluded); native hook reload/crash
behavior and any tool agy does not send to the hook are unverified.
Commandem passes `--disable-slash-commands` so a prompt beginning with `/`
cannot expand a slash command or skill.
Native Antigravity settings still determine tool permissions in sandboxed modes.
Commandem does not change those global settings, export shared grants to them,
or send the unsupported control-request/response protocol. Successful-exit stderr is surfaced
because a soft-denied tool does not necessarily fail the whole turn.

Native usage is conversation-cumulative. The adapter currently marks turn usage
unavailable rather than displaying it as context size or counting prior turns
again. Live conversation IDs persist through the existing provider-specific
preferences. Import/listing of Antigravity's native transcript archive is not
implemented; Gemini's archive remains available through Gemini.

Verification evidence: installed agy 1.2.2 accepts the documented flag vocabulary.
A live `agy models` invocation reached the CLI but exited with a request to sign
in. Account catalog discovery and live chat/resume therefore remain unverified.
The model picker retains provider-default/custom-ID selection; it does not ship
an invented catalog. Fake-CLI tests cover stream mapping, exact resume arguments,
unsupported mode rejection, terminal statuses, and soft-denial diagnostics.

Local verification completed: full internal/agents suite, focused Antigravity
race checks, CLI build/help/documentation contracts, and 15 Swift provider and
Gemini/Codex integration tests passed. The Antigravity picker and mode control
were mounted in scripted layout checks. A two-turn real Commandem proxy smoke
with a fake agy process verified fresh-first-turn/exact-second-turn resume. An
initial ad-hoc assertion used `session` instead of the shared wire field
`session_id`; correcting the harness produced a passing smoke. No live vendor
conversation success is claimed.

### Effort follow-up

The first adapter build exposed native effort in preferences/launch arguments
but missed the composer's Claude-only menu guard. Both Codex and Antigravity now
have a visible effort dropdown beside the model picker and in the command menu.
Codex model discovery carries each model's supported reasoning levels. Its
approval transport now passes `effort` to `turn/start`, as supported by the
installed CLI's generated JSON schema; previously that transport omitted it.
Antigravity supports default (no override), low, medium, high. Account models
remain unavailable until sign-in; a repeat `agy models` check confirmed this.

### Native sign-in handoff

The command menu now exposes Sign in to Antigravity under Model & reasoning.
Its dialog opens a dedicated interactive Terminal session via
`commandem model --agent antigravity --sign-in`. Authorization URLs and codes
belong to that native process, never the chat transport. A new uniquely titled
Terminal session avoids inserting shell commands into an existing agent prompt.
The CLI executable is resolved through the same override/PATH locator as chat
and shell-quoted through the existing Terminal dispatcher.

Check connection & refresh models invokes `commandem model --agent antigravity
--json`. A successful check returns the native catalog as `catalog_text`; the
dialog displays it with selectable text. The CLI does not expose a verified
structured model schema, so no guessed table parser is shipped. A failed check
surfaces its native diagnostic. No credentials, codes or tokens are accepted or
persisted by this UI. Real account sign-in remains a user/browser operation.

### Shared provider account dialog

Account & sign-in replaces the Antigravity-only entry for Claude, Codex and
Antigravity. Native commands are selected from verified installed CLI help:
`claude auth login`, `codex login`, or interactive `agy`. Only provider profile
paths (CODEX_HOME / CLAUDE_CONFIG_DIR) are carried into the Terminal handoff;
credentials are not copied into shell commands.

`model --agent claude|codex --check-account` runs native status checks. It returns
only sign-in confirmation and selected Claude method/plan fields, suppressing
raw native output that may contain API-key fragments. For Claude it also
derives `billing_kind` from the selected native status evidence: a nonempty
API key source other than `none` takes precedence and means `api_credits`,
even when a subscription plan is also present. Without that API source, a
known plan means `subscription`; otherwise billing stays `unknown`.
Organization labels with email-bearing or personal-organization shapes are
omitted; other selected `org_name` labels can be shown. Account email and
organization id are never decoded. This classification is not a measured
charge or proof that a subsequent model request succeeds. The same dialog refreshes
Codex's local catalog (explicitly labeled cached), lists Claude's existing chat
choices, and reuses the existing Codex quota indicator / Claude usage view.
These checks do not claim a fresh model request succeeded and do not restart
active chats. Scripted tests exercise dispatch quoting/profile isolation,
status success/failure redaction, provider routing and mounted dialog layout.

### Embedded terminal correction (supersedes app-side external handoff)

The owner pointed out that Commandem already includes a persistent SwiftTerm
PTY. The app now reuses it inside Account & sign-in for all three providers.
`model --sign-in --embedded` replaces the CLI process with the native login
executable, preserving the PTY and process identity. No shell command is pasted
into an existing project terminal. Provider PATH/profile handling uses the same
native locator/environment helpers as other launches.

A dedicated account terminal remains in TerminalRegistry when the dialog closes
and is borrowed again on reopen. Start new sign-in replaces only that account
session; Close sign-in terminal explicitly terminates it. The standalone CLI
without --embedded retains its external Terminal handoff as a fallback.

Verification: a real PTY smoke across fake Claude, Codex and Antigravity login
executables confirmed terminal input, exact native arguments and preserved PID.
Seventeen Swift tests passed, including registry persistence/close and mounted
terminal layout; Go dispatch/CLI checks passed. Browser authorization itself
remains a user operation and is not claimed tested.

## Live verification (2026-09-15)

The account sign-in gap is closed. With the owner signed in, `commandem model
--agent antigravity --json` returned the real native catalog (14 models on that date:
Gemini 3.8/3.7/3.6 Flash and 3.1 Pro effort variants, Claude Sonnet 4.6 /
Opus 4.6 Thinking, GPT-OSS 120B Medium; the 2026-11-05 catalog on agy 1.5.1
returned 6, so the count is account- and version-dependent, not fixed). A live one-turn chat through the
adapter on a registered project produced session/delta/message/result events
end to end, and a two-turn probe confirmed real conversation resume: the same
conversation ID was reused on turn 2 via `--conversation`, and the model
recalled turn-1 content. Turn usage remains reported unavailable, as designed
(native usage is conversation-cumulative).

The owner's report that coding turns remained broken supplied the missing tool
probe. Native logs showed a sandboxed headless tool confirmation resolving with
`approved=false`; there is no approval-response channel in the stream protocol.
An isolated Commandem proxy run in explicitly selected Full access then emitted
real `run_command` tool/tool-result events, wrote a 21-byte proof file with the
expected content and newline inside the registered repository, and completed
successfully. That run first exposed and then verified the `--new-project`
binding fix: before it, the same adapter wrote to Antigravity's global scratch
directory despite the correct process cwd.

Sandboxed tool execution remains dependent on native policy and tools needing
review are denied, as the in-chat notice says. Full access is intentionally a
provider-specific per-pane selection and is never inherited from Claude's
Guarded auto setting. Scoped shared approvals remain unavailable because the
vendor stream still has no approval-response transport. The per-project
concurrency lock was also observed working across adapters: an antigravity turn
against a project held by a live codex chat was refused with the owning pid
named.

## Model-picker discovery follow-through (2026-10-25)

The earlier catalog-text-only boundary left a user-visible gap: successful native sign-in and a successful catalog check did not populate the chat model picker. The account dialog kept its returned text locally, and setup offered no Antigravity catalog-check action after returning from sign-in. This follow-through supersedes that presentation limitation without claiming a new vendor JSON contract or isolated account support.

The installed `agy 1.4.7` refused a models JSON-output flag but returned exact tab-separated model IDs and labels. A bounded, whole-catalog TSV decoder now supplies additive `models`, `model_labels` and `catalog_status` fields alongside unchanged `catalog_text`. Unknown formats remain inspectable and yield no guessed selectors. The shared app catalog supplies Settings and both composer model selectors; explicit setup and account checks publish through the same request-order guard. The setup screen shows discovered names and IDs without changing the selected model or treating a catalog as an authentication certificate.

See [Antigravity model discovery after sign-in](antigravity-model-catalog.md) for the observed format, failure states and verification limits. Native sign-in, permissions and archive support retain their earlier contracts. Named accounts are described in the next section.


## External approval interfaces reviewed 2026-10-26

**The installed `agy` headless adapter has no verified approval-answering channel. Antigravity does document other candidates: a separate ACP server, tool hooks, and SDK callbacks.** The older stream limitation does not establish that Antigravity has no ACP support anywhere. This is research, not a shipped approval integration.

Local evidence: installed `agy` is arm64 **1.4.7**. Seven free version/help invocations completed successfully. Advertised interfaces cover streaming prompts, Remote Control daemon management, and MCP-server configuration; no ACP/app-server or permission-reply flag was advertised. Internal hook/permission symbols are leads, not an exposed transport contract. `agy_acp_server` was not found on PATH, at the exact inspected local-bin location, or in the common package metadata inspected. The known Zed-managed `external_agents/registry/antigravity-acp` directory was also absent in a bounded path-presence check; no settings or credential contents were read. Installation elsewhere and SDK availability remain unknown. No model turn, sign-in, SDK/server installation, daemon start, or configuration change was performed.

All links below were accessed **2026-10-26**. Pages are undated unless stated.

| Interface | Official evidence | What remains unverified |
| --- | --- | --- |
| Direct CLI streaming | [Headless contract](https://antigravity.google/docs/cli/headless/) rejects `control_request`/`control_response` with exit 2. Tools lacking approval can be denied while the process exits 0. | No live permission exchange was attempted. Successful process exit is not tool-execution proof. |
| Separate ACP server | [Google Cloud gateway documentation](https://docs.cloud.google.com/gemini/enterprise/docs/ai-developer-tools/connect-enterprise-gateway), updated **2026-10-22**, names `agy_acp_server`; its gateway-support minimum 1.3.0 concerns that component. [Google’s Zed guide](https://antigravity.google/docs/ide/extensions/zed/) specifies External Agents > Add > Install from Registry > Antigravity and documents personal OAuth/Free/Pro/Ultra. The [current ACP manifest](https://raw.githubusercontent.com/agentclientprotocol/registry/main/antigravity-acp/agent.json) lists Google LLC, version **1.4.3**, six Google-CDN platform archives and declared SHA256 values. The macOS launch entry is `./agy_acp_server.par`; Windows uses `.exe`. | No archive was acquired or verified. Actual server capabilities, approval payloads, installed CLI compatibility and existing credential reuse remain unprobed. This is a separate distribution, not a discovered `agy` flag. |
| Engine hooks | [Lifecycle hooks](https://antigravity.google/docs/hooks) document CLI/App/IDE shell hooks, JSON input/output, built-in tools and `PreToolUse` permission decisions. Default handler timeout is 30s. | Installed 1.4.7 behavior, cancellation and a bounded external-UI round trip. Treating a hook as an approval bridge is a design inference. |
| Python SDK | [Policies](https://antigravity.google/docs/sdk/policies/) show an async `ask_user` handler controlling built-in `run_command`. [SDK overview](https://antigravity.google/docs/sdk/overview/) describes a separate runtime/authentication setup. | This does not establish interception of an existing CLI process or reuse of its subscription/OAuth entitlement. No SDK was imported or installed. |
| MCP / Remote Control | [MCP documentation](https://antigravity.google/docs/mcp) describes tool-server consumption; local Remote Control help describes daemon commands. | Neither observation establishes an external endpoint for answering built-in-tool approvals. |

### Conditional integration design and first RED control

Distribution lookup is now documented. A later, explicitly approved step would acquire and verify the selected artifact, then inspect its actual capabilities and approval exchange before considering an SDK runtime replacement. The [ACP v1 permission contract](https://agentclientprotocol.com/protocol/v1/tool-calls) describes `session/request_permission` and selected/cancelled responses; that generic schema does not prove Antigravity implements a usable exchange. Until qualified, keep approval answering unavailable on the current stream adapter. Never replace that gap with blanket permission skipping or silently enabled hooks.

A future adapter would bind each request to its owned process, project, conversation, tool arguments and pending request ID. Reuse the existing policy evaluation and `internal/policy/grants.go` store, not a vendor-global allow list. Preserve floors and existing matching rules. Uncovered operations emit the same live approval-card events and `providerApprovalBridge` mirror as other adapters. Only an actual human decision may add a project/session grant. If the vendor offers a once-only response, use that for the current request; keep any standing scope in Commandem's existing store. Wrong identity, unsupported operation, malformed response, disconnect, timeout or cancellation must never yield an allow response. Hook use would additionally need explicit configuration and proof within the documented timeout; SDK use needs a separate runtime/auth decision.

**First RED:** once the actual schema is available, use a fake owned server that requests permission before a private file write and refuses to continue without the matching answer. The current adapter must fail the named missing-approval-roundtrip criterion, even if its process exits 0. The replacement must emit one card, produce no side effect before approval, and execute once only after the matching human allow. Deny, stale/wrong-project reply, cancellation and timeout must leave the file absent; a healthy ordinary-chat control must still complete. A project grant must cover only operations admitted by the existing policy matcher, with floors re-evaluated. These are proposed offline controls, not executed vendor proof or implementation approval.

Research evidence: `codex-antigravity-approval-protocol-20261026` local free-help receipts, official source grid v2 and `official-distribution-refinement-r1`. Current opened metadata 1.4.3 supersedes the stale indexed 1.2.1 search snippet; no version was selected from the snippet. Broad ACP-negative wording was corrected after official sources were found; all earlier findings remain retained.

## Implemented: hooks.json-backed live approvals (2026-10-27)

The live canary establishes a hook answering surface, not the complete
"First RED" integrated round trip proposed above. A canary against the installed agy
1.4.7 binary (`antigravity-hooks-probe-20261027`,
`antigravity-hooks-canary-20261027`,
`antigravity-hooks-canary-20261027-followup-bypass`) proved the engine
hooks (`.agents/hooks.json`'s `PreToolUse` event) are a real, synchronous,
owned answering surface for explicit hook decisions. The earlier claim that
hook failure, malformed stdout or timeout establishes a native fail-closed
boundary was stronger than the retained evidence; those outcomes remain
unverified. Under
`--sandbox` a SECOND native permission layer still auto-denies a headless
shell call even after the hook answers "allow" (turn6 of the canary); under
`--dangerously-skip-permissions` the hook is the SOLE gate (turns 1-5); the
hook process inherits env vars set on the agy process, and a hook that
conditions on a marker's absence correctly no-ops for an unmarked session
(the followup-bypass fixture). This is architecturally the SAME shape
claude's own PreToolUse hook (`internal/agents/chatperm.go` +
`cmd/commandem/chathook.go`) already uses -- a short-lived
`commandem __<x>-permission-hook` subprocess dialing a Commandem-owned unix
socket. This implemented path does not use a codex/gemini-style
bidirectional RPC; the separate ACP research above remains a distinct scope.

**Design as built:**

1. **Tool mapping** (`internal/agents/antigravitytoolmap.go`,
   `MapAntigravityToolCall`): agy's native `toolCall.name`/`args` (camelCase
   protojson) maps to the SAME Bash/Edit/Write/MultiEdit/NotebookEdit
   vocabulary claude's hook speaks: `run_command` -> `Bash` (`args.
   CommandLine` -> `command`; the ONLY argument shape verified live, in the
   canary). `write_file`/`write_to_file` -> `Write`, `edit_file`/
   `replace_file_content`/`sed_file` -> `Edit`, `multi_replace_file_content` ->
   `MultiEdit`, `notebook_edit` -> `NotebookEdit`. `write_file` and `edit_file`
   (`Path` argument) were verified live on agy 1.5.1 on 2026-11-05; the older
   names were not (they do not exist there). Allowlisted read-only tools
   (`read_file`, `view_file`, `list_dir`, `grep_search`, `find_by_name`,
   `ask_question`) map to `Read` and pass without a card. Every other tool maps
   to `antigravity:<name>` and asks one call at a time (no reusable pattern or
   grant), labelled "Unrecognised" or, for `manage_task`, `schedule`,
   `send_message`, `invoke_subagent`, `define_subagent`, `manage_subagents`,
   "State-changing". Missing paths still produce edit-shaped mapped inputs. The
   Accept edits gate also checks for a concrete mapped target, so missing
   targets require a one-time decision. The installed matcher is `*`, so the
   gate, not a name list, decides; a renamed or new tool fails closed.
   `BuildAntigravityHookForward` wraps this into the EXACT wire shape
   `chatperm.go`'s `hookPayload` already decodes (`cwd`/`tool_name`/
   `tool_input`/`tool_use_id`), so the gate needs no Antigravity-specific
   parsing at all.
2. **The hook subcommand** (`cmd/commandem/antigravityhook.go`,
   `commandem __agy-permission-hook`): reads agy's PreToolUse JSON
   from stdin, checks `COMMANDEM_ANTIGRAVITY_APPROVAL_SOCK` (no-op "allow"
   when absent -- for example, a manual session using a hooks.json left from
   an earlier chat). In that case this hook supplies no shared gate: native
   permission handling depends on that session's own spawn flags. The canary
   showed that native sandboxing can still deny after a hook allow; it does
   not make an unmarked session read-only. The subcommand denies outright if
   `COMMANDEM_AGENT_RUN=1` is ALSO present (the
   existing unattended-run marker; defensive -- by construction this
   combination should never occur, since `capUnattendedModeFor` never lets
   an unattended turn reach `--dangerously-skip-permissions`), maps the
   payload, and dials the socket via `askProxy` -- the EXACT function
   claude's hook already uses. Output is agy's documented
   `{"decision":"allow"|"deny","reason":...}` shape (never `ask`/
   `force_ask`: there is no unattended human to fall back to prompting).
3. **The gate** (`internal/agents/antigravityapproval.go`,
   `antigravityApprovalGate`): a per-turn, owner-only unix socket (mirrors
   `newPermGate`'s 0700-tempdir pattern). Reuses, rather than forks, every
   existing primitive: `hookPayload`/`permDecision`/`writeDecision`
   (chatperm.go's wire types), `sharedActions`/`sharedDenied`/
   `policy.GrantsAllow`/`policy.AddGrant` (the shared grant store --
   "shared project grants" for Antigravity now mean the exact same
   `policy.toml`/grants store claude/codex/gemini/local write to),
   `MatchElevatedTool`/`MatchFloorTool`, `suggestAllowPattern`,
   `previewToolInput`/`diffForTool`, the `approvals` cross-project registry,
   and the approval-evidence ledger (`antigravity` was already a
   recognized `approvalProvider`). Only the per-request control flow is
   new, and deliberately SMALLER than `permGate.handle()`: no
   autonomy-tier bypass semantics, no floor-override arming, no elevated
   web-fetch lift -- none of those were designed for this surface. The
   `MatchFloorTool` check now denies a matched hard-floor command before any
   shared-grant lookup, without a card or override arm. A matching session
   grant cannot short-circuit that check. Explicit command denies, non-floor
   shared-grant reuse and mode handling retain their existing scope.
   `bypassPermissions` auto-allows the remainder, including outbound commands;
   this missing-target change deliberately does not change Full access.
   `acceptEdits` auto-allows an edit-shaped call only when the mapper supplies a
   concrete target string. Missing, blank, malformed or generic-fallback targets
   instead reach an explicit one-time approval card. That uncertainty bypasses
   shared-grant lookup and creation and carries an empty reusable pattern in
   both the confirm event and approval record. The card explains that the file
   target could not be resolved; a matching human reply controls this call.
   An unanswered, cancelled or mismatched reply never becomes implicit allow.
   `default` retains its existing card path for matched calls not resolved by an
   earlier deny, grant or floor decision. A decision arrives on the SAME `opts.
   approvalDecisions` channel the chat pane's control replies and the
   mobile/inbox `providerApprovalBridge` socket already feed -- so an
   Antigravity approval card answers from the desktop pane, the phone, or
   the notification center exactly like every other provider's, with zero
   new client-facing wiring.
4. **Hook installation** (`internal/agents/antigravityhooks.go`,
   `InstallAntigravityHook`/`RemoveAntigravityHook`): additively merges one
   named entry (`commandem-chat-approval`) into the git-root-resolved
   `.agents/hooks.json` (agy's own doc: "hooks load from workspace
   `.agents/hooks.json` (cwd up to `.git` root) even in headless `-p`,
   independent of folder trust" -- proven in the probe). A corrupt file is
   refused outright, never clobbered (the `.mcp.json` discipline). Every
   foreign hook entry (a plugin's, or the owner's own) survives untouched;
   re-installing an already-current entry is a true no-op (compared
   structurally, not byte-for-byte, so pretty-printing differences never
   defeat idempotence). A hooks.json CREATED by this install (not one that
   already existed) gets one `.git/info/exclude` line added, once -- a
   pre-existing file is never touched that way. `RemoveAntigravityHook`
   drops only Commandem's own key, deleting the file only once removing it
   leaves the file empty.
5. **Spawn posture** (`internal/agents/antigravityapproval.go`,
   `runAntigravityApprovalTurn`/`antigravityApprovalCommand`): reachable
   ONLY when `AntigravityApprovalEnabled(opts)` is true (interactive approvals
   enabled, not unattended, not plan mode -- the `LocalToolEnabled` shape). It installs
   the hook FIRST and fails the turn outright on an install error rather
   than falling back to an unguarded approval-active spawn. That path builds
   `--dangerously-skip-permissions` together with the hook and socket env var.
   The plain (non-approval) `antigravityAgent.Command` path is unchanged:
   Plan, unwatched and unattended turns retain native mode handling. An
   explicitly selected unwatched Full access turn still uses native bypass;
   it does not acquire the shared gate. The resume-per-turn stdout-streaming loop
   itself (`runResumePerTurnCmd`) was extracted, unchanged in behavior,
   from `runAgentTurnPreflighted` so the approval path reuses the EXACT
   same session-id tracking, error classification, and diagnostic-stderr
   notice the plain path already had, rather than forking a second copy.
6. **App** (`menubar/Sources/CommandemMenuBar/CommandemChat.swift`): the
   `COMMANDEM_CHAT_APPROVE=1` env var (which arms `InteractiveApproval`
   Go-side) now includes `agent == "antigravity"` alongside claude/codex/
   gemini/local. Because the wire protocol is the UNCHANGED shared
   `ChatEvent` "confirm"/"confirm_resolved" shape, the GENERIC approval
   card UI, the Permissions menu's "approvals" capability gate
   (`state.supports("approvals", ...)`), and `providerApprovalBridge`'s
   mobile/inbox mirroring all pick this up with NO further Swift change --
   confirming the "reuse the generic approval card UI" design goal. The
   only Swift edits are: that one env-var line, `ProviderPermissionDisclosure
   .swift`'s static antigravity copy (updated to describe the hook-backed
   posture instead of "cannot return approval prompts"), and
   `ChatPrefs.swift`'s `providerDescription` strings for the composer's
   mode picker.

**Limits, recorded rather than hidden:**

- **Historical missing-target auto-allow (2026-10-28):** the initial socket
  review admitted `{}` arguments for `write_to_file`, `replace_file_content`,
  `multi_replace_file_content`, `sed_file` and `notebook_edit` as allow in Accept
  edits with zero cards. The mapper kept edit-shaped names despite empty
  targets. The separate missing-target change now asks about uncertain mapped
  edits once and skips both shared-grant reuse and creation for that call;
  concrete mapped edits keep their prior automatic approval. A concrete mapped
  string is confidence in this adapter's mapping, not proof of file existence,
  path confinement or the vendor argument schema. Only `run_command`'s argument
  shape has recorded live canary evidence; whether native agy emits these
  missing-target payloads remains unknown.
- **Historical grant-before-floor allow; now fixed (2026-10-28):** the initial
  local socket review showed native `ssh review.invalid` denied without a grant
  but allowed with reason `Matching shared permission` and zero cards after a
  matching same-conversation session grant was created in private state. The
  fix moves the hard-floor check before shared-grant lookup in
  `antigravityapproval.go`. The previously failing grant case now meets its
  denial criterion; ordinary grants and explicit denies keep opposing controls.
  This does not establish that the Antigravity UI creates such a floor grant.
- **Evidence chronology:** the initial pinned-source overlay review produced
  six assertion failures and three healthy opposing controls: a valid file edit
  auto-allowed; an ordinary shell call showed one card and honored human deny;
  an ungranted floor command denied without a card. Those original results stay
  recorded at the local orchestration directory's
  `evidence/codex-agent-catalog-20261028/agy-review-controls/`
  (`FINDINGS.md`, `INDEPENDENT_VERDICT.json` and adjacent raw run receipts).
  The first follow-up at
  `evidence/codex-agy-approval-fixes-20261028/floor/` changed only the floor-grant
  case to pass, leaving five missing-target failures and four passes. The
  second follow-up is recorded separately at
  `evidence/codex-agy-approval-fixes-20261028/targets/`.
  The unchanged original nine controls now all pass: all six original failing
  cases are corrected and the three healthy controls remain healthy. The five
  original missing-target controls observe a card and denial on approval
  timeout; they do not alone prove an explicit human-answer round trip.
  Separately, the unchanged three-role target sample moves from two named
  failures and one concrete-edit healthy pass to all three passing. Its broader
  table passes all 87 test identities, including 77 leaf cases: explicit human
  Allow and Deny are consumed for the matching request, an uncertain request
  carries no reusable pattern or newly saved scoped grant, and concrete edits
  and Full access retain their opposing behavior. These controls send payloads
  through local gates; they do not prove live provider behavior or tool
  execution. Private fixture I/O is separate from provider tool side effects.
- No override-arming mechanism exists for Antigravity approvals. A matched
  floor command denies before grants; other outbound operations such
  as git push, `gh` and curl/wget follow the selected mode. Full access
  auto-allows those non-floor calls. The hook matches six named shell/file
  tools, not every tool or network operation; string-based command matching is
  not an OS or network sandbox. Shared command denies and supported mapped
  grants do not establish generic file-deny or complete tool-policy parity.
- `sharedActions` currently derives reusable file actions for `Write` and `Edit`,
  not `MultiEdit` or `NotebookEdit`. The latter mapped names can retain their
  concrete-edit Accept edits behavior, but this fix does not add shared grant
  parity or generic file-deny enforcement for them.
- **One-time metadata is not universal UI parity:** an uncertain Accept edits
  request has an empty reusable pattern, so chat, Approvals inbox and
  Notifications suppress their standing-scope choices. Home's existing
  `MissionApprovalRow` instead derives a tool-name fallback when the pattern is
  empty and can still offer Always; `HomeCommandCenter` writes that policy
  independently. The gate itself still does not reuse or create a grant for
  this uncertain call. Home fallback behavior remains a separate UI limitation,
  not fixed by this Go-only change; do not claim one-time-only controls across
  every approval surface.
- Static workspace scoping: the hook installs at the git root of the
  chat's working dir. A linked git worktree (whose `.git` is a file, not a
  directory) is skipped for the `.git/info/exclude` convenience (best
  effort; the hook itself still installs and works).
- `.agents/hooks.json` is shared with whatever OTHER tooling a project
  already uses it for (a plugin, a lint hook); those other entries keep
  firing unchanged, and a second tool's hook could in principle still slow
  or (if it itself misbehaves) block a turn -- Commandem only owns its one
  named entry, not the file's overall health.
- The original implementation ran no real `agy` model turn. The 2026-11-05
  sections below record the first live evidence; it covers agy 1.5.1 only.

## Live test and fail-closed gate (2026-11-05, agy 1.5.1)

The behavior description in this dated record describes the implementation
then. Its blanket Full-access wording does not establish an exception to the
2026-11-15 owner rule in the current summary: permissive mode alone does not
skip resolved owner or repository Ask. The bounded current-source search found
no separate explicit Skip Ask setting, and no new setting is introduced. The
live samples below did not exercise that policy question. Cross-executor
qualification and requests outside the watched bridge remain separate limits.

Trigger: a live test found default-mode `write_file` created a file without
an approval card. The old six-name matcher included the still-current
`run_command` and five older file-tool spellings; it missed `write_file` and
`edit_file`. Fix: match `*`, map real names, and ask for unknown/state-changing
calls in Default. Accept edits auto-approves resolved mapped edits only inside
the workspace. Full access auto-approves ordinary non-floor calls, including
unknown tools. In every hooked mode, protected gate controls and unclassifiable
shell execution require a one-call card without grants; recognized floor
commands deny first. Plan, unwatched and unattended turns retain native
permissions rather than this hook. Denied calls surface a redacted notice.

Live proof after the fix (5 real agy turns, cheapest model, throwaway repos,
temp support dir; redacted transcripts in the lane evidence `agyfix-live/`):
default-mode `write_file` showed a card and a deny left no file; an allow wrote
the file; a project registered through a symlinked path got a normal card
(previously "workspace mismatch"); `schedule` showed a "State-changing" card.
Subagents: in one sample, `invoke_subagent` asked, and the subagent's own
`write_file`, `send_message` and `run_command` calls each reached the hook and
were gated, so a subagent did not provide a way around the gate (one sample, not
a proof for every subagent mode).

Other 1.5.1 facts recorded: `agy acp` ("Start the Agent Client Protocol stdio
server") now exists in `--help`; Commandem does not use it and it is untested
here, and the 1.4.7 note that no ACP flag was advertised is out of date. Plan is
inert in headless mode (above). Print mode cannot answer approval prompts, so
unattended runs cannot execute `run_command` under acceptEdits.

Autopilot now tells non-Claude workers with a configured shell verifier that
the harness runs it after their completion signal; they must not invoke that
verifier themselves. This is a scheduling hint, not a new permission or an
anti-subversion mechanism. Claude's measured Arm E prompt stays unchanged.
Foreground unmet-goal backstops now exit non-zero (budget 3, turn cap 4,
turn cap after rejected verification 5, blocked 6, observed stop 130), while
declared completion stays 0. Receipt reason strings and JSON shapes stay
unchanged. These changes are checked with fake owned adapters; they are not
a new live Antigravity measurement. See the [CLI exit-code table](cli-reference.md#autopilot-exit-codes).

### Inside-workspace automatic edits (independent review follow-up)

The workspace metadata comparison does not confine a file tool target. Watched
Accept edits now uses the shared policy path resolver on the actual target:
literal components are resolved in filesystem order, following a symlink before
a subsequent `..`, without cleaning the original target first. Only
a resolved inside-workspace edit auto-allows; missing, outside or unresolvable
targets require a one-call decision and cannot reuse or save a grant. Local
socket tests, not a new live vendor turn, verify these cases.

### Antigravity shell floor scope (independent review follow-up)

The watched gate checks normalized command names before shared grants: simple
separators/pipelines, absolute executables, assignments/env and common wrappers,
and one sh/bash/zsh -c layer. Leading file-descriptor redirections are separated
from the executable, and output destinations (`>`, `>>`, `>|`, `&>`) remain
attached to the writer, including outer shell redirections. The narrow
`cd dir && git status`, `command -v git`, and `git -C . status` read shapes
classify normally; cwd-changing writer sequences still ask once.
Dynamic expansions, embedded interpreter code,
nested shell strings and unsupported syntax require one call's approval even
in Full access, without grant reuse or persistence. Recognized hard-floor
names deny outright. This is best effort by name, not an OS security boundary;
scripts, aliases, executable replacement and other indirect behavior are not
comprehensively classified. Earlier Full-access blanket descriptions are
subject to this conservative unclassifiable-execution exception.

### Protected Antigravity controls (independent review follow-up)

Explicit edits to the resolved `.agents/hooks.json` (including ancestor removal)
and the running Commandem executable always require a one-call decision in all
hooked modes, including Full access; shared grants cannot cover or be saved for
those calls. Literal path components are resolved in filesystem order, so a link is followed
before `..`; existing object aliases use file identity, with conservative
case-insensitive comparison for missing objects on macOS.
Recognized shell writes/redirections to these targets and explicit changes to
the approval-socket/unattended/binary environment controls are treated likewise;
so are explicit target keys in otherwise unknown tools. A bare agy child launch
asks instead of auto-approving. A human can still approve a destructive control
change for that one call: no immutable OS sandbox is claimed.

Remaining gaps: arbitrary scripts, executable behavior, hidden tool schemas,
filesystem replacement races and foreign hooks that rewrite arguments are
not comprehensively mediated. Whether agy reloads a changed hook file during a
turn or subagent launch remains unverified; there was no new live-provider turn.
The native response to hook-executable failure or malformed stdout also remains
unverified. These checks reduce known admission gaps, not prove confinement.

## Named accounts (2026-11-15)

Earlier text here, and `account --agent antigravity`, refused named profiles
because they "would share its keyring". That refusal is replaced by an
honest, narrower contract:

- Mechanism: a named profile launches agy with `HOME` replaced by its managed
  home, `<support>/agent-accounts/antigravity/<name>` (mode 0700). agy has no
  config-dir flag or variable (`XDG_CONFIG_HOME` has no effect); it keeps its
  state under `$HOME/.gemini/{antigravity-cli,config}`. The default account
  passes no override and behaves as before.
- Observed (agy 1.5.9): with another `HOME`, agy created a complete separate
  state tree and `agy models` reported "Please sign in to view available
  models" while the real account stayed signed in.
- Not verified: whether a sign-in under a replaced `HOME` writes to a shared
  keychain entry. agy stores its token keyring-first with a file fallback, and
  macOS keychain access is per user, not per `HOME`. Credential separation is
  unverified until a real second account is tried; `account add` says so.
- Overlay: because replacing `HOME` also moves what agy's child tools read,
  `add` (and each chat, model and login launch) links `.gitconfig`, `.ssh`,
  `.config/gh` and `.config/git` from the real home into the managed home, when
  they exist. Symlinks only, never copies; an existing non-symlink in the
  managed home is never followed or overwritten; a managed home that is a
  symlink or not owned by the user is refused. Not overlaid: every other path
  under the real home.
- `login <name>` only opens agy's own sign-in in Terminal with that `HOME`;
  Commandem never completes or automates it. `logout` returns a named
  "interactive" message. `status` was "not available" when this was written;
  see the 2026-12-03 update below.
- Capabilities: the matrix grades NamedProfiles Unknown for antigravity, and no
  data-use posture is asserted.

## Update (2026-12-03)

Recorded from the Mission's roadmap comments and the landed commits; the
sections above are left as written.

- `commandem account --agent antigravity status [name]` shipped in `8b4de6130`.
  It runs the read-only `agy models` probe under the profile's home (no model
  turn) and reports `signed_in` true or false, or exits 1 when it cannot tell.
  `logout` stays interactive.
- `COMMANDEM_HOME` is exported to named-account `agy` children (`e137d7da2`),
  so their `commandem` verbs see the owner's registry.
- Live canary of 2026-11-30 (owner-run, six calls, isolated support dir):
  C2 account isolation PASS (fresh profile `signed_in: false` while the default
  stayed `signed_in: true`, distinct `login.keychain-db` files, no model calls);
  C3 chat and resume PASS; C1 sandbox INCONCLUSIVE (the escape write was
  stopped by agy's headless permission auto-deny, not by the OS sandbox); C4
  not run. Two real accounts signed in side by side are still untried, so
  KI-016 stays open with that narrower scope.
- Because C1 could not show an OS wall, Antigravity workers (Squadrons, runner,
  standalone autopilot) are confined by the Commandem seatbelt (`a9139195b`).
- Not updated here: the capability matrix grades and the `agy 1.2.3` pin in
  `internal/agentcapabilities/matrix.go` still describe the 2026-10-12
  headless transport. The hooks-backed approvals above postdate that freeze and
  the matrix has not been re-graded for them, so the matrix is left as it is
  until its owner re-grades it.
