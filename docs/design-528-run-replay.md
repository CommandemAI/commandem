---
mission_id: m-947cd496
---
# Mission 528 design: Run Replay

Status: complete (Codex, 2026-09-23). The identity-first read model, bounded
document, causal inspector, entry points, descriptive structural comparison,
and Experiments pairing are shipped. Context manifests remain owned by mission
531 and appear as an explicit legacy/missing boundary until captured.
Parent contract: `docs/design-527-causal-analysis-workspaces.md`
(the shared event projection and causal-claim boundary; this doc does not
restate them). Mission numbers here are as of 2026-09-22; see
`docs/design-stable-mission-identity.md`.

## What exists, and what Replay must reuse

- Run lifecycle: `agents.AgentRun` phases in `agents.json` (created before
  spawn; terminal phases are write-once via `ErrTerminalRun`).
- Receipt: `agents.Receipt` (`internal/agents/receipt.go`): run_id,
  session_id, branch, diff_stat, verify_fails, vacuous_verify,
  tests_restored, graded/grade_detail, lifted, cost, turns, duration.
- Evidence bundle: `commandem evidence <run-id>` joins run + receipt +
  policy decisions in the run window + correlated A2A ledger entries
  (`cmd/commandem/evidence.go`).
- Turn/tool events: `sessiontrace.Parse` (`internal/sessiontrace`) yields
  ordered prompt/tool events with latency and error flags from the session
  transcript; `claude.TailTurns` and the codex/gemini session readers cover
  the other engines through `sessiongraph.ConvSession`.
- Timeline: `queue --timeline [--json]` (`cmd/commandem/queuetimeline.go`)
  and the app's `RunTimelineDoc` (one document, lanes by dispatch kind).
- Gate: `gatecontract` v1 (`.commandem/gates/*.json`, preflight evidence,
  revision hashes); receipt/runner adapters are mission 526's open tasks.
- Steering and A2A: `steer` notes and the a2a audit ledger, both keyed by
  run id.

Replay is a READ MODEL over these. It introduces no store. The one new
write is the context manifest, which belongs to mission 531 and is consumed
here only when present.

## Decisions (closing the parent doc's editable items that touch Replay)

1. **Projection = a new CLI read model, `commandem replay <run-id> --json`.**
   Not an extension of the evidence bundle (a frozen, 0600 export artifact
   whose shape reviewers and the receipt study depend on) and not the
   stream (per-tick fleet state; a per-run projection on every tick is the
   Home-tick cost class the 2026-09-22 audit re-found). Same construction
   as `observe`/`plan`: concurrent collectors, `sources` map with
   captured_at/duration_ms/count/error, partial-source errors visible,
   `schema_version: 1`, top-level object.
2. **Events carry `grade`** from the parent doc's four levels: `observed`,
   `reconstructed`, `suggested`, `measured`. The v1 read model emits only
   `observed` and `reconstructed`. `suggested` requires a named rule and is
   reserved; `measured` is emitted only when the run belongs to a frozen
   experiment cell (mission 529) and is never computed here.
3. **Joins are by identity only:** run_id, session_id, branch, contract
   revision, claim id, ledger entry id. A collector that can only match by
   time window (policy_audit.jsonl today) emits its events with
   `relation: "window-correlated"` and `grade: "reconstructed"` plus the
   window bounds, so the limitation is in the data, not the prose.
4. **Bounded by construction.** `--max-events` (default 2,000; the transcript
   parser already caps at 50,000) with `truncated: true` and the dropped
   count; every text field passes the shared clip (the `observe` summary
   defect must not be repeated: task text is clipped to one line, full text
   is a reference).

## Read-model contract (v1, additive)

