# Local history readers for saved Grok and Copilot sessions

Status: both readers are built (Grok first, then Copilot); this note covers both.
Owner decision (2026-11-22): show a saved Grok or Copilot conversation from the
agent's own local files when the tab opens. Never start the agent to get it.

## Why

A saved Grok or Copilot tab used to show nothing until the first message, because
the only way to get history was to start the agent and send `session/load`
(`loadACPChatHistory`). The chat engine already reads local files for Gemini and
Antigravity before it sends `ready`; these two agents join that path.

## Privacy of this investigation

Read-only inspection of the owner's own Grok and Copilot folders, limited to file
names, record shapes, field names and closed-set values (record types, roles,
phases). No message text, tool output or session content was copied into the repo
or into any report. Test fixtures are synthetic and written in the real shape
under a private HOME.

## Grok

Root: the account's Grok home, which is `GROK_HOME` when set, else `~/.grok`.
Commandem passes it to chats as `ChatOpts.AgentHome` (a named account has its own
root). Sessions live at:

    <root>/sessions/<percent-encoded working directory>/<session id>/

The directory name is the whole absolute path percent-encoded (`/` becomes `%2F`).
The reader matches the encoded working directory first and then scans the other
working-directory folders, because a session can be resumed from another folder.
The session id must match a plain identifier pattern before it is joined to a path.

Files used (names as found):

- `summary.json`: `info{id,cwd}`, `created_at`, `updated_at`, `last_active_at`,
  `num_chat_messages`, `chat_format_version` (an integer; 1 on every one of the 29
  sessions inspected), `generated_title`.
- `chat_history.jsonl`: the transcript, one JSON object per line, discriminated by
  `type`:
  - `user`: `content` is a list of `{type:"text", text}` blocks. Three kinds:
    a real prompt (has `prompt_index`; the text is wrapped in a `<user_query>`
    element), an injected reminder (has `synthetic_reason`, text starts with a
    `<system-reminder>` element), and an injected session block (no
    `prompt_index`, text starts with a `<user_info>` element).
  - `assistant`: `content` is a plain string (empty when the step only made tool
    calls), plus `model_id`, `reasoning_effort`, optional `tool_calls`.
  - `reasoning`: `encrypted_content`, `summary`, `status`. Encrypted; not readable.
  - `system`: the system prompt.
  - `tool_result`: `tool_call_id`, `content` string.
- `rewind_points.jsonl`: `prompt_index`, `created_at`, snapshot maps. Gives the
  time of a prompt.
- Not used: `events.jsonl` and `updates.jsonl` (turn telemetry and the ACP update
  stream, much larger and not needed), `session_search.sqlite` (an index; reading
  it would need SQLite, and the files above are enough).

Reader rules:

- Show a `user` record only when it has `prompt_index` and no `synthetic_reason`;
  unwrap `<user_query>`. Show an `assistant` record only when its content is not
  empty. Skip `reasoning`, `system` and `tool_result`.
- Refuse a session whose `summary.json` is missing or has a `chat_format_version`
  other than 1: the caller shows the plain note instead of guessing.
- Messages carry no time of their own. A user message takes the `created_at` of
  its `prompt_index` from `rewind_points.jsonl` when there is one; every other
  message takes the time of the message before it, and the first falls back to the
  session `created_at`. Assistant times are therefore approximate (the time of the
  prompt they answer), and the reader says nothing more precise than that.
- Bounds: the same tail cap as the Antigravity reader (16 MiB, partial first line
  dropped, `Truncated` set), a per-line cap, and the shared display caps applied by
  `historicalDisplayEvent`.

## Copilot

Root: `COPILOT_HOME` when set, else `~/.copilot`. Commandem does not give Copilot
per-account homes (ACP presets have no account concept), so there is no account
argument. Sessions live at:

    <root>/session-state/<session id>/events.jsonl      (the event log)
    <root>/session-state/<session id>/workspace.yaml    (id, cwd, name, created_at, updated_at)

