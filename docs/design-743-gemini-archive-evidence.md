---
title: Bounded saved Gemini tool observations
description: Recover only schema-backed saved call and response evidence.
mission_id: m-0ca62c69
---

# Bounded saved Gemini tool observations

## Trigger, evidence and mechanism

The owner resumed the coordinated batch after relaunch. Mission 743's Gemini
investigation is still pending; the other Codex lane owns Mission 742 desktop
Find. No new provider conversation or private transcript is needed here.

Installed official `@google/gemini-cli` 0.59.0 source supplies the schema:
`ChatRecordingService` folds message-ID replacements, `$set.messages` snapshots
and target-inclusive `$rewindTo` suffix removal. Completed calls are stored in
Gemini messages as `toolCalls` with `id`, `name`, `args`, `result`, `status` and a
completion timestamp. `result` is response parts or null. A later history update
can copy a whole parallel response-parts array to each call; the response must
therefore be selected by its exact ID and name, not by position or array size.

The current Trace route uses the older message-only `ReadConversation` parser.
It loses current append-record messages as well as saved calls and bodies.
History, Matrix and live-adapter semantics are outside this change.

The authoritative source inspection was read-only: recording/folding at bundled
`chunk-S4PJ76PA.js` lines 285646–286356, project-root SHA256 at 252174, and
completed-call recording at 334032–334051. Source inspection establishes the
supported synthetic schema, not an actual provider session or execution result.

## Criteria written before controls or implementation

| Criterion | Required discrimination and acceptance |
| --- | --- |
| G1 | A real CLI fixture with current append records, one call and its exact response body must fail against the original message-only route, then pass after treatment. The control must exercise Trace and Replay, not a substitute projector. |
| G2 | Message updates replace in original insertion order; snapshots replace the complete current set; rewind removes its target and suffix. Superseded messages/calls/results must not reappear. |
| G3 | Parallel calls sharing a response array retain each exact matching response once; mirrored response-only user content does not duplicate results. Wrong/empty/duplicate IDs, wrong names and missing/unsupported bodies cannot acquire a call parent. |
| G4 | Result prose and saved status cannot establish execution success/failure or duration. Empty structured output is observed; missing/null/empty result parts remain explicit gaps. |
| G5 | Provider/Profile/project/session ownership remains exact. Selected paths must belong to the current selected Profile/project inventory; metadata changes, inconsistent project markers and changed declared identities refuse the entire selected read. Legacy archives without a project hash keep marker-based message compatibility, explicitly without hash certification. |
| G6 | Selected-reader limits are 8 MiB bytes, 1 MiB JSONL line, 2,000 folded messages/events and 8,000 runes per projected text. Malformed/bounded evidence is degraded and cannot establish a unique result join. Unchanged discovery's 16 MiB per-candidate reads and uncapped inventory are NOT an aggregate 8 MiB request guarantee. |
| G7 | Actual Trace/Replay leave synthetic archive bytes and metadata unchanged. Existing message-only, Codex and Claude controls, complete CLI/e2e/full Go, race, vet/build and normal applicable hooks pass on the restored final code. |
| G8 | Record only this bounded saved-schema investigation/recovery; no capability badge, website, live Gemini, Incognito, continuity or complete-archive certification. Preserve all RED, INVALID and failed gate attempts. |

## Exact implementation partition

New `internal/sources/gemini/archive.go` and its tests; new
`internal/providertrace/gemini.go` and its tests; the Gemini-only branch in
`cmd/commandem/trace.go`; new `test/e2e/gemini_trace_tools_test.go`; this ledger and
selected Mission 743 completion record only. Shared Trace/Replay event schema,
Codex/Claude readers, Gemini History/Matrix/live adapters and desktop `menubar/`
remain unchanged.

Call/result order is a projection of the folded saved message and tool array,
not a measured execution-start/end chronology. All calls in a message precede
their projected matching responses. Saved completion timestamps never supply
an unrecorded start or duration. Filesystem checks qualify the inspected read,
not unseen concurrent/hostile writers or the entire archive.