```
{
  "schema_version": 1,
  "generated_at": "...",
  "run": { ...agents.AgentRun },
  "receipt": { ...agents.Receipt } | null,
  "gate": { "contract_revision": "sha256:..", "result_ref": "...", "claims": [...] } | null,
  "context_manifest_ref": "path or null (mission 531)",
  "events": [
    {
      "id": "run:<run_id>:seq:<n>",
      "seq": 17,
      "ts": "...",
      "source": "transcript|agents|receipt|policy|a2a|steer|gate|git",
      "kind": "phase|prompt|assistant|tool|tool_result|approval|policy|steer|a2a|verify|commit|gate_claim|receipt",
      "actor": "operator|agent|commandem|verifier",
      "parent": "run:<run_id>:seq:<m>" | null,
      "grade": "observed|reconstructed",
      "relation": "structural|declared-trigger|authorized-effect|evidence-for|window-correlated",
      "summary": "one clipped line",
      "ref": { "kind": "transcript|file|branch|receipt|contract|ledger", "id": "...", "url": "commandem://..." },
      "hash": "sha256:.." | null,
      "redacted": true|false,
      "detail": { ...kind-specific, bounded }
    }
  ],
  "limits": [ { "code": "legacy_run_no_manifest|policy_window_only|transcript_truncated|receipt_missing|permission", "detail": "..." } ],
  "sources": { "<collector>": { "captured_at": "...", "duration_ms": 12, "count": 3, "error": "" } }
}
```

Parent links in v1: `tool_result -> tool`, `tool -> assistant turn`,
`approval/policy -> tool` (by tool id when the transcript carries it, else
window-correlated), `verify -> phase(executing)`, `commit -> verify` when the
parent-owned commit ran after a PASS (mission 485), `gate_claim ->
verify`, `receipt -> run`. Anything else is unlinked (`parent: null`), not
guessed.

## App surface (first slice)

Route: `commandem://replay/<run_id>`; opens as a main-window WORK PANE (since
2026-11-04, see the implementation record), not a sheet; opened from the Runs pane row, the
Monitor inspector's run reference, the Week completion row, and the
receipt card. `ProductWorkspace.replay` already names it.