Only 7 of 33 session folders had an `events.jsonl`. The other 26 (all started by
Commandem) have a `workspace.yaml`, no event log and no turns in `session-store.db`:
sessions Copilot created and never ran a turn in. The reader treats a folder with a
`workspace.yaml` and no `events.jsonl` as an empty history (no error), and the tab
shows nothing for it, with no notice, because there are no earlier messages. A folder
with neither file is not a session (not found).

`events.jsonl` is JSON lines. Every line is an envelope
`{id, parentId, timestamp, type, data}` with an RFC 3339 UTC timestamp. Types seen
(counts across 7 sessions): `user.message`, `assistant.message`,
`assistant.turn_start`, `assistant.turn_end`, `tool.execution_start`,
`tool.execution_complete`, `permission.requested`, `permission.completed`,
`session.start`, `session.resume`, `session.shutdown`, `session.model_change`,
`session.usage_record`, `session.usage_checkpoint`, `system.message`,
`instruction.update`, `abort`, and `model.*` records.

- `session.start.data` has the keys `sessionId`, `version`, `producer`,
  `copilotVersion` (1.0.109 and 1.0.114 seen), `startTime`, `contextTier`, `context`,
  `remoteSteerable`, `alreadyInUse` and (on most) `providerRouting`. `version` is the
  JSON NUMBER 1 on every real session. (An earlier draft of this note said the string
  "1": the survey script had formatted every value with `str()`, hiding the type. The
  reader and its fixtures followed the note and refused every real session until the
  real record was checked by type. Lesson: survey values by JSON type, never by
  printing them.)
- `user.message.data`: `content` (the text the user typed), `transformedContent`
  (the text with injected context; never shown), `messageId`, `interactionId`.
- `assistant.message.data`: `content`, `phase` (`commentary`, `final_answer`, or
  absent), `toolRequests`, `messageId`. About half have empty `content` (tool
  requests only).

Reader rules:

- Show `user.message` using `content` and `assistant.message`, each only when
  `content` is not empty, in file order, with the event's own timestamp. Ignore every
  other type, so an unknown future event type changes nothing.
- Version rule. When the whole file fits the tail cap, refuse a log whose
  `session.start` is missing or whose `data.version` is anything but the JSON number
  1 (the string "1", 1.0, 2, true and a missing field are all refused), or where any
  `session.start` says otherwise. When the cap cut the file (so the first
  `session.start` may be gone), accept the tail unless a `session.start` inside it
  shows a different version.
- Same tail cap and display caps as Grok. A half-written last line (Copilot appends
  while running) is ignored.
- Not used: `session-store.db` (SQLite; the event log has the same turns).

## Wiring

The chat engine emits history before `ready` (`ChatViaAgent` in `agentproxy.go`).
For `grok` and `acp:copilot` that step used to start the agent and send
`session/load`. It now reads the local files instead:

- reader returns messages: emit them as historical `message` events, then `session`
  and `ready`; the agent is not started;
- reader returns an empty history (a Copilot session that never ran a turn): emit the
  `session` event and `ready` and nothing else, no notice;
- reader says "not found", "unsupported version" or fails: emit one plain notice
  ("Earlier messages appear after you send a message."), still do not start the
  agent. The first real turn resumes the session as before, and its own
  `session/load` replays nothing to the screen;
- every other `acp:*` agent keeps the existing start-the-agent preload, since it has
  no local reader.

The `sessions --agent grok|copilot --view --session <id> [--json]` verb exposes the
same reader with the same line shape as Gemini and Antigravity (`role`, `text`,
`ts`), additive only.

## Not done

- The Swift paged startup reader (`ChatStartupHistory`, `codex` and `claude` only)
  is untouched; Gemini and Antigravity do not use it either.
- No reader for other ACP agents (OpenCode, Cursor, Kiro, custom). Each needs its
  own investigation.
- The formats belong to the vendors and can change. Version gates and the plain
  note are the safety net; a new `chat_format_version` or Copilot `version` needs a
  new look before it is accepted.
