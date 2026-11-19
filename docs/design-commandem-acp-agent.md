# Commandem as an ACP agent (Mission 1138)

Trigger: owner decision 2026-11-18. Editors that speak the Agent Client
Protocol (Zed, JetBrains, others listed at zed.dev/acp) should be able to
use Commandem as their agent. Commandem already is an ACP CLIENT
(`internal/acpagent`, `acp:<name>` engine, `docs/acp-agents.md`); this is
the opposite direction. Nothing here changes the client side.

Shape: `commandem acp serve` speaks ACP over stdio (newline-delimited
JSON-RPC 2.0) with the editor as client. It is a thin bridge. All business
logic stays in the existing chat engine: the bridge starts a Commandem chat
(`commandem chat <project> --agent <engine> --approve`, JSONL on stdio) and
translates between the two vocabularies. Guardrails, gate, receipts, shared
grants and directives are therefore the chat's, not re-implemented.
The bridge needs no edit to reserved files.

## Session mapping

- `session/new {cwd}` resolves `cwd` to a registered project (longest
  registered working_dir that is a prefix of cwd; a workbench resolves to
  its own project). No match: the request fails with a clear error naming
  `commandem add`. Commandem never auto-registers a folder.
- One ACP session = one Commandem chat process on that project, with the
  owner's configured default agent and account for the project (Claude,
  Codex, ...), exactly as `commandem chat` picks them. The editor cannot
  choose the agent or account, and cannot raise the autonomy tier.
- `sessionId` is Commandem-minted (`cmd-<random>`); it is not the provider's
  session id. `session/load` is NOT advertised in the first slice
  (`loadSession: false`). Later: map to the chat's own resume id, since
  Claude and Codex chats resume by provider id.
- MCP servers offered in `session/new` are ignored and disclosed as such
  (Commandem's own MCP config governs the underlying agent).

## Methods

| Method | Slice 1 | Notes |
|---|---|---|
| `initialize` | yes | version 1; capabilities `loadSession:false`, `promptCapabilities` text only; `agentInfo` Commandem |
| `session/new` | yes | resolves project, spawns the chat, sends the posture disclosure |
| `session/prompt` | yes | text blocks forwarded as one user turn; streams `session/update`; ends with `stopReason` |
| `session/cancel` | yes | writes `{"interrupt":true}` to the chat; the pending prompt returns `stopReason: "cancelled"` |
| `session/request_permission` (agent to client) | yes | see below |
| `session/load` | later | needs resume-id mapping |
| `session/set_mode` | later | maps to Commandem modes; never lifts a floor |
| `fs/*`, `terminal/*` (agent to client) | declined | see below |
| image/audio/resource content | later | refused with a notice, not dropped silently |

Update mapping from chat events: `delta` and assistant `message` to
`agent_message_chunk`; `thinking` to `agent_thought_chunk`; `tool` to
`tool_call`; `tool_result` to `tool_call_update`; `notice` to an
`agent_message_chunk` prefixed `Commandem: `; `result` ends the turn;
`error` fails the prompt.

## Permissions

The chat engine decides first and only emits a `confirm` event for a call it
would actually ask a human about. Ordinary commands under Full auto, shared
grants and Guarded reversible actions never reach the editor. A `confirm`
then becomes `session/request_permission` with `allow_once` and `reject_once`
options (no `allow_always` in slice 1: persistent grants are written by the
owner in Commandem, not by an editor click).

Ordering, strictest first:

1. Owner deny always wins. Before asking the editor, the bridge re-tests the
   call against the effective policy (`internal/policy`, global plus
   project). A deny verdict answers the chat `deny` immediately with no
   editor prompt and a visible `tool_call_update` saying why. This duplicates
   the engine's own check on purpose: the editor UI must never be the path
   by which a denied action is offered.
2. Otherwise ask the editor. Selected allow means `allow`; reject, cancel, a
   closed session or a transport error all mean `deny`.
3. No editor reply is never an allow. The chat's own approval timeout still
   applies behind it.

The hard floor is not liftable from the editor.

## Files and terminals

The editor's `fs/read_text_file`, `fs/write_text_file` and `terminal/*`
are not used: the underlying agent already reads, edits and runs commands in
the project under Commandem's confinement, receipts and policy. Routing them
through the editor would bypass those. `initialize` therefore ignores the
client's fs and terminal capabilities. Consequence, disclosed: unsaved editor
buffers are invisible to the agent. A later opt-in could use `fs/read_text_file`
for read-only access to open buffers.

## Disclosure at session start

The first update of every session is one line, from the same source as the
chat posture line: `Commandem: <project> on <engine> (<account>), <mode and
autonomy>. Owner deny rules always apply; receipts are kept.` It never
contains secrets or tokens. If the posture is Full auto it says so.

## Security

- stdio only. The server opens no listener and dials nothing; the only child
  is `commandem chat`.
- Messages carry no secrets: tool inputs are the chat's already-capped
  previews; environment and credentials are never echoed.
- `acp serve` changes spend and dispatch, so it is refused inside an
  unattended run or a plugin (`COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN`).
  The child chat inherits the interactive posture (`--approve`) only because
  a live editor is the approver; with no reply path it denies.
- stdout carries only protocol frames; diagnostics go to stderr.
- The editor is untrusted for authority: it can ask, never grant beyond
  one-time allow of a call the chat already deemed askable.

## Verb

`commandem acp serve [--dry-run] [--agent A] [--cwd DIR] [--json]` is
dispatch-shaped: it acts on invocation. `--dry-run` resolves `--cwd`
(default: process cwd) and prints the session plan (project, working dir,
engine, mode, chat argv) without starting anything.

## Owner decisions (2026-11-18) and how they are built

Standing rules applied to every prompt: an "always" option is offered and
saved as a preference; an answered question is never asked again; no
restriction is added beyond the owner's own rules.

1. **Agent and account.** The project's default, and the editor may
   override per session through `session/new` `_meta.commandem.agent` and
   `.account`. The override is accepted only for an agent Commandem knows
   and an account profile that exists for it (`agentaccount.Resolve`);
   anything else fails `session/new` with the reason. Usage warnings and
   account limits still apply because the chat child enforces them.
   Gap: Commandem has no per-project allow-list of agents, so "the project
   allows" currently means "registered on this machine".
2. **Autonomy.** Inherited: the chat child gets no autonomy flag, so the
   editor session has the same posture as the owner's chats (today Full
   auto). Nothing is added or forced.