Render doctrine: the scrolled region is ONE document (`ReplayDoc`, the
`RunTimelineDoc` builder pattern) with link runs per event; the selected
event's causal inspector is the single live row, spliced in position. Caps
ported: event budget (2,000), per-event summary slice, `detail` folded by
default (chat's `contentFoldThreshold` class). No `ForEach` of composed
rows anywhere in the scrolled region.

Inspector fields (in order): trigger (parent event), observed evidence
(source ref + hash), declared mechanism (the relation and, for
window-correlated, the window), downstream effects (children), alternatives
("could also follow from: ...", listed only when another parent candidate
existed), grade. The raw source opens in one click (transcript at seq,
file at path, contract at revision).

Two views over the same events: timeline (default) and narrative (a
prose rendering of the same list; no additional data).

Compare Replay aligns by `source + kind + relation + occurrence index`, never
by timestamp. The projection names configuration differences and unpaired event
identities, and always grades this surface `descriptive`. A paired Experiments
cell may deep-link to this alignment, but the frozen experiment report remains
the only surface allowed to call its estimate a measured effect.

## Acceptance (gates that fail without the work)

- `commandem replay <id> --json` on the e2e fixture (a fake-claude run with
  a receipt and a policy decision) returns >= 1 `tool` event whose
  `tool_result` child links by tool id, and a `policy` event marked
  `window-correlated` with window bounds. Legacy run without a manifest
  yields `limits[].code == "legacy_run_no_manifest"`.
- A 50,000-event transcript fixture yields `truncated: true` and the
  read model under 2 MB; wall time under 1 s warm on the e2e machine.
- `grade` never takes a value outside `observed|reconstructed` in v1
  (asserted over the fixture corpus).
- Swift: `ReplayDocTests` builds the document from the fixture JSON with
  zero `ForEach` in the scrolled region (RenderStormGuardTests pattern),
  plus an off-screen snapshot case `NN-replay` eyeballed before `done`.
- Doctrine: no verb spawned on a poll tick; Replay loads on open and on
  explicit refresh only.

## Out of scope

`suggested` mechanisms, any LLM narration, and context manifest capture
(mission 531). Replay consumes experiment links but deliberately does not
reinterpret experiment statistics.

## Implementation record

`commandem replay <run-id> [--json] [--max-events N]` now joins the durable
run and receipt with Gate claims, pinned limit decisions, policy-window
decisions, A2A entries, phases, and available transcript/tool events. It emits
only `observed` and `reconstructed` grades, clips summaries, bounds the event
count, and exposes legacy, missing-source, and truncation limits instead of
filling gaps with prose.

Transcript lookup is Profile-aware for Claude, Codex, and Gemini. Claude's
normalized trace supplies tool/result identities; Codex and Gemini currently
supply message turns and emit an explicit `provider_tool_trace_unavailable`
limit rather than fabricating tool relationships from prose.

The Monitor Runs rows open a one-document `ReplayDoc` pane on demand (a main-window work pane since 2026-11-04, formerly a sheet); no
Replay subprocess runs on a poll tick. Fixtures cover the identity joins,
legacy limitations, and truncation.

The completion slice adds stored plans, reconstructed execution authorization,
receipt-backed diffs and verification, Gate-claim parentage, content-free
redacted Privacy decisions, explicit permission gaps, and complete source
counts. Replay offers timeline and narrative renderings over the same event
array; selecting a link run opens the observation/reconstruction inspector with
trigger, evidence identity/hash, declared relation, downstream children,
alternative-evidence boundary, and grade. Monitor run references, Week
completions, receipt rows, `commandem://replay/<id>`, Automations, and
Experiments all reach the same pane.

`commandem replay <id> --compare <other>` performs the deterministic structural
alignment described above. Paired, resolvable experiment cells emit a single
`compare_replay` link per pair. The full fixture contract is rendered at
1040x680 in `44c-replay`; the Experiments linkage remains visible in
`44e-experiments-suite`.

### Work-pane presentation (2026-11-04, Mission m-3e8cf49c)

Trigger: owner decision that working views stop being sheets and become
Home-style panes in the main window. Replay, Context and Run Reports
(`ReceiptsView`) are now `WorkPane` cases (`replay`, `context`, `receipts`);
the window's sheets and their state are gone and every entry (palette, toolbar,
`commandem://` links, Week, Roadmap, finished-run alerts, Monitor hand-offs)
reaches them through `openWorkPane`. The Debrief page is deliberately still a
sheet, nested on the Run Reports pane.

- **Inputs.** A pane's inputs ride the model's one-shot pending fields and are
  consumed read-first (`WorkPane.resolveRunInput`): a named run wins, a bare
  `replay`/`context` command keeps an already-open pane's run, and a command
  with no run opens nothing and says "Name a run to replay." (it used to assign
  nil and render a blank pane).
- **Honest reads.** Each load has a 30 s timeout and a generation gate
  (`LoadGate`), and a failed read shows its reason with "Try again" instead of
  reading as empty. Run Reports clears its rows on a period change
  (`ReceiptsPaneData.periodChanged`), so a failed read under a new period cannot
  show the previous period's rows.
- **Debrief.** The sheet presents when the pane is mounted and no other sheet is
  up (`DebriefOpenPlan`, no fixed delay; a sheet that stays up is announced,
  and the attempt gives up with a message after 120 s). While a Debrief is
  pending or presented the pane reports itself as holding unsaved work through
  the helper's own guard, so a selection change (a scene-restored one at launch)
  asks before closing the pane instead of silently losing the Debrief.
- **"All".** With no `--period`, `queue --receipts` returns its 20 most recent
  receipts for the list while the group totals cover every receipt, so the
  picker item is "Recent 20" and the summary card reads "All-time" with a note.
- **Render doctrine.** The Run Reports list is still an eager `VStack` of
  Equatable composed rows with per-row Debrief/Replay links; it has NOT been
  converted to a document. `ReceiptsDocProbeTests` measures 100 and 300 fixture
  rows against a one-`Text` approximation (numbers in the Mission record). Replay
  and Context keep their one-document scrolled regions.
