---
mission_id: m-2823edae
---

# Graph-wide base similarity observations in transitions

Status: source-qualified on private synthetic fixtures; integration and delivery are reported separately in the evidence packet.

## Trigger and source evidence

The knowledge-graph campaign established explicit similarity provenance on fresh internal Matrix graphs. `sessiongraph.GenerateWithOptions` distinguishes actual cosine pairs, lexical pairs, item-local fallback and skipped lexical pairs. The transition adapter's existing `transitionScorer`, however, derives its legacy deterministic or learned labels from edge overlays and otherwise returns `matrix-deterministic-v1`; it does not carry `Graph.Scorer` forward. Thus an all-cosine, mixed or all-lexical base graph can lose that distinction in transition audit records. This source finding does not establish that any owner's historical transition was affected, that a selected candidate used a particular scorer, or that a provider was contacted.

## Preregistered evidence and retained invalid instrument

Before product changes, the baseline generated synthetic all-cosine, mixed and all-lexical graphs with actual scoring counts, then pass private source identity, Matrix compatibility, preview, privacy, selection and review preconditions before checking the missing additive metadata. A nil-scorer legacy opposite and learned-overlay separation remain controls. Merely obtaining expected-looking JSON is insufficient.

Baseline R1 is **INSTRUMENT_INVALID**, not a product RED: five methods failed their initial preview preconditions, with zero intended missing-metadata failures. A bounded content-free diagnostic showed the fake Codex provider home canonicalized differently after its directory was created; the project identity stayed the same while the registry identity changed. The fixture had snapshotted the provider home before `.codex` existed, so later directory creation changed `/var` path resolution. Product source remained unchanged. R2 precreates the private provider roots before taking identity, then asserts a fresh registry witness before preview. The original R1 source/results and diagnostic are retained in `codex-matrix-transition-similarity-20261023`; the correction changes only the fixture, not admission assertions or product policy.

Corrected baseline R2 completed naturally with four intended failing methods, twelve missing-observation assertions and one healthy legacy pass. All preview, source, privacy, selection and reviewed-payload preconditions passed before the intended assertions. Its frozen test bytes are retained unchanged in the matching candidate.

## Mechanism and narrow change

An optional shared `MatrixSimilarityObservation` carries only bounded scalar graph-wide BASE similarity fields: schema1; scope `graph_build`; state `recorded`, `legacy_unknown` or `invalid_recorded`; the explicitly admitted algorithm revision or `unknown`; closed configured, attempted and effective backend names; and nonnegative cosine, lexical, fallback and skipped-lexical pair counts. These describe the source graph build as a whole. They are not scores for selected bridge candidates, provider-request counts, model identity, runtime attestation, health or training quality.

The new source snapshot adapter copies only those selected fields. Raw backend/model descriptors, endpoint/helper values, failure maps, private errors, identities and namespace hashes are excluded. Nil source scorer provenance is explicitly `legacy_unknown` for a newly constructed observation. Unsupported or inconsistent recorded source metadata becomes closed `invalid_recorded` unknown metadata; it does not cause a new error, refusal, grant, rank change or graph mutation. Unknown-state zero counters mean counts are not asserted, not that zero pairs were measured.

The source snapshot carries the optional value through `Plan.Matrix`, bridge preview and reviewed context manifest transition metadata. One fixed-shape object is added per artifact, not per candidate. Existing manifest size limits continue to apply; selected payload text and its delivery budgets are unchanged. Existing transition `ScorerKind`, `ScorerVersion`, fallback version, edge `ScoreSource`, selection, scores and per-candidate `Retrieval.Ranker` keep their meanings and decisions. A learned edge overlay stays separate from the base graph's cosine/lexical observation. This unit does not relabel a learned transition as deterministic, infer actual provider weights or make the graph-wide observation a selected-candidate explanation.

## Copying, integrity and compatibility

The source adapter and new-plan construction each normalize at their explicit construction boundary against the closed contract. Existing hashed plan -> preview -> manifest propagation uses independent plain value copies without normalization. Do not canonicalize arbitrary incoming hashed metadata before its existing integrity guard: doing so could erase a tampered field. No custom JSON marshal/unmarshal behavior is introduced. Incoming JSON continues to use ordinary typed decoding, without new advisory-field coercion.

Absent fields in older plans, previews and manifests stay nil and omitted. They are not populated on read, so old JSON and digest/review behavior remain compatible. An explicitly new observation of missing graph provenance is distinct from old absence. New observation fields participate in the existing plan/preview revision hashes; changing metadata without the corresponding valid bound revisions must be refused by the unchanged integrity mechanism. Independent value copies isolate source-to-new-plan, plan-to-preview, plan-to-manifest and sealed-delivery emission boundaries. Generic Go value copies of a Plan are not universally deep copies; this unit makes no such guarantee.

Hashes are integrity checks, not signatures or provenance authentication. These controls refuse metadata edits without matching bound revisions. They do not establish authenticity against a caller that rewrites an artifact and every self-computed revision. Graph-wide observations from new source construction are closed; the unit does not certify arbitrary caller-authored historical artifacts.

The adapter reads the already admitted compatible graph projection. It adds no refresh, transcript scan, backend execution or new source authority. It does not change any similarity, feature, projection/evidence or capture `ProductFeatureRevision`; no stored capture/feedback ledger is rewritten. Existing transition routing, privacy authority and model activation rules are unchanged.

## Validation status and confidence

- Source omission: established by the existing graph/scorer and transition adapter code.
- Baseline R1: invalid fixture identity; convicted and retained, zero intended metadata failures.
- Corrected baseline R2: four intended failing methods, twelve missing-field assertions, one healthy pass; no invalid preconditions.
- Shared contract/adapter/propagation sample: 66 passing test/subtest identities, including all five original baseline methods.
- Actual CLI plan/preview/review/manifest, nil legacy compatibility, malformed source privacy, defensive copies and metadata-tamper controls passed. A separate actual delivery-sealing sample passed five method/subtest identities, including three metadata-only tamper opposites.
- Affected normal/race passed the same 978 test/subtest identities per mode, with four explicit skips (two platform-only opposite controls and two opt-in cost tests) and zero failures. The selected end-to-end/design checks passed 64 identities. Vet and a private CLI build passed. All stages closed naturally, source pins stayed exact, and owned process groups were absent. Reviewed docs/freshness gates are recorded separately after the source commit.

No provider, owner transcript/index/capture inspection, fitting, activation, generated summary, native build, install, public schema regeneration or live routing change is part of this unit. The owner's incidence and practical benefit remain unmeasured. The evidence packet retains raw results, exact identities, source pins and independent grades, including the invalid first instrument.
