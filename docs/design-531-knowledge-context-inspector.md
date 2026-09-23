# Mission 531 design: Knowledge & Context inspector, first slice

Status: first-slice specification (fable, 2026-09-22); Codex implementation
pending. Parent contract: `docs/design-527-causal-analysis-workspaces.md`
(the available / considered / delivered / referenced states are defined
there and not restated). Mission numbers as of 2026-09-22.

## Where the boundary actually is

Commandem assembles a model request at a small number of seams, and the
manifest must be captured there or it is a guess:

- `agents.claudeArgs` + `withStreamJSON` (`internal/agents/agents.go:569`,
  `:640`): the task string is the final positional; the cross-project
  memory seed (`buildMemorySeed`, `cmd/commandem/memory.go:256`) is
  prepended as "--- REFERENCE: lessons ..." when `--seed` is on.
- `agents.RunTurn` (claude, `:773`) and `agents.UnattendedTurn` (codex /
  gemini / antigravity / local, `agentautopilot.go:39`): the per-turn entry
  for unattended runs.
- `ChatViaAgent` (`agentproxy.go:168`) and the claude chat proxy (`chat.go`):
  interactive turns; the operator `steer` note and a2a envelopes are
  injected here on the next turn.
- The standing context claude loads itself: the project `CLAUDE.md` managed
  block (`brief.ComposeForProject`), `.claude/agents/*.md`, skills, and
  `.mcp.json` servers (`parseAgentRun` already records observed MCP server
  names per session, mission 491).
- Retrieval Commandem performs: `memory.Search` (term overlap or embeddings),
  `coderag` for `commandem context`, `suggest` retrieval.

What Commandem cannot see: what the provider's own client adds (claude's
system prompt, compaction summaries, its file reads). Those are
`considered`/`delivered` UNKNOWN and the manifest says so; it never infers
them.

## Decisions (closing the parent doc's editable items)

1. **Identity + hash by default; content only where it is already ours.**
   A manifest entry stores source kind, canonical identity, revision hash,
   byte and estimated token counts, and a secure open reference. Content is
   retained ONLY for text Commandem itself rendered into the request and
   that is small and already user-owned: the memory seed (cap 3 lessons),
   the steer/a2a note, the task text (clipped to 16 KB with the full text
   referenced by transcript seq). File contents, tool outputs, and
   transcripts are referenced (path + hash + byte range), never copied.
   This means no new copy of private source appears anywhere, which is the
   whole retention question.
2. **Retention:** one manifest per model turn, stored as
   `<support>/context_manifests/<run_or_session_id>/<turn_seq>.json`, 0600,
   each capped at 64 KB (over-cap entries are truncated to identity+hash
   with `truncated: true`), the directory pruned by the same run-store
   reconciler that already ages receipts. No encryption in v1: the honest
   remainder CLAUDE.md already states applies (a process that reads the
   support dir runs as you); the manifest holds nothing a transcript on the
   same disk does not.
3. **Secrets:** every retained text passes `internal/secrets` redaction
   before write, and the entry records `redacted: true` when anything was
   masked. Preflight fixture: a seed containing an `ANTHROPIC_API_KEY=`
   string must land masked.
4. **Capture is best-effort and never blocks a turn.** A manifest write
   failure is logged and recorded as a `limits[]` entry on the next
   Replay read, not surfaced to the agent.

## Manifest contract (v1)

```
{
  "schema_version": 1,
  "captured_at": "...",
  "run_id": "..." | null, "session_id": "...", "turn_seq": 3,
  "agent": "claude|codex|gemini|antigravity|local", "model": "...", "effort": "...",
  "request_bytes": 18422, "token_estimate": 4600,
  "entries": [
    {
      "id": "ctx:<hash8>",
      "state": "delivered|considered|available|referenced",
      "kind": "task|memory_seed|directive_block|steer_note|a2a_envelope|skill|agent_def|mcp_server|file|search_result|tool_output|prior_summary",
      "identity": "path, ref, or name",
      "project": "...", "account": "...",
      "revision": "sha256:..", "bytes": 1200, "token_estimate": 300,
      "content": "..." | null,            // only for the kinds in decision 1
      "truncated": false, "redacted": false,
      "permission": "allowed|denied|quarantined|unknown",
      "retrieval": { "query": "...", "ranker": "term-overlap|embed:<model>", "score": 0.61, "rank": 2, "candidates": 7 } | null,
      "precedence": "system|project|mission|user|tool" | null,
      "exclusion": "budget|truncation|compaction|denied|not_selected" | null,
      "ref": { "kind": "file|transcript|memory|contract", "id": "...", "url": "commandem://..." }
    }
  ],
  "unknown": ["provider_system_prompt", "provider_file_reads", "compaction_summary"],
  "limits": [ { "code": "...", "detail": "..." } ]
}
```

`considered` entries come from retrieval candidates that were not delivered
(memory.Search returns more than the cap; record the top `candidates` with
`exclusion: not_selected`). `referenced` is derived later by Replay from
tool events (a `Read` of a path that matches an entry identity) and is
never written at capture time.

## App surface (first slice)

Opened from Replay at a turn (`commandem://context/<session>/<turn>`), and
from the chat pane's turn hover bar as "What did the model get?". One
document: a header (bytes, token estimate, unknowns stated plainly), then
sections by state in the order delivered / considered / available, each
entry one line with kind, identity, size, and flags, link run to open the
source at its revision. The selected entry's detail (retrieval scores,
precedence, exclusion reason, redaction) is the single live row.

**Fork as experiment** is NOT in the first slice; it depends on mission
529's suite manifest. The slice ships the read path and a stable entry id
that the fork will later reference.

## Acceptance (gates that fail without the work)

- Running the e2e fake-claude autopilot with `--seed` writes one manifest
  per turn; the first turn's manifest has a `memory_seed` entry with
  content, a `task` entry, and `unknown` containing
  `provider_system_prompt`. A run without `--seed` has no `memory_seed`
  entry and the difference is visible in `commandem replay --json`
  (`context_manifest_ref` populated).
- A seed containing a fixture secret lands `redacted: true` and the masked
  form only (assert the raw string is absent from the support dir).
- A memory search returning 7 candidates with cap 3 records 3 `delivered`
  and 4 `considered` with ranks and scores.
- A manifest write failure (unwritable dir in the test) does not fail the
  turn; the run's Replay shows `limits[].code == "manifest_write_failed"`.
- Swift: `ContextDocTests` builds the document from fixture JSON with no
  `ForEach` in a scrolled region; off-screen snapshot case `NN-context`
  eyeballed before `done`.
- Doctrine: capture cost per turn measured and stated in the commit body
  (target under 5 ms; hashing is over bytes already in memory).

## Out of scope for this slice

Fork as experiment, provider-side context inference, coderag/`context`
verb manifests (the verb is not a model request), and any UI for editing
what gets delivered (that is policy and brief, not this inspector).
