---
mission_id: m-2823edae
---

# Final Matrix topology and compatible projection migration

## Trigger, evidence and mechanism

The October 23 knowledge-graph audit's P2 finding was reproduced with two
otherwise isolated synthetic sessions. Each was delivered two distinct allowed
file references through the actual persisted context-manifest writer. Attachment
correctly produced four file evidence edges and two shared-file relations, but
both nodes still had degree zero and separate communities. The graph generator
had annotated before attachment. Repeating a reference in another turn did not
increase support. Available-only and distinct-file opposites stayed isolated.
The unchanged baseline failed exactly the two sharing cases and the old cached
projection case; its other three cases passed.

The shared attachment path now annotates after all evidence relationships are
attached. Both combined and per-project graph builds use it. Standalone Generate
and BuildGraph keep their existing annotations. Applying an already-active model
only changes similarity weights, not topology, so it needs no further annotation.
No model is fitted, activated or implicitly promoted by this change.

## Declared topology contract

Degree remains **undirected multigraph incidence**, not the number of distinct
neighbors. Every retained valid edge contributes once to each endpoint; parallel
relationships count separately and a self-loop contributes twice. Two distinct
shared files therefore retain two weight-one relations and support sum two.
Repeated delivery records for the same normalized file reference are deduplicated.
No new edge identity or support schema is introduced.

Weak components use all retained relationship kinds without a weight cutoff.
An admitted weak similarity bridge connects components; it is not a topic-quality
certificate. Root flags remain lineage-only: similarity or file delivery cannot
invent a branch/handoff parent. Missing endpoints do not contribute. Reannotation
is idempotent; evidence attachment itself is not a replay-safe operation, so a
cached graph is never reattached. File evidence still means recorded delivery,
not proof of reading, editing or successful use.

## Migration: preserve valid handoff previews

The projection meaning advances from `delivered-files-v1` to
`delivered-files-final-topology-v2`; the inventory/parser schemas do not change.
Initial invalidation passed topology tests but would have regressed a valid
Matrix handoff preview after upgrade. A real synthetic `transition preview`
returned `preview_failed`: “Matrix projection does not match the current
inventory; refresh Matrix.” That route has no automatic refresh. Ordinary
model/effort selection is a different path and is not inherently blocked.

The central disk loader now recognizes **only** exact `delivered-files-v1` with
an inventory timestamp matching the retained projection. Its delivered-file
admission semantics are already current. It recalculates node degree/hub/community
from the existing edges and updates only the in-memory projection revision.
Edges, evidence, weights, scorer provenance, lineage roots and inventory are
preserved. There is no Generate, evidence reattachment, transcript access,
provider call, lock acquisition or disk write in this migration. Unknown, absent,
future or timestamp-mismatched old formats remain refused. Existing downstream
registry, identity, source-revalidation and review checks still apply.

The repair repeats in memory while the old bytes remain on disk. Persistence
waits for the existing ordinary global Matrix refresh: the global view runs a
cached read followed by a normal refresh; a fresh inventory refresh publishes
under the existing save lock. Explicit `sessions --graph --all --cached --json`
can read without publishing. Launch, status, stream and bridge preview do not
perform a normal refresh. Unsupported formats continue to require an explicit
Matrix refresh and are not silently treated as the known old format.

## Qualification and measured cost

Criteria and discriminating fixtures were recorded before each treatment. The
initial stale-annotation baseline and the separately approved migration baseline
are retained in `codex-matrix-final-topology-20261023` orchestration evidence.
The latter failed exact-old-version admission and a real bridge preview while
future, missing and mismatched-timestamp opposites passed. The original
invalidation-only test/cost instruments are preserved; their known-old-version
expectation was deliberately superseded after the coordinator approved compatible
in-memory migration, rather than weakening unknown-version refusals.

The synthetic cost fixture uses 500 distinct sessions, private support state and
absent transcript paths. Before mitigation, three inventory reconstructions took
905.253, 403.324 and 447.608 ms versus published cache hits of 2.382, 2.855 and
2.575 ms. Each reconstruction considered 124,750 lexical pairs with no embedding
callback, edges or evidence; this measured the discarded regeneration approach,
not the final repair. Final annotation-only repairs took 8.760, 3.478 and 6.395 ms; compatible hits
took 52.559, 4.087 and 4.575 ms in the same interleaved sequence. Earlier
matching measurements were 2.889/2.528/2.455 ms versus 2.818/2.972/2.573 ms.
Variation is retained; no cause or fixed latency is inferred. Pair counts in
these logs are retained scorer provenance, not work performed by the repair.
The final cost fixture has 499
synthetic retained edges, checks exact identities and annotations, and compares
three old-format repairs with compatible hits. It does not represent owner data,
provider speed, dense real graph evidence, or a latency guarantee. All measured
cached paths reported zero roots/files scanned and transcript parses. A
compatible projection was explicitly published outside timing between repair
and cache-hit arms; this does not claim migration automatically persists.

Final affected normal and race runs each passed the same 312 test identities
with one explicit opt-in cost-test skip: 113 full sessiongraph identities and
199 selected CLI Matrix/session/transition identities passed. The separate
opt-in cost test passed. Scoped vet and the private CLI build exited zero.
Raw observations, source hashes and both superseded instruments remain in the
source-ready packet; no timing threshold was used.

No serving activation, provider work, owner reindex, automatic learning, native
application build, installation or repository publication is included. Text/DOT
classification of shared-file display relationships is a separately observed
pre-existing caveat, not changed or claimed repaired here.
