---
mission_id: m-2823edae
---

# Matrix capture and feedback protocol contract

Status: synthetic protocol sample and focused normal/race acceptance qualified, 2026-10-24. This document records qualification before the ordinary source commit; later READY receipts record hook, commit and integration outcomes. This unit does not connect automatic learning.

## Trigger and source evidence

The owner asked why the GNN/knowledge-graph learning pipeline remained “unconnected” after the graph audit and follow-up repairs. The new learning-status disclosure reports an existing implementation gap; it did not disable a working learner.

The ordinary transition path already records best-effort immutable prepared/reviewed/delivered opportunity metadata for explicitly participating projects (`cmd/commandem/matrix_learning_capture.go`). Those records describe exposure and pre-outcome observations, not whether the transferred context helped. The native Useful/Distracting/Stale action invokes `transition feedback --rating` for the whole delivered bridge (`MatrixBridgeFeedback.swift`). Content-usefulness and relationship-correctness feedback are physically separate from the pair-label corpus (`transition_feedback.go`). The independent `sessions --train-links` command fits and activates a local linear logistic scorer; it is not a GNN trainer, background candidate fitter, or shadow-only trainer (`internal/sessiongraph/learning.go`, `cmd/commandem/sessions.go`).

Missing edges are capture→qualified outcome/label producer, producer→candidate-only local fitting, and candidate evaluation→promotion. None is implemented by a disclosure or this contract instrument. Capture participation being explicit opt-in is a separate configuration question from those absent implementations; this review makes no claim about the owner's current project settings or local record counts.

## Mechanism requiring a protocol contract

Existing producers bind related evidence differently:

- A delivery returns `manifest:` plus SHA256 of canonical manifest JSON. Feedback stores `sha256:` plus the same JSON digest. Capture stores `HashValue(manifestID)`, including JSON string encoding, and candidate IDs use `HashValue(rawCandidateID)`. Direct equality or hashing the unencoded string is wrong.
- Whole-bridge ratings and per-candidate ratings have different scope. Re-rating replaces only the exact manifest/candidate scope. Useful/Distracting/Stale answers a different question from related/unrelated/unsure.
- Prepared pair features describe OLD source session→candidate. Existing frozen W1 extraction targets NEW destination session→candidate. The public extractor already refuses an incompatible supplied snapshot; bypassing that refusal would attach another pair's features.
- Nullable capture features preserve “unknown,” which differs from a known zero or false. Frozen features must not be refreshed after seeing an outcome.

The next connection must preserve these contracts instead of treating accepted context, missing ratings or stale content as ground-truth relatedness.

## Bounded change

One new test file qualifies existing APIs with synthetic inputs and private support state. There is no runtime adapter, new feedback vocabulary, new production schema, policy writer, model writer or training call.

The positive identity path uses the existing real command fixture: preview→review→deliver, capture-store readback, and relationship feedback. It reads actual delivery identities and exact persisted prepared observations, then checks opportunity IDs, prepared digest, persisted review event ID, payload hash and exact selected/delivered candidate sets. The actual sealed entries are independently witnessed as allowed, unexcluded and unique; this does not imply the shared RequireDeliveredBridge helper refuses every synthetic permission/exclusion forgery. A separate explicitly manual two-delivered-candidate manifest exercises real feedback commands for A/B opposite judgments, aggregate unsure, exact re-rating, candidate-specific unsure and candidate Stale versus whole-bridge Useful; that fixture is not evidence that the real capture fixture delivered two candidates.

The join helper exists only in the test file and acts as an identity observer. Candidate-specific unsure remains a valid identity join with the unchanged unsure outcome; no label classifier is introduced. Changed-manifest, swapped-candidate and raw-hash controls deliberately test wrong observer assumptions; they are not newly convicted runtime adapter defects. The pair-anchor test calls public `extract.Extract` with explicit synthetic inventory. Its positive result is existing weak research candidate evidence, not gold, training admission or approval to generate labels. It introduces no new label policy.

The actual prepared snapshot must contain a nullable semantic-similarity observation. A consistent supplied known-zero opposite must change its digest. After feedback, the reloaded prepared value and digest remain identical. A separate supplied-value round-trip test covers unknown/false/zero and timestamp discrimination; it is only a representation observer, not additional production capture evidence.

Pair-label and serving-model stores are admitted absent in these private fixtures and must remain absent across the exercised commands. This qualifies absence preservation only, not preserving a preexisting active model. The tests do not claim that no other expected synthetic manifest, feedback, event or capture file changes.

## Qualification and limits

Preregistered criteria and broken-instrument outcomes are retained in the external evidence packet. Root-reported `focused-r1` completed naturally with exit 0 in 20.020 seconds: all four contract methods passed, no production source changes and no fixture failures. This is a successful bounded sample of the existing APIs and deliberately wrong observer opposites, not a production RED/GREEN repair.

