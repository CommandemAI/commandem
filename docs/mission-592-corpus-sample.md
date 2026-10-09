---
mission_id: m-2823edae
---

# Matrix corpus validation sample — preregistration

Status: bounded offline sample complete; **NO-GO for training/full collection**.
Criteria below were written before controls and the actual sample.

## Trigger, mechanism and boundary

The assigned Lane B validation asks whether existing local data satisfies the
[approved corpus contract](design-592-matrix-training-before-cardem.md), not
whether a generated similarity label looks plausible. Labels must remain
operator judgments. Missing judgments cannot be filled by a model or features.

Normal Matrix refresh can read every project's transcripts and call the
embedding adapter. Even cached CLI fallback can build embeddings. This sample
instead reads only the existing saved Matrix index and feedback ledger, with
no CLI graph refresh, provider process, network, training or feedback writes.
Cardem transcript files are never opened. Cached Cardem metadata is discarded
before inclusion, feature assembly or candidate sampling. Raw cache summaries,
titles, file references, account names and transcript text are not exported.

All actual artifacts stay outside the repository in a fresh0700 study root,
with exclusive0600 files. Published results contain aggregate counts and hashes
only. This is a saved-cache census, not a current complete transcript inventory;
cache age, truncation and unavailable provenance must be disclosed. Three
unlabeled metadata candidates at most constitute the actual review sample.
No new provider calls are authorized, even within the three-item quota cap.

## Frozen criteria

Use feature revision `matrix-link-features-v1` and the existing six feature
fields, with strict types, finite bounded numbers and observed provider
consistency. Retain original IDs/project/provider/timestamp/features privately.
Newest ledger entry wins for the same unordered session pair; duplicate and
reverse duplicate judgments count once, and amendments are counted explicitly.
Malformed, missing or conflicting provenance is reported, not silently fixed.

| Criterion | PASS condition | Failure/unknown meaning |
|---|---|---|
| Cardem exclusion | No Cardem label or candidate admitted | Any input contamination is retained as a negative; never train on it |
| Human judgments | At least120 unique valid stored judgments | Candidates/features never count as judgments; ledger origin is not independent proof of authorship |
| Project coverage | At least8 canonical projects among valid judgments | Workbench aliases cannot inflate coverage |
| Provider coverage | At least3 providers when observed inventory supports3 | A truncated cache with fewer providers cannot establish that fewer exist; UNKNOWN, not a waived gate |
| Cross-provider coverage | At least30 valid cross-provider judgments | Stored feature must agree with provider provenance |
| Class balance | Related and unrelated each at least40% | No inferred labels or class balancing |
| Project concentration | Each project touches at most25% of judgments | Cross-project pair counts once for each touched project |
| Provenance | All retained judgments have exact IDs, projects, providers, timezone-aware timestamp and feature revision/values | Invalid entries are counted/excluded, and block readiness |
| Preservation and privacy | Saved input hashes stable; no content fields emitted; outputs0600/root0700 | Drift or output failure stops; no fallback scan or retry |
| Sample boundary | At most3 actual unlabeled candidates, no provider/network/training/feedback writes | No full-run or model activation permission follows from a result |

Even structural PASS means only metadata coverage, not verified human authorship,
grouped evaluation performance or scorer activation. Dataset/hash revision and
the conditional coverage limitations must be retained. The original Task3
stays open if actual judgments do not satisfy the corpus contract.

## Discriminating controls before the actual sample

Run the same validator/writer pipeline with synthetic inputs, explicitly
labeled as synthetic and never mixed with actual data:

1. Healthy120 unique judgments/8 projects/3 providers/balanced classes must be
   structurally eligible, with launch authorization still false.
2. Repeated/reversed copies of three judgments must remain three, fail120 and
   produce NO-GO. A row count alone must not satisfy corpus size.
3. Cardem contamination, malformed provenance, provider-feature mismatch,
   single-class and concentrated-project controls must refuse readiness.
4. Unexpected content fields must not survive projection. Unknown metadata
   must not be promoted into observed features or human labels.

For every control record input digest, actual delivered row counts, criterion
verdicts and expected versus observed readiness. Criteria failure stops the
actual sample. Then run one bounded saved-data sample and report every criterion,
including negatives/unknowns. No silent retry, no changed thresholds after
observations, no full training/corpus study without the owner's go-ahead.

## Actual validation — 2026-10-09

Seven complete script tests passed. Eight saved real-CLI control cases passed:
the healthy synthetic fixture was structurally eligible; seven known-red
fixtures exited1/NO-GO with the expected observed counts/refusals. Every output
remained0600 and excluded the planted title/content sentinel. Synthetic labels
were never mixed with actual data, and even healthy eligibility left
`launch_authorized=false`.

The one actual invocation exited1 as specified for a scientific NO-GO, not a
transport failure. It delivered three **unlabeled** metadata candidates and
assembled ten unique valid stored judgments. No inference, embedding, provider
process, transcript scan, label/store mutation, training or model activation
occurred. The saved cache contains234 non-Cardem sessions across25 projects and
three providers; it was last updated2026-09-28 and is not a current census.

| Criterion | Observed | Verdict |
|---|---:|---|
| Cardem exclusion | 0 input labels/nodes admitted; no Cardem source opened | PASS |
| Unique stored judgments≥120 | 10 | FAIL |
| Projects≥8 | 9 | PASS |
| Providers≥3 | Claude, Codex, Gemini | PASS |
| Cross-provider judgments≥30 | 3 | FAIL |
| Both classes≥40% | Related7/10; unrelated3/10 | FAIL |
| Project contribution≤25% | Largest3/10 (30%) | FAIL |
| Typed provenance/canonical project membership | 10 valid;0 invalid/duplicate/conflicting rows | PASS |
| Input preservation/private output | Both input SHA/size bindings unchanged; output0600/root0700 | PASS |
| Bounded actual sample | 3 candidates;0 inferred labels/provider calls | PASS |

The stored ledger is presented as operator feedback, but this sample cannot
independently attest human authorship. Passing schema and project/provider
coverage is not a performance or authenticity certificate. Candidates do not
repair the missing110 judgments, class imbalance or concentration. Original
Task3 stays open, and Cardem transfer/training/GNN activation remains blocked.

| Binding | SHA-256 |
|---|---|
| Saved index (2,200,254 bytes) | `2ac9535d3e91079d269c07ef84e41c5e70decfe0579e10a1d1f8165dac1f0e33` |
| Feedback ledger (4,155 bytes) | `20624da03185251315840c52918a73df61c4dd1dce602363b8f4b4023f9f21cd` |
| Ten-label normalized dataset | `068d8ffd48c2f40021cd25740db9136c67a39a26fc9169ff9c91fb73a1de0c01` |
| Three-candidate metadata sample | `32dbcee4497a40a680cd5e94730084d86cb57a3b28b1a1c0f5dbcd7b0cee4de2` |

Private evidence root: `/private/tmp/commandem-m592-validation.Ab6ZAU`, with
`controls/control-verdicts.json`, the eight input/outer/output control records,
`actual/{dataset,candidate-sample,verdict}.json`, and actual outer log. No private
session/project identities or text are committed. The metadata-only report is
not approval to scale; the owner must decide any full collection/evaluation.

Full local regression gates before commit: complete uncached
`go test ./cmd/commandem` (38.094s) and `go test ./test/e2e` (61.767s) passed
in one serialized command, GOMAXPROCS2/`-p2`/nice15. No name filter, Go source
change, application install or provider experiment was involved.
