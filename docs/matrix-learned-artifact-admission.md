---
mission_id: m-2823edae
---

# Matrix learned-artifact admission

## Trigger and observed mechanism

The October 23 knowledge-graph audit found that `LoadLinkModel` decoded any
JSON-shaped model and `ApplyActiveModel` mainly checked `Active`. `Score` silently
ignored absent weights and ignored weights beyond the current feature vector.
Consequently a schema1/two-weight fixture, an unknown feature revision, or an
unusable version could be presented as a learned scorer under today's seven-slot
feature interpretation. This unit addresses that compatibility boundary only.

## Admission contract

An active artifact needs schema2, the exact `CurrentLinkFeatureRevision`, exactly
seven finite weights (the current feature vector including its intercept), and a
nonblank version with no control characters or surrounding whitespace. A valid
artifact reranks only existing similarity edges, preserving their baseline and
version provenance. The version is an identifier, not cryptographic attestation
of its evaluation or training data.

Loading an incompatible active artifact returns a visible error. Applying it
leaves the deterministic input graph unchanged and never rewrites the artifact.
Saving an incompatible active model refuses before replacing a current artifact.
Newly fitted models bind their feature revision at construction; training counts,
held-out checks, activation decisions, and persistence triggers do not change.

Inactive legacy artifacts remain readable. Explicit rollback reads the stored
JSON without activation admission, sets `Active=false`, and persists the decoded
model without inventing a feature revision or padding/truncating its weights.
As before, this is a typed JSON round-trip, not byte-preserving archival storage
for unknown JSON fields. This is
not migration. The old schema1/two-weight active compatibility fixture is narrowed
explicitly: its healthy activation assertions use a current artifact; a separate
legacy control requires refusal plus evidence-preserving rollback.

## Qualification

On unchanged production source `afcb06ef`, the raw-map control run completed
naturally with 24 terminal TestIDs: 16 FAIL and 8 PASS, counting parent summaries.
The failures named incompatible active artifacts changing deterministic scores,
invalid saves replacing a valid artifact, and the legacy active reinterpretation.
The current/inactive and existing malformed/nonfinite safeguards passed.

After the bounded repair, all original 24 identities plus one supplemental
producer round-trip passed (25 PASS, zero FAIL/SKIP; 2.533 seconds). The producer
control reuses the pre-existing synthetic `TrainLinkModel` fixture, never the
owner's feedback store. Whole-package normal and race runs each completed with
the same 73 terminal TestIDs, all PASS and zero FAIL/SKIP (2.819 and 9.347 seconds).
Narrow `go vet` and `go build` also passed. Each receipt retained exact source
hashes and natural process-group closure without a timeout or signal.

The preregistered raw-map fixtures compiled against the unchanged source. They
cover incompatible schema/revision/dimension/version, valid current activation,
inactive and non-similarity opposites, unchanged bytes on refusal, invalid-save
no-overwrite, and legacy rollback. Missing/malformed/out-of-range numeric JSON and
NaN/infinite save controls are existing safeguards, not newly discovered defects.
Raw TestID output and source pins are retained in the private
`codex-matrix-model-admission-20261023` evidence packet.

## Limits

Admission does not attest model quality, corpus provenance, evaluation binding,
artifact authenticity, or filesystem containment. It does not bound file size or
total memory. It does not fix the unused time-proximity feature or train anything.
The live Load/Apply path is covered; historical serialized graph projections are
unchanged, so this is not a global rollback or cache-invalidation guarantee.
