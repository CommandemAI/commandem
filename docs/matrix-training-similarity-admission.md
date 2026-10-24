---
mission_id: m-2823edae
---

# Training-corpus similarity admission

Status: source qualification before the ordinary commit, 2026-10-24. Matching and focused affected normal/race checks passed. Later READY receipts record ordinary hooks, commit, integration and delivery; those results are outside this qualification snapshot. No model fitting or activation command is part of this unit.

## Trigger and mechanism

The knowledge-graph campaign is repairing the contracts that a useful learning pipeline depends on. Source inspection found that `internal/sessiongraph/learning.go` enforced a similarity range only when writing a new judgment: `validateLinkFeedback` refuses finite values below zero or above one. `LoadLinkFeedback` decodes existing JSON rows, normalizes pair order and keeps the latest judgment for each pair; it does not re-run that writer validation. `ValidateTrainingCorpus`, shared by corpus inspection and explicit training, checked identity, provenance, feature epoch and corpus coverage but not the supplied Similarity number.

Consequently an otherwise-qualified persisted private corpus could contain a decodable out-of-range value and still be reported ready by `sessions --learning-status`. This does not establish that the owner's data contains such a row. The decoder cannot represent NaN or infinity in ordinary JSON: those are separate pure-Go API controls, not claims about persisted JSON acceptance.

## Qualified baseline

The root reports a natural unchanged-source run with exit 1 in 65.783 seconds. It produced 34 terminal test identities: 25 PASS and 9 FAIL, no skips. Seven independent intended failures were observed: below-zero and above-one pure corpus admission, three nonfinite pure API inputs, and two real learning-status cases using finite out-of-range persisted JSON. The other two failed identities were parent-method propagation, not additional defects. Fixture admission, compilation, bounds, source pins and owned-process closure were qualified; no fixture error or deadline failure supplied the semantic verdict.

Each command fixture first created a current-feature qualified corpus through the existing writer: exactly 120 effective rows, eight projects, three providers, 120 cross-provider rows and balanced 60/60 classes. It observed the old writer refuse an invalid finite row without changing bytes, then deliberately persisted one otherwise-identical valid JSON row directly inside its private support directory. Readback proved exactly one numeric change and no discarded row. The inspector, JSON and human status paths then falsely reported that corpus ready. The model path started absent and remained absent; this is absence preservation, not a test of a preexisting active model.

Healthy similarity zero, one, midpoint and negative zero passed. Eighteen prior-refusal controls, including old-only and mixed unsupported feature epochs, passed with their existing diagnostics. Pure NaN immutability was checked by float bits plus a separate comparison of all other fields; direct NaN equality was not used.

## Bounded change

The shared validator accumulates an invalid-similarity observation during `ValidateTrainingCorpus`'s existing scan, using the finite inclusive range [0,1]. After all existing refusal paths, including the unsupported-feature-epoch refusal, it returns the fixed categorical reason:

```text
training corpus contains a label with invalid similarity
```

The new numeric refusal is intentionally lowest priority. Existing identity, provenance, held-out-project, coverage, balance, contribution and epoch diagnostics retain precedence. Raw numeric values, session identities and project paths are not added to this diagnostic.

The same shared admission feeds `InspectTrainingCorpus` and the existing human/JSON learning-status output. No new flag, alert, capture policy, label vocabulary, corpus version or scorer feature revision is introduced. Invalid rows remain in the existing ledger for inspection: the loader must not silently filter, deduplicate differently, repair or rewrite them. Current writer policy, model admission and the meaning of existing status fields remain unchanged.

TimeProximity has a separate semantics question and is not assigned a new range by this unit. Similarity validation is not permission to reinterpret other features or to train a model.

## Matching qualification and limits

The unchanged baseline methods passed after the minimal guard: 34 PASS, no failures or skips, natural exit 0 in 24.685 seconds. Independent raw JSON review confirmed all 34 terminal identities. The original seven intended leaf failures became green without changing baseline assertions.

The root reports focused affected normal and race runs each passing the same 72 terminal identity/status tuples, with no failures or skips. All 34 matching identities were included. Existing corpus, writer batch, feedback deduplication, export, label-queue, feature-epoch and learning-status controls stayed green. Scoped vet and a private CLI build exited 0; source pins stayed unchanged and all owned execution groups closed naturally. The affected filter deliberately excluded both trainer tests rather than execute the full sessiongraph suite.

The new command tests preserve initially absent pair-model state. Some affected preexisting readiness tests create and inspect literal synthetic active-model artifacts in their own private directories; they do not call a trainer or an activation command. Their fixture writes are not owner-model changes. Ordinary hooks, coherent commit, integration and delivery are recorded separately in later READY receipts.

No `TrainLinkModel`, `--train-links`, fitter, provider or embedding call, owner-corpus scan, owner-model write, serving activation command, native test or installation is part of these controls. A ready corpus does not demonstrate usefulness; this repair only makes eligibility truthful and prevents an invalid supplied feature from passing the shared gate. It does not connect automatic learning or change current rankings.

Evidence: local orchestration packet `codex-matrix-similarity-admission-20261024`, including the preregistered opposites, original failures, source freezes and subsequent grades.
