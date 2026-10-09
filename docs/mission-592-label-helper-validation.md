---
mission_id: m-2823edae
---

# Mission 592: human-label helper preservation controls

## Criteria before the sample

Trigger: owner said to continue after the bounded saved corpus returned NO-GO.
The newly landed interactive helper reduces human-label entry friction, but
its source places pending judgments inside a loop while the Ctrl-C handler
only prints the already-recorded count. Skipping every candidate also reaches
the same unmodified queue again. These are hypotheses to test without labeling
actual sessions, not permission to scale collection or infer human judgments.

Scope: `scripts/matrix-label.py`, its hermetic test module and this report.
The backend boundary is replaced by a fake subprocess result, and keys are
scripted synthetic inputs through the real helper `main`/submit path. No CLI
process, provider, transcript, real feedback ledger or terminal UI is used.
This qualifies helper control flow, not actual backend persistence, signals,
terminal restoration or crash durability. Known negative results stay recorded.

| Criterion | Required observation |
|---|---|
| Interrupt preservation | Related then Ctrl-C delivers exactly one pending explicit judgment and reports one acknowledged save. The old helper must lose that pending row, discriminating the control. |
| No duplicate flush | A full acknowledged batch followed by Ctrl-C is not resubmitted; quit and ordinary completion flush a remaining partial batch once. |
| Skip termination | An all-Skip queue is fetched once and records zero judgments; no hot-loop reload. |
| Full readiness | Count thresholds alone never stop collection while the real corpus readiness flag is false; complete readiness stops without a queue fetch. |
| Backend refusal | Nonzero/error/malformed/refused save does not increment the recorded count, claim persistence, retry or invent labels. |
| Human-only boundary | Unknown keys and skipped candidates never become judgments; every submitted row comes from an explicit synthetic r/u input. No actual operator judgment or provider call is made by the sample. |

Record the old failure output first; make a bounded correction only after the
control convicts it, then rerun the same positive/negative controls. Complete
CLI/e2e regression gates and normal hooks precede landing. Original corpus
collection Task 3 remains open; a passing helper is not a ready dataset.

## Refresh/privacy limitation

The current CLI `--label-queue` and `--label-batch` both call
`loadCombinedSessionGraph(false)` in `cmd/commandem/sessions.go`, which can
refresh the index before queue filtering. Excluding Cardem candidates afterward
does not prove Cardem transcript files were never opened. The helper must not
claim cached-only reads, no refresh or zero provider work for a future live use.
This validation never invokes those commands. No CLI backend or cache behavior
is changed by the helper correction; offline launch restrictions and original
Cardem/corpus gates stay intact.

## Results

The original eight-control run on system Python 3.9.6 produced four positive
controls, three assertion failures and the deliberate repeated-queue guard:

- Related then Ctrl-C submitted **zero** rows instead of the pending one.
- All-Skip fetched the same queue a second time and reached the sentinel guard.
- Count thresholds met with `ready:false` fetched **zero** candidates, although
  class balance/concentration readiness was still absent.
- A fake save refused with exit 1 and `recorded:false` was treated as success.

The initial Python 3.14.4 negative runner stopped during traceback formatting
with a TypeError; its partial output is retained, not called a complete control
run. The exact formatting cause is not convicted. The system Python run
completed all eight controls and independently delivered the four mechanisms
above. This did not launch a CLI or read actual sessions.

Correction: one shared flush owns the partial batch and counts only a strict
successful acknowledgment; the in-flight batch is removed from retry state
before submission. Interrupted/unacknowledged writes stop without a guessed
retry and disclose that their outcome is unknown. Skip-only passes terminate,
seen pairs are not presented again in the same invocation, and full corpus
`ready` rather than two counts determines completion. Error paths do not echo
raw backend output or a private batch payload. The live refresh limitation is
disclosed in both startup text and the module description; backend behavior is
unchanged, not certified safe for Cardem-unseen collection.

**Eleven corrected tests pass on both Python 3.9.6 and 3.14.4.** They include the
original eight controls plus ordinary partial completion, interrupted in-flight
save and three malformed/refused acknowledgment shapes. `controls.json` retains
the actual synthetic key stream, requested argv/payloads, fake acknowledgments,
queue counts and captured output. Exactly zero real CLI/provider invocations,
labels, history reads or model activations occurred.

| Criterion | Actual verdict / evidence |
|---|---|
| Pending interrupt | PASS: one explicit Related row delivered and acknowledged once |
| Duplicate protection | PASS: full ten-row batch not repeated on interrupt; partial quit/end submitted once |
| Skip termination | PASS: one queue fetch, zero rows for all-Skip |
| Readiness | PASS: `ready:false` still presents a candidate despite met counts; `ready:true` fetches no queue |
| Refused/malformed save | PASS: one request, no success count, nonzero refusal; no automatic retry |
| In-flight interruption | PASS: one request, no second submit, zero confirmed count and explicit unknown outcome |
| Human-only control | PASS: unknown keys/Skip produce no inferred judgment; only scripted r/u rows delivered |

Preregistration SHA-256:
`84ac2efaf6be5337dc7e7938846d5513f51ea252ed975df6ffdf7b6f8ffbab55`.
Original helper SHA-256:
`714029def647814d9bc915789d565ffd671f0a06b20d246928c019ee1f32c18e`.
Completed old negative-run SHA-256:
`5dd013c4322dd813d302caff78e376167a1cd6ed0503695b3abffce6a4cefcc3`.
Final control traces SHA-256:
`ee54e4ff52c419aa433209d1d3293a9593291080fd85c814d53f577876381d79`.
Private evidence root: `/private/tmp/commandem-m592-labeller-validation.gzrQ1y`.

Reproduce hermetically with `python3 -I -S scripts/test_matrix_label.py -v`.
Live terminal key restoration, actual OS signals, actual backend disk persistence
and abrupt-crash survival were not sampled. This control suite does not certify
the live collection path, independently attest human authorship, approve full
collection or repair missing judgments. Original Task 3 and training remain
blocked by the saved-data NO-GO. Complete unfiltered CLI/e2e regression gates and
mandatory normal hooks are required before this source unit lands.