3. **Always allow.** The permission prompt offers Allow once, and, when the
   chat supplies a pattern, Always allow for this session, this project or
   everywhere, plus Reject. The choice is passed to the chat as
   `scope` and `pattern`; the chat gate saves it. Owner deny always wins:
   the bridge refuses a denied call before asking, and the gate refuses to
   save over an explicit deny. Gap: for a hard-floor action the gate today
   accepts only session scope (disclosed as a lifted hard guardrail) and
   answers project or global with "persistent approval unavailable". Saving
   hard-floor always-allow at project or global scope needs a gate change
   (`internal/agents/sharedpermissions.go`), which is not in this slice.
4. **Unregistered folder.** `session/new` succeeds; the editor is then asked
   (a permission request) to Register this folder, Always register new
   folders, or Not now. Always saves `auto_register_folders`; a Not now is
   saved per folder and never asked again. Registration runs
   `commandem add <path> --yes`, then the chat starts. The first prompt
   waits for setup. `commandem acp prefs --auto-register=true|false
   --forget-declined` changes the saved answers (Settings can call it).
5. **Editor buffers.** The client's `fs.readTextFile` capability is used
   read-only: a file the editor attaches to a prompt (`resource_link`) is
   read with `fs/read_text_file`, so unsaved changes are seen, and an
   embedded `resource` is passed through. The content is inlined into the
   user turn. Off switch: `commandem acp prefs --editor-buffers=false`.
   Limit: the agent cannot pull arbitrary open buffers on its own mid-turn;
   that needs a tool bridge (MCP) and is later work. Terminals are still
   not used.
6. **Registry listing.** Approved for later only: after the beta is public
   and a real Zed session is tested end to end. Nothing is submitted now.

The preferences live in `acp_serve.json` (support dir, schema-versioned,
atomic writes, a corrupt file is quarantined) and not in `settings.toml`,
to keep the frozen preferences wire contract untouched. Moving them into
`commandem prefs` keys is a follow-up if Settings should own them.

## Slice status

Built and tested against a fake chat: handshake, session/new (with
override and registration offer), prompt streaming, cancel, permission
forwarding with scoped always-allow, owner-deny precheck, editor buffers.
Not done: `session/load`, the hard-floor project/global save above, a
mid-turn buffer tool, a real Zed or provider session.
