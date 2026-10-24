---
mission_id: m-2823edae
---

# Refuse incompatible feature epochs before Matrix training

Status: local source qualification. Unchanged-source baselines, original matching controls and affected acceptance are closed. This document records qualification before the source commit; the private READY packet is authoritative for later commit and hook outcomes. This is not a main-integration or delivery claim.

## Trigger and mechanism

The Unicode lexical-fallback compatibility review found a pre-training admission gap separate from any tokenizer change. `ValidateTrainingCorpus` checks that each label has nonempty feature provenance, but the unchanged source does not require its `FeatureRevision` to equal `CurrentLinkFeatureRevision`. `fitLinkModel` stamps a constructed model with the current revision. Therefore an otherwise qualified corpus containing old, unknown or mixed nonempty feature epochs can enter fitting as though its feature values had current semantics.

This unit does not implement Unicode tokenization, change a feature epoch, alter feature values or improve language segmentation. It closes the shared admission boundary before any separately reviewed scoring or feature change. No fitting is needed to observe this defect.

## Closed unchanged-source evidence

The pure existing-API baseline constructs a qualified synthetic corpus: 120 unique pairs, eight projects, three providers, 60 cross-provider labels and balanced 60 related/60 unrelated labels. Its current-revision form passes. The four independent epoch cases change only revisions: old-only, mixed current/old, future-only and mixed current/future. Each is incorrectly admitted by both the validator and its inspector. The library baseline closes with 18 passing and five failing test identities: four independent failing cases plus their propagated failing parent. Those four cases contain eight intended failed assertions.

The private existing-Cobra baseline first proves current corpus readiness using its separately committed fixture: 120 pairs, eight projects, three providers, 120 cross-provider labels and balanced classes. A literal schema-2/current-revision active model is saved as a preservation witness; it is not fitted. The old-only and mixed cases append synthetic same-pair judgments through the existing writer and verify that the loader retains exactly 120 effective pairs with the requested incompatible revisions. Status incorrectly remains ready and omits the categorical training-blocked reason. This baseline closes with one passing current-healthy method and two failing methods, one intentional semantic assertion each.

Together these are six independent admission failures and ten intended failed assertions, represented by 19 passing and seven failing terminal test identities. The additional failing library parent is not an additional independent defect. Healthy current admission, prior error gates, private fixture delivery, existing JSON/model/capture fields and read-only status checks remain passing. Tests do not invoke the fitter, a training command, a provider or owner storage. Exact raw results and source/test hashes are retained in the evidence root.

## Narrow treatment and matching controls

The reviewed seven-line guard is applied only in `ValidateTrainingCorpus`. It compares nonempty revisions exactly with `CurrentLinkFeatureRevision` and refuses otherwise with the fixed message:

`training corpus contains a label with an unsupported feature revision`

The input revision is not echoed. Empty provenance keeps the existing missing-project/provider/feature reason. All existing refusal precedence stays intact: minimum size, invalid/duplicate pairs, required provenance, Cardem exclusion, provider-feature consistency and aggregate coverage/balance/contribution checks run as before. A mismatch is recorded during the existing pass and the new categorical refusal occurs only immediately before the former successful return. Unsupported corpora are not silently filtered to a compatible subset, case-normalized, relabeled or fitted.

`InspectTrainingCorpus` already calls that validator. Thus the same guard must make existing `corpus.ready` false with the same `blocked_reason`; labels and coverage counts remain factual. Existing `--learning-status` JSON/human output formats stay unchanged, and successful inspection still exits zero. The existing human `training blocked:` line carries the reason. A train-only guard would leave a false readiness claim and is insufficient.

`TrainLinkModel` already validates before optimization. On refusal the command cannot reach fitting or `SaveLinkModel`. This guard must not deactivate or rewrite an already-active valid model: model serving state and candidate-corpus readiness are distinct. The private status baseline protects the existing literal model and all unrelated status fields without running a training command.

MATCHING: the original frozen tests now pass with the reviewed guard: all 23 library identities passed, natural exit zero in 3.185 seconds, and all three existing-Cobra identities passed, natural exit zero in 34.991 seconds. These are the same identities and unchanged test bytes as the baseline, including healthy controls; no assertions were relaxed. Durations are observations of these synthetic command runs, not a latency guarantee. Final affected normal and race runs each passed the same 525 identities with two explicit opt-in cost controls skipped (527 identical identity/status tuples). The selected library methods exclude the two real-fitting tests; command training arguments occur only in malformed-action refusal controls. Vet, the private CLI build and the stable design-Mission guard passed. All stage groups were absent after natural return and source/test pins were unchanged. The two skipped controls are TestMatrixEmbeddingCacheSpaceSyntheticAllHitCost and TestMatrixFinalTopologySyntheticRebuildCost. Ordinary commit-hook receipts belong to the frozen READY evidence, not an inferred result here.

## History and compatibility limits

Retained effective historical judgments remain exportable through the unchanged exporter. Superseded physical rows remain subject to the existing bounded retention, while export reflects the loader's latest-per-pair judgments rather than every physical ledger line. The loader's existing normalized session-pair key and latest-judgment-wins behavior are unchanged across feature epochs. A later current judgment can supersede an old one in the loaded corpus while its earlier physical line remains; a later unsupported judgment can conversely block explicit training. Existing bounded ledger retention is unchanged. No ledger is rewritten, deleted, refeatured, bulk relabeled or automatically migrated by this unit.

The default label queue already excludes pairs with any prior judgment regardless of feature epoch. Therefore the guard does not offer automatic re-review of historical pairs or promise that opening the queue repairs an incompatible corpus. A future feature-epoch migration/review workflow requires a separate owner-reviewed design. An unsupported historical corpus becoming ineligible for explicit training is the intended compatibility effect, not automatic learning or activation.

Confidence: the unchanged-source admission gap, same-test matching fix and affected normal/race acceptance are qualified by synthetic runs. Source-commit and ordinary-hook outcomes are recorded separately after those steps complete; no outcome is inferred by this document. The status fixtures deliberately write and read a literal active synthetic model in their own private support directories; they are not model-I/O-free. No fitter or training/activation action ran; `--train-links` appeared only in malformed-action refusal controls. No owner model/store was read or changed. No owner transcript scan/rebuild, provider call, owner serving activation, Unicode improvement, main land, installation or push is claimed. Source work remains isolated and must stay SOURCE_READY-only while the peer delivery hold applies; any future documentation pin pass must use the exact integrated source hash, never a speculative restamp.