The root reports final affected normal and race runs each at 298 PASS and two expected unsupported-platform skips, with exactly the same 300 terminal test-identity/status tuples. Scoped vet exited 0; the numbered-design metadata guard passed one test. All six owned execution groups were absent at closure, with no source drift. These are bounded synthetic/source qualification results, not evidence of a connected learner or improved predictions.

These results were recorded before the ordinary commit gate. The external READY packet records subsequent hook, commit and integration outcomes; the qualification results here do not themselves establish integration or delivery.

Fixture admission failures are instrument-invalid, not product RED. Deliberately wrong observer assumptions must be rejected, but the existing production protocols need not fail before this additive instrument passes. The inherited one-second recorder wait is a contract-only allowance under instrumentation. It does not prove the production 20ms responsiveness budget; existing responsiveness tests own that claim.

This unit performs no owner-data discovery, provider/embedding call, model fit, activation, automatic refresh, corpus rewrite or native interaction. Passing the contract does not demonstrate improved ranking, learning effectiveness, sufficient local data, or a connected automatic pipeline.

## Proposed Stage 2: candidate-usefulness evidence producer

A useful connection would preserve exact candidate feedback as its own versioned usefulness target rather than coerce it into session relatedness. Proposed scope, pending an explicit owner decision and separate source approval:

1. Attach an explicit candidate Useful/Distracting/Stale rating to the exact sealed manifest/candidate and immutable pre-outcome pair snapshot. Whole-bridge ratings stay aggregate; dismissals, no feedback, unsure and ambiguous identities abstain.
2. Write a bounded versioned training-candidate record containing only approved metadata/digests, target/scope, source/destination anchors, frozen feature epoch and unknown-value mask. Do not append these records into the existing related/unrelated corpus.
3. Keep candidate capture and candidate-only evaluation separate from serving. No new record should change current rankings or route decisions.
4. Specify the missing candidate-feedback UI or explicit CLI workflow, minimum evaluation coverage, and handling of stale/unknown targets before any implementation. Existing usefulness feedback is whole-bridge in the native UI; it cannot be broadcast over included candidates.

That producer proposal is not approval to implement it, fit a model, or activate one. A later local candidate-only fitter would need an explicit opt-in bounded execution design and a model API that does not activate on fit. Current `--train-links` cannot silently serve that purpose because it trains and activates. Serving promotion remains a separate owner decision.

## Confidence

Source-proven: the pipeline gaps, current API separation and identity representations. Synthetic bounded sample: four methods passed as reported by root. Focused final acceptance: exact 300 normal/race tuples each, 298 PASS and two explicit expected skips; vet/design passed and owned groups closed. Hooks, commit and integration are recorded separately in the external READY packet after this qualification snapshot. Owner data prevalence, model usefulness, automatic learning and production ranking effects: not evaluated.

## Recommended next owner decision, proposal only

Learn **content usefulness first**, while preserving relationship correctness as a separate target. This aligns the future learner with the owner's practical question: did this transferred context help the next task? It does not reinterpret stale or distracting material as unrelated sessions.

The granularity must match the actual judgment. Existing native Useful/Distracting/Stale rates the whole bridge. That can support a future bridge-level usefulness task, but cannot supply one label for every candidate inside it. A candidate reranker needs an explicit candidate-specific judgment, available today through the CLI but not supplied by the native whole-bridge rating. A reasonable next source proposal is therefore a bounded, versioned **bridge-usefulness evidence join** using the currently produced whole-bridge rating, or a separately approved candidate-feedback affordance if per-candidate reranking is the intended first objective. These alternatives have different data requirements; neither is silently chosen by this instrument.

Recommendation for sequencing: approve the target and granularity first, then a metadata-only producer that joins exact sealed delivery, explicit feedback and frozen feature context into a separate, target-versioned evidence ledger. Measure joined coverage and abstentions before proposing any fitter. No automatic labels should be inferred from dismissal, silence, selection or delivery. Candidate-only fitting and activation still require separate decisions, and the existing train-and-activate command is not a shadow fitter.

This recommendation is not approval to build a runtime producer, add UI, collect new judgments, fit a model or activate serving.

## Later owner-selected producer (2026-10-24)

After this test-only contract qualification, the owner chose whole-bundle usefulness as the first production connection. The later [whole-bundle evidence producer](matrix-bundle-usefulness-evidence.md) uses explicit whole-bridge ratings and current all-project participation, while retaining the exact manifest, candidate-set, pair-anchor and unknown-feature boundaries qualified here. The earlier missing-edge and Stage2 proposal sections describe this instrument's original source boundary. They do not supersede the later owner decision.

That connection produces separate retained evidence only. It does not convert whole-bridge judgments into per-candidate relatedness labels, claim authoritative latest feedback, fit a model or activate serving. This document's test-only results and absence-preservation claims remain limited to the original instrument.