## Outcome

Final-source local verification passed; normal commit hooks and integration
remain the acceptance boundary. Criteria preceded implementation. Actual local
controls discriminated the old route and unaccepted reader edge cases:

- The unchanged real CLI refused the current append fixture before Replay:
  `selected Gemini transcript no longer matches its indexed session identity`.
  The Gemini-only reader route then passed the same Trace and Replay fixture,
  including the exact saved body, parent, unknown status and file preservation.
- Two competing same-ID responses with wrong/missing names initially acquired
  a parent (2 intended failures). Counting IDs before name admission corrects
  that ambiguity without breaking distinct parallel responses.
- Both snapshot forms initially bypassed foreign session/hash/subagent refusal
  (6 intended failures). Snapshot identity errors now propagate to an empty
  selected-read refusal, including messages beyond the folded retention cap.
- Seven case-variant schema shadows initially acquired parents (7 intended
  failures); an opaque body containing case variants passed. Interpreted schema
  aliases now refuse admission; response-body keys remain uninterpreted data.
- Static review found unrelated duplicate keys could hide a declared foreign
  owner, and hybrid fold records silently chose an interpretation. Owner checks
  now precede damaged-record degradation; hybrid operations permanently degrade.
  These two corrections were source-convicted, not reported as runtime REDs.
- Final review found a compound damaged-snapshot record could skip ownership
  checks. Both snapshot forms now validate declared owners before duplicate or
  hybrid-record degradation. This was a source-convicted correction with new
  compound controls, not an invented before-change runtime RED.

Private actual logs are retained under
`/private/tmp/commandem-743-gemini.G1idr5/`: `baseline-cli.log`,
`treatment-cli.log`, `review-response-baseline.log`,
`review-snapshot-baseline.log`, `review-case-baseline.log` and focused logs.
The first focused run passed 44 top-level methods. The restored final source
passed 47 top-level focused methods and both reader-package race runs. The
first complete Go attempt exited 1 with 9,177 PASS, 20 SKIP and three permission
fixture failures: a private-log umask of 077 had also reached test children.
That attempt is retained, not acceptance. Private logs remain protected while
the corrected test children use the project's ordinary 022 umask.

Final `full-go-2.jsonl` exited 0: 9,198 PASS, the same 20 named SKIP, zero FAIL,
and 135 passing packages. Complete, unfiltered CLI and e2e gates passed in
44.622 and 65.840 seconds; serial vet and build also exited 0. No code changed
after this final run began. `focused-sealed.log`, `race-sealed.log`, both full-Go
logs, unchanged-skip comparison, `vet.log` and `build.log` retain the actual
outcomes. Normal applicable hooks and immediate workbench land are required
before the selected investigation task is accepted.

| Criterion | Final local verdict and evidence |
| --- | --- |
| G1 | PASS: original real CLI RED and restored Trace/Replay treatment GREEN on the same synthetic archive. |
| G2 | PASS: replacement, complete snapshot and inclusive-rewind controls preserve only current evidence. |
| G3 | PASS: competing-ID and schema-alias RED controls discriminate; restored parallel and mirrored-result controls pass. |
| G4 | PASS: empty structured output remains observed, while status, error prose and duration stay unknown. |
| G5 | PASS: foreign-owner RED controls, beyond-cap ownership and compound damaged-snapshot refusals pass; legacy limits remain disclosed. |
| G6 | PASS: selected-reader byte, line, message/event and text controls pass; discovery is explicitly not an aggregate resource guarantee. |
| G7 | PASS for final local focused/race/full Go/CLI/e2e/vet/build and archive preservation; normal hooks and land remain the integration boundary. |
| G8 | PASS: no provider, capability promotion or handbook restamp; prior failed attempts and source-only findings retained. |

No provider/model call, private message copying, device action, install/restart,
signing/privacy change, push or study scaling is part of this unit. The peer
released its Notes gate and paused subsequent native acceptance for this Go
chain. Plan-only queued work is not a running job. Handbook/source rebind is a
separate unit; this investigation does not restamp a previously reviewed site.
