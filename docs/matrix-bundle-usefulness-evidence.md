---
mission_id: m-2823edae
---

# Whole-bundle usefulness evidence connection

Status: owner-selected production target, locally source-qualified on synthetic data, 2026-10-24. Ordinary hooks, integration and delivery are recorded separately in the evidence packet. This source unit records evidence; it does not fit or activate a learner.

## Trigger and owner decision

The owner asked why ordinary-use learning remained unconnected and chose **whole-bundle usefulness** as the first target. The existing native Useful/Distracting/Stale action already supplies a whole-delivered-bridge judgment. Previously, opportunity capture and those ratings were independent: neither produced a joined learning-evidence record. The recent truthful readiness disclosure described this missing connection rather than disabling an existing learner.

Usefulness differs from pair relatedness. Stale context can be strongly related; useful bundles do not establish that each candidate helped. This unit therefore connects the existing whole-bundle action to a distinct target, `delivered_bridge_usefulness_v1`. The existing related/unrelated pair corpus, explicit train-and-activate logistic scorer and serving rankings remain separate.

No new approval modal, message detector, privacy alert, prompt or rating action is added. A failed optional evidence attempt does not refuse the user's rating or message. No-rating, dismissal, candidate-only feedback and relationship-only feedback do not become whole-bundle outcomes.

## Convicted baseline and limits

The root's unchanged-source existing-API baseline completed naturally with exit 1 in 35.186 seconds. The three explicit whole-bundle outcomes Useful, Distracting and Stale reached a real synthetic opt-in prepare→review→deliver chain and the existing feedback command, but each produced zero expected evidence rows. Those were three intended missing-connection failures after fixture/consent/rating admissions.

Six healthy opposite cases passed: candidate-specific scope, relationship-only judgment, no project opt-in, participation revoked after delivery, missing prepared capture and invalid rating. Their enclosing healthy parent also passed. The raw result is ten terminal identities: seven PASS and three FAIL, zero skips. The single-project baseline is not evidence of cross-project discovery. Model and pair-corpus stores began absent and stayed absent; it does not certify preserving a preexisting active owner model. The inherited one-second semantic fixture wait is not a production responsiveness result.

## Output-first producer

After the existing whole-bundle rating is successfully recorded and its unchanged JSON/human result has crossed stdout, an optional recorder joins:

1. the exact sealed manifest and explicit feedback version;
2. a retained valid prepared→reviewed→delivered capture chain;
3. current explicit participation for every project involved in the offered bundle.

Only immutable copied metadata crosses the worker boundary. The callback reuses `matrixLearningAfterOutput`: one shared in-flight recorder, nonblocking lock admission, production 20ms caller wait, cancellation checks before reads/publication, no retry or second worker. The existing rating result is final before recorder admission. Slow regular-file syscalls cannot be interrupted by a context; a stalled worker or CLI exit can lose an observation. This is best-effort evidence, not complete history or a disk-syscall deadline guarantee. Actual-command slow/locked controls passed. A separate opt-in healthy sample retained one valid observation using the production 20ms budget in one attempt. It is an observed synthetic success, not a guarantee under arbitrary scheduling or disk stalls; the sample is not a mandatory CI deadline.

## Exact joins and frozen observations

Feedback binds `sha256:` plus the canonical sealed-manifest JSON digest. Delivery returns `manifest:` plus that same digest; capture stores `HashValue(manifestID)`, including JSON string encoding. The adapter first checks the supplied manifest revision equals the feedback revision. It then matches the exact transition/plan/preview/matrix/payload provenance, prepared opportunity/digest, review ID, selected/delivered candidate set, destination route and actual destination session hash. A changed manifest with reused route fields cannot borrow the old captured delivery.

The capture snapshot API shares the existing bounded read-only scan and releases decoded events only after complete available cooperating-lock inspection, final cleanup and evaluated link integrity. It does not create a lock, backfill a stage or quarantine capture corruption. Missing, incomplete, unlocked, conflicting or ambiguous chains produce no evidence row; they are not negative outcomes.

Prepared features remain OLD source-session→candidate observations, with original source and destination hashes distinct. Unknown nullable features remain unknown, not known zero/false. No graph is refreshed and no features are recomputed after the rating. Whole-bundle outcomes are not broadcast as candidate labels or research W1/W2 weak labels.

## Current explicit participation for all offered projects

Historical participation hashes alone are insufficient. At rating time the adapter rechecks literal per-project participate=true through the existing bounded authoritative participation resolver, including global selectors and held-out exclusions. It reads registrations through the existing bounded read-only inventory rather than the migrating general registry loader.

The exact sealed manifest retains the destination project and every offered Matrix entry's project, including considered, excluded, removed and budget-pruned candidates. The adapter first requires their raw identities/revisions to match the full prepared candidate set, not merely the delivered subset. That set includes the unique captured current-source candidate. It then rechecks the destination plus **all** offered source projects. A revoked unselected project's participation cannot be missed by checking only delivered context.

The record retains both original and current participation digests. Those digests need not be equal when unrelated configuration changes leave every involved project explicitly admitted. Unknown/revoked/malformed/unavailable configuration quietly skips evidence while preserving the successful feedback. This is a bounded check at the observed time, not a guarantee against later concurrent configuration changes.

