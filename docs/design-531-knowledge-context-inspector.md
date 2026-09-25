---
mission_id: m-3161d944
---
# Mission 531 design: Knowledge & Context inspector

Status: shipped (Codex, 2026-09-23). Parent contract:
`docs/design-527-causal-analysis-workspaces.md`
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

## App surface

Opened from Replay at a turn (`commandem://context/<session>/<turn>`), and
from the chat pane's turn hover bar as "What did the model get?". One
document: a header (bytes, token estimate, unknowns stated plainly), then
sections by state in the order delivered / considered / available, each
entry one line with kind, identity, size, and flags, link run to open the
source at its revision. The selected entry's detail (retrieval scores,
precedence, exclusion reason, redaction) is the single live row.

**Fork as experiment** freezes a two-arm, no-spend draft against the selected
entry and captured manifest revision, then exposes it in Experiments. It does
not run either arm, mutate the historical request, or claim a counterfactual
effect.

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

## Implementation record

Trigger: Replay could reconstruct execution and Experiments could compare runs,
but neither could prove what Commandem delivered to an individual model turn.
The same ambiguity affected interactive chat: a provider session id could
change across fallback or resume while the app needed one stable inspector
identity.

Evidence: request assembly was distributed across autopilot, orchestrate,
runner, Claude chat, and the Codex/Gemini/local chat adapter. Memory retrieval
returned only the delivered top three even though the omitted candidates were
the evidence needed to explain selection. Provider-owned prompts and file reads
were not observable.

Mechanism: there was no versioned artifact at the request boundary, so Replay
could only infer context after the fact and chat could not route a message to
the exact captured turn.

Change:

- Added schema-v1, 0600, atomic context manifests capped at 64 KiB. Commandem-
  owned retained text is capped at 16 KiB and passes secret redaction; project
  directives, skills, agent definitions, and MCP configuration are identity +
  revision only.
- Captured unattended turns in autopilot, orchestrate, and runner, plus Claude,
  Codex, Gemini, Antigravity, and local interactive turns. Interactive manifests
  use the stable Commandem conversation identity while retaining the provider
  session id where known. Proxy restarts continue the owner's sequence;
  privacy refusals record a metadata-only denied boundary without retaining
  prompt text. Incognito deliberately writes no manifest.
- Expanded seeded memory retrieval to seven candidates while still delivering
  only the top three, making the other four explicit `considered` /
  `not_selected` entries without widening the prompt.
- Added `commandem context-inspect`, Replay context events and limits, global
  `commandem://context/<owner>/<turn>` routing, and the chat action “What did
  the model get?” in both the visible action bar and context menu.
- Added the single-document Knowledge & Context view, one live inspector row,
  and a frozen “Fork as experiment” draft consumed by Experiments.

Effect: Commandem can now reproduce the context it assembled, distinguish
delivered/considered/available sources, show missing evidence instead of
guessing, and turn a suspected context mechanism into a frozen experiment
draft. `referenced` remains a defined state that the inspector renders; v1 does
not promote an entry merely because a later timestamp or prose resembles it.

Verification: Go coverage includes redaction, injection-shaped content,
permissions, 64 KiB bounding, sub-5 ms capture, conflict/precedence,
compaction unknowns, reranking, stale overwrite/cache behavior, legacy Replay,
write failure, stable interactive identity, and no-spend experiment import.
Focused Swift coverage passed 28/28 tests. The complete 153-view snapshot
catalog rendered, and `44g-context` was inspected at 1080x700 with the source,
revision, permission, retrieval, exclusion, retention, copy, and fork controls
visible without clipping.

Confidence: high for Commandem-owned request assembly, redaction, stable
identity, bounded storage, and descriptive experiment drafting. Provider system
prompts, provider-side file reads, cognitive use, and provider compaction remain
explicitly unknown. Capture is best-effort observational state and deliberately
does not fsync on the hot request boundary; atomic rename protects readers, and
Replay reports write/read failures.

## Out of scope after v1

Provider-side context inference, automatic claims that a delivered source was
cognitively used, coderag/`context` verb manifests (the verb is not a model
request), and UI for editing what gets delivered (that is policy and brief,
not this inspector).
