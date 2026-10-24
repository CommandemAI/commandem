---
mission_id: m-2823edae
---

# Ordinary-use Matrix learning readiness

## Trigger and evidence

The owner expected the knowledge graph to learn from ordinary use. Previously, `sessions --learning-status` reported manual session-pair corpus readiness and the current link model without stating whether ordinary-use capture feeds that training path. A ready corpus or active model could therefore look like a connected automatic-learning pipeline.

Source inspection shows two separate systems. Prepare, review and delivery hooks can record pre-outcome metadata for explicitly participating projects, subject to the existing Matrix-bridge admission gate. Recording is best effort, output comes first, and one recorder has a bounded caller wait. Delivery metadata is not a usefulness label. Separately, explicit `--train-links` validates human pair judgments and held-out metrics, fits a local linear logistic link scorer, marks the accepted model active and saves it. It trains and activates; it is neither candidate-only fitting nor a GNN.

At the original disclosure revision, there was no implemented connection from those capture records to a usefulness-label producer, candidate fitter or automatic promotion loop. This is a source-capability finding, not an inspection of project settings, owner captures, external jobs or the installed application.

## Original disclosure contract

At that original revision, successful learning-status JSON added `ordinary_use_pipeline`, with schema version 1 and scope `implementation_capability`. Its fixed fields disclose `not_connected`, explicit-project-opt-in best-effort recorder support, the three unimplemented capture-connected stages, explicit mode `train_and_activate` and model family `linear_logistic_link_scorer`. The original human output was:

```text
Ordinary-use learning: not connected (explicit project opt-in capture, best effort).
Note: capture records are not usefulness labels; --train-links trains and activates the local linear logistic link scorer.
```

The helper reads no store, configuration, registry, provider, clock or model. It infers neither project participation nor capture health. Existing `labels`, `minimum_labels`, `corpus`, `model` and `refresh_attempts` keep their meanings. Existing human headers, model-admission errors, error precedence and return codes are unchanged. This additive disclosure initiates no training, activation or Matrix refresh and neither reads nor mutates capture state. Normal command startup remains unchanged; this unit does not claim that the whole CLI startup is free of existing side effects.

The fixed capability description must change with any future implementation of its missing stages. It is not an alert, runtime probe or model-quality judgment. No new flag, capture policy, health warning or permission is added.

## Qualification

Criteria preceded execution. At unchanged source `ffc3e544`, private command fixtures established empty state, a qualified synthetic 120-pair human-judgment corpus, that corpus with a valid synthetic active-model file, and human output. No fitting or activation command constructed these fixtures. All existing data and admission preconditions passed before four intended missing-disclosure failures. A malformed-model refusal passed as the healthy opposite. The baseline naturally exited 1 in 27.812502 seconds without drift or deadline.

The same five methods passed after treatment in 27.627667 seconds. Their formatted test bytes remained SHA-256 `b1f4335f69a997fe58e42a6febf4ba35bca06a31a57d725618b317f263742232`. Fixtures compare the old JSON values and private file inventories; these prove preserved data and no state creation or mutation. The no-new-read claim additionally rests on the pure helper and narrow call-site source review.

Affected normal and race runs passed the same 210 unique test identities with no skips or failures. These include existing capture-status, refresh-ledger, golden and contract controls. Vet, a private CLI build and the stable Mission-ID documentation guard passed. No full suite, provider call, owner-store scan, fitting command or serving activation ran. Exact commands, timing, source pins and independent grades are retained in `codex-matrix-learning-readiness-20261023` outside the repository.

## Handoff boundary

This bounded child is qualified for a coherent source-ready handoff. Main integration, installation and push remain held for the peer-owned auth delivery. Global documentation source and freshness pins deliberately remain unchanged until a future reviewed pass against the exact integrated source hash. The existing sessions contract review is included in the handoff packet. Normal commit-hook results are recorded after the commit in its external READY packet.

This unit does not connect the automatic learning loop, certify capture quality, train a GNN, improve scores or demonstrate a running-build change. Parent Mission and original learning tasks remain open.

## Subsequent whole-bundle evidence connection (2026-10-24)

The owner subsequently selected whole-bundle usefulness. The source implementation now connects an explicit Useful/Distracting/Stale whole-bridge rating to its exact retained prepared/reviewed/delivered chain after revalidating current explicit participation for the destination and every offered source project, including unselected entries. Output comes first and the existing one-in-flight recorder remains best effort. Missing/revoked metadata skips only optional evidence, without a new alert or refusal of the rating. See [the bounded producer contract](matrix-bundle-usefulness-evidence.md) for qualification and limits.

The capability helper now names `implemented_explicit_bundle_usefulness_evidence_only` and the distinct `delivered_bridge_usefulness_v1` target. Its `not_connected` state describes the still-incomplete end-to-end pipeline: candidate fitting and automatic promotion remain unimplemented. The helper itself remains a pure capability description; the separate `bundle_usefulness` status object reads bounded retained evidence and reports absent/incomplete state and observation counts. Those counts are nonexhaustive history, not current rating state or a training dataset. A re-rating or current-policy observation can create an immutable row without authorizing a model update.

Human output now distinguishes the partial connection explicitly:

```text
Ordinary-use learning: not connected end to end (explicit project opt-in capture, best effort).
Whole-bundle usefulness evidence: connected for explicit ratings; candidate fitting and promotion are not implemented.
Note: retained observations are not a training dataset; --train-links trains and activates the local linear logistic link scorer.
```

The separate pair-relatedness corpus and explicit train-and-activate behavior retain their meanings. The original qualification and handoff records above remain historical evidence; they are not a claim that the later producer was delivered in that earlier unit or that an installed process contains it.
