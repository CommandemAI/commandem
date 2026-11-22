# Commandem-kept fallback copy of chat history

Status: built. Mission m-1a3cd423. Owner decision (2026-11-22): no chat tab opens
empty just because an agent's own session files cannot be read. The local readers
(see `docs/design-acp-history-readers.md`) stay the main path; this copy is the
fallback.

## What is saved, and what is not

- Saved: the owner's sent text and the agent's final reply text, per saved session.
- Not saved: tool calls and output, reasoning, attachments, notices, and anything
  from a turn that failed or was cancelled before a result. A turn that finished
  with no reply text saves only the owner's message.
- One message is cut at 64 KiB (a short marker is appended).

## Where, and how

    <support>/chat_copy/<agent>/<session-id>.jsonl      folders 0700, files 0600

`<agent>` is the agent's `Name()` with `:` written as `-` (`acp:copilot` is stored
in `acp-copilot`); a plain name starting `acp-` or `api-` is refused so the mapping
stays one to one. Agent and session id must be plain identifiers; anything else
writes and reads nothing.

Schema 1, additive: line 1 is a header `{"schema":1,"agent":...,"session":...}`;
every other line is `{"role":"user"|"assistant","text":...,"ts":RFC3339}`. Unknown
extra fields and unknown roles are ignored on read.

- Appends use `store.AppendLine`. At most 500 messages or 2 MB per session: past
  either, the oldest messages are dropped by rewriting the newest tail with
  `store.WriteAtomic`.
- A file that does not parse (or whose header names another session) is renamed to
  `<name>.corrupt` and read as empty; a later write starts a fresh file. A file
  stamped with a newer schema reads as empty and is never written (byte-identical).
- A write error is dropped; it can never fail or slow the chat.

## When nothing is written

No copy is written for: a private tab (`Incognito`), any privacy mode other than
`standard` (`ChatPrivacy(opts)` is incognito, strict or unknown), a turn the
privacy gate held (nothing runs, so nothing completes), a turn the gate admitted
with a sensitive-content label, a turn under a project privacy override
(`PrivacyAuthorization` set), an empty session id, a failed or cancelled turn, or a
skip-list agent.

## Skip list (one place)

`skipAgents` in `internal/chatcopy/chatcopy.go`: `claude`, `codex`, `gemini`,
`antigravity`, `local`. Those have mature readers or their own record. Grok,
`acp:copilot`, every other `acp:*`, Muse, goose and any new agent get a copy,
because a vendor format change is exactly when a reader gives up. To widen the
copy to another agent, delete its entry from that map.

## When it is read

Only before `ready`, in the chat engine's history step, and marked on each
historical `message` with `"history_source":"commandem_copy"`:

- Grok or the Copilot preset whose reader failed (the "Earlier messages appear
  after you send a message." case): a copy with messages is shown instead of that
  notice; with no copy the notice stays exactly as before. A reader that worked
  (including an empty Copilot session that never ran) never reads the copy.
- An agent with no reader (other `acp:*`, Muse, goose, new agents): the copy is
  looked up first; if it has messages they are shown and the agent is not started
  just for history. With no copy, behavior is unchanged (ACP and Muse keep their
  start-the-agent preload; others show nothing).
- Never read for a skip-list agent, a private tab or a non-standard privacy mode.

## Forgetting a copy

`commandem sessions --forget-copy --agent grok|copilot|muse|acp:<name>
(--session ID | --all) [--yes] [--json]` deletes one session's copy (and any
`.corrupt` sibling) or every copy for that agent. Copies are keyed by agent and
session id, not project, so no project pattern is taken. It prompts unless `--yes`,
is refused in an unattended run, and never touches the agent's own history. It is
not wired to closing a tab: closing a tab does not delete the agent's own history
either, so the copy stays.

## Privacy

The copy is private local state under the support directory, like other state. It
is never sent anywhere. The diagnostics export (`metrics --export`) reads only
explicit interaction journal files, so it cannot include the copy (a test seeds a
canary and checks). `backup` archives support state, so a backup includes the copy
like other support state.
