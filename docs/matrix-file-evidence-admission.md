# Matrix file evidence admission

## Trigger and observed mechanism

The October 23 knowledge-graph audit found that `attachSessionEvidence` accepted
any context-manifest entry with a file reference. `contextmanifest.ProjectEntries`
explicitly records discoverable guidance as `available`, with provider loading
unknown. The graph nevertheless converted it to observed file evidence and a
`shared-file` relation; `sessiongraph.FeaturesForPair` consumed that as
`SharedFile` learning input.

An unchanged-source, private-fixture run through the actual manifest writer and
graph attachment reproduced the defect. Twelve independent conditions each
produced two observed file edges, one shared-file edge and a true SharedFile
feature when none was justified. These included real `ProjectEntries` output,
candidate/unknown states, denied or unknown permissions and an explicit
exclusion. All 36 failures were those three unsupported claims. Delivery,
later-delivery, Profile identity and invalid-reference controls remained healthy.

## Narrow contract

A manifest file entry participates in file evidence only when its state is
exactly `delivered`, its permission is exactly `allowed`, and it has no nonblank
exclusion. Existing file-kind and nonblank-reference checks still apply.
Unknown and legacy missing fields do not acquire stronger meaning by default.
There is no currently defined `observed` file-state producer to admit implicitly.

The context edge and original manifest remain available for inspection.
Discoverability is retained there, rather than promoted into a new file-use
claim. A later delivered entry for the same reference remains eligible; an
earlier available entry cannot suppress it. Existing provider, Profile, project
and ambiguous-native-session joining rules are unchanged.

Here, observed file evidence means **recorded delivery of a file reference or
file context**. It does not establish that a provider read, touched, edited or
successfully used the file. Current project-guidance producers record
availability; the delivered-file fixtures validate interpretation of an explicit
delivery record, not new provider file-read instrumentation.

## Cached graph compatibility

A materialized Matrix projection bypasses attachment on the cached-only path.
An old projection can therefore retain the unsupported edges even after the
entry predicate is repaired. Projection evidence semantics need their own
revision, `delivered-files-v1`. Rejecting an absent or unrecognized revision preserves
the independent source inventory and reconstructs the graph from that inventory,
without reparsing or scanning provider transcripts. The inventory schema and
parser revisions do not change for this evidence-only correction.

This invalidation happens centrally in `loadMatrixIndex`, so direct consumers
such as transition scorer provenance, bridge candidates and handback cannot
bypass the compatibility check. `cachedMatrixProjection` also keeps its guard
for in-memory callers. The loader clears only the incompatible projection;
compatible inventory entries, deletion tombstones and identity stay intact.

## Verification and limits

The baseline completed naturally in 44.050 seconds: 21 exact test identities,
8 pass and 13 fail (12 rejected cases plus their table parent), zero skips.
Private raw output and source hashes are retained in
`codex-matrix-file-evidence-20261023/baseline-r1` under orchestration evidence.
The independent old-projection-reader baseline completed naturally in 43.720
seconds: its existing current-projection control passed, while absent and
unsupported-future revisions each failed admission and cached-only reconstruction
assertions (three failed identities including the table parent). The retained
inventory and no-transcript-scan controls remained healthy. This second baseline
ran with the new delivery predicate but the unchanged projection reader, so it
isolates the bypass. Raw output is in `projection-baseline-r1` in the same packet.
The initial helper-only repair passed 27 matching identities but missed direct
index consumers. A preregistered follow-through then reproduced that omission:
absent and unknown revisions each failed only the disk-loaded-projection-present
assertion, while both healthy controls and inventory/tombstone preservation
passed. That run completed naturally in 38.850 seconds; its two failing leaves
and table parent are retained in `loader-gap-baseline-r1`. The central loader
check addresses this separately convicted gap.
The final matching run completed naturally in 35.786 seconds with all 31 exact
identities passing. The affected normal and race runs each passed the same 137
identities (57 CLI Matrix/session/transition controls and 80 context-manifest
and session-graph controls), with zero failures or skips. Scoped vet and a
private CLI build also exited zero. Each phase retained raw output, source
hashes and natural process-group closure in the same evidence packet. This is
source qualification; no install, provider call or live-data training occurred.

This unit does not add training, change similarity scoring or training/promotion
thresholds, discover provider-owned file activity, certify manifest authenticity,
repair topology annotations or prove arbitrary concurrent cache freshness.
Removing unsupported relations and SharedFile features can change graph and
ranker inputs. The unit removes that unsupported positive signal from freshly
interpreted manifests and versions the corresponding materialized graph meaning.

## Later topology follow-through, 2026-10-23

The admission unit above deliberately did not repair topology annotations.
[Final Matrix topology](matrix-final-topology.md) addresses that separate gap.
Its current projection meaning is `delivered-files-final-topology-v2`. Exact
`delivered-files-v1` projections with a matching inventory timestamp are repaired
in memory from their retained edges without rewriting evidence or disk bytes.
Absent/unknown/future and stale old revisions stay refused. Ordinary global
Matrix refresh persists the new projection; read-only compatible migration does
not trigger transcript rescanning, provider work or model training.