## Separate immutable store

The new typed `UsefulnessStore` uses `matrix_usefulness_v1`, independently of the existing three-kind `matrix_learning_v1` capture schema/capacity. It shares owned-descriptor NOFOLLOW/NONBLOCK, private-mode, nonblocking-lock, atomic publication and bounded-quarantine mechanisms without introducing a fourth capture event or modifying the capture writer.

Limits are 128KiB per record, 256 retained immutable records and 32 quarantine records. Pending/other entries consume capacity. There is no silent eviction or overwrite. Existing malformed/oversized record bytes are refused and boundedly quarantined by the writer; read-only inspection never repairs, creates locks or quarantines. Truncated, unknown-field, filename/ID-mismatched and partial pending data cannot become valid observations. Private descriptor checks do not certify arbitrary ancestor containment or hostile concurrent namespace mutation.

A record includes the schema/target, exact staged hashes, immutable prepared observations, explicit usefulness outcome/time and current participation digest. It contains no raw transcript/request text, filesystem path, project/native-session/account identity or credential. `RatingHash` binds the approved sanitized explicit feedback version, including outcome/time and scope; the whole record ID also binds current policy and frozen evidence. Same full observation is idempotent. An explicit later rating or an independently changed admitted policy can create another immutable record.

Observed rating time is nonzero UTC metadata. Wall-clock rollback alone is not a new refusal: the actual command causally reads an already sealed delivery before creating feedback. Existing capture timestamp guards remain; no new clock-based policy is inferred.

## Honest retained-history status

Existing learning status gains bounded usefulness-store inspection. It reports retained observations by Useful/Distracting/Stale, distinct scopes and scopes with more than one distinct RatingHash. A policy-only new record with the same RatingHash does not count as a re-rating. Immutable callbacks may finish out of feedback-ledger order, and best-effort records can be dropped. Therefore these counters are explicitly **nonexhaustive retained history**, not the current rating state, an authoritative latest selection, a training dataset or training readiness.

Absent state is distinguished from incomplete/refused/busy/unsupported state. Evaluated outcome/scope counts appear only after complete available cooperating-lock inspection and cleanup; partial or unlocked scans omit them. Quality counters retain observed invalid/unsafe/quarantine facts. Read-only inspection adds no store/lock/quarantine writes. Existing pair-corpus/model and training status fields retain their meanings. The new bundle object and target field are additive; the existing capability value changes intentionally from `not_implemented` to `implemented_explicit_bundle_usefulness_evidence_only`. The overall `not_connected` state still refers to the unfinished fitting/promotion loop. The separate inspector has a 100ms context-checkpoint budget, not a syscall deadline. End-to-end candidate fitting and automatic promotion remain unimplemented; the new evidence producer's capability is disclosed separately.

## Candidate bug retained: constructor aliasing

The first core sample compiled and completed naturally with exit 1 in 8.661 seconds. Its single failing method proved the newly authored constructor still aliased caller state: initializing the output with caller slices/pointers and unmarshaling JSON back into that nonzero output allowed the decoder to reuse those containers. This was a candidate implementation bug, not a claimed shipped-product or owner-data incident.

The fix decodes into a fresh zero `UsefulnessRecord`, then assigns the owned clone before normalization/digest validation. The unchanged mutation assertion remains. The same core package sample then exited 0 in 8.491 seconds with unchanged test assertions, no source drift/deadline and owned group closed. This does not substitute for final normal/race or union acceptance.

Independent review also caught a draft-only inspector omission: observed UnsafeEntries from quarantine could be dropped. The repaired candidate copies those quality counters before handling refusal and includes matching-only unsafe quarantine controls. No executed baseline RED or production incidence is attributed to that static finding.

## Local source qualification

The original ten baseline identities now all pass; the three intended missing-record failures became PASS, and the six healthy leaves plus parent remained PASS. The initial union command run passed 28 identities. Matching-only refinements then explicitly witnessed bounded registration refusal without changing the sealed manifest/captures, unrelated-policy acceptance with frozen historical policy, and end-to-end status identity/hash/content-canary exclusion. The manual P/Q case qualifies the new adapter's current consent/full-set checks, not actual cross-project discovery.

Final affected normal and race runs passed the exact same 561 identity/status tuples: 558 PASS and three explicit SKIP. Two skips are existing unsupported-platform sentinel tests; the third is the opt-in production-budget healthy sample, which passed separately with one attempt. The selected graph controls include the already accepted numeric admission and lexical-coverage regressions; no fitting tests were run. Core controls cover identity/unknown values, alias ownership, byte/capacity/quarantine boundaries, unsafe descriptors and complete versus partial snapshots. Scoped vet, private build, normal hooks and actual integration/delivery outcomes are recorded in the final READY receipts rather than inferred from these tests.

No owner data was used in these synthetic controls, and no provider/embedding call, fitter, activation or native work is part of this source qualification. This first connection makes existing explicit bundle ratings usable as properly bound retained evidence. It does not claim a self-training GNN, improved accuracy, a connected candidate fitter or permission to promote a model.

Evidence packet: local orchestration `codex-matrix-bundle-usefulness-20261024`.
