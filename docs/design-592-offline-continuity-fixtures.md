---
mission_id: m-2823edae
---
# Offline Matrix continuity fixtures (queued item 4 of 4)

This supplements the approved design-592-matrix-training-before-cardem.md without
changing its corpus, promotion, holdout or GNN gates. The owner queued offline
continuity preparation on 2026-10-04, after messaging history, reliability reports
and handbook acceptance.

Use synthetic non-Cardem identities to create deterministic fixtures for
same-provider model changes, cross-provider handoffs, cross-project retrieval,
default/named Profiles, duplicate session strings in different namespaces,
superseded decisions, insufficient evidence and privacy-excluded context. Include
known-relevant, known-unrelated, stale and unauthorized controls. A fixture may
prove identity isolation or refusal behavior; it cannot establish real-user
continuity or learned retrieval quality.

First inventory and reuse current TransitionPlan/Matrix contracts. Freeze exact
expected selections/refusals and manifests before execution; exercise the real
local retrieval/transition pipeline and record per-criterion results. Preserve
requested versus resolved route attribution. No hosted model turns, training,
label invention, corpus expansion, GNN activation or Cardem ingestion occurs in
this slice. Do not edit another lane's live transition/chat implementation without
coordination. Promotion and the blind Cardem trial retain their existing owner
validation/go-ahead requirements.

Acceptance: reproducible fixture IDs and results, deterministic manifests,
provider/Profile identity controls that distinguish actual reuse from coincident
strings, supersession and privacy negative controls, and explicit limits. Update
the Mission with evidence and leave real labeling/training/Cardem tasks pending.

## Implemented offline fixture slice — 2026-10-04

The frozen contract lives in `internal/continuityfixtures/testdata/manifest.json`;
criteria precede both samples in `PREREGISTRATION.md`, with the earlier API-only
manifest digest retained. `RESULTS.json` records every criterion's independent
expected and observed values plus its verdict and manifest digest.

Twenty-two cases exercise the real local APIs: model and effort native resume;
provider/Profile/project continuation vs browse; missing Profile, Incognito and
Strict posture, blocked preflight, tombstoned and unproven sessions; provider/
Profile-scoped Matrix IDs; current vs superseded memory, cross-project positive
retrieval and unrelated/project-excluded negative controls; and allowed, denied,
stale and empty bridge evidence. Caller-supplied resolved model/effort cannot
be promoted to provider fact, and a reviewed draft cannot claim delivery.

The initial API-only sample passed 22/22. Review identified that memory and
bridge controls were separate; a revised criterion was frozen before rerunning.
The integrated revision feeds the actual `memory.Search` result into the
provenance-bearing BridgePreview/RenderReviewedBridge chain. It observes the
current decision in allowed payloads, excludes the superseded protocol, and
produces empty payloads for denied/stale cases. This names treatment delivery
through the local API, not merely a plausible output shape.

The integrated revision passed 22/22 and repeated with byte-identical result
JSON. Manifest SHA-256: `b26eabba41730580a3d3ede30df277447a6d1e927a6ebacc71a45da92a8fe148`.
Memory, sessiongraph, TransitionPlan and the fixture package passed scoped race
checks; full Go/e2e and vet pass before landing. Only test code, synthetic
artifacts, this companion spec and the roadmap change. The approved parent
design body is unchanged; no production retrieval/transition code, installed
artifact, model worker, scorer, account or website was modified.

Confidence: deterministic local contract behavior on explicit inputs is proven.
Provider transcript ingestion, semantic/learned retrieval quality, actual
model continuity and performance at real corpus scale are not measured here.
These fixtures are not new operator judgments or training examples. Tasks for
real non-Cardem corpus collection, grouped learned-scorer promotion, a GNN
go/no-go decision and the untouched blind Cardem trial remain pending.
