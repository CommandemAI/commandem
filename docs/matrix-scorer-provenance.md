---
mission_id: m-2823edae
---

# Matrix similarity provenance and local fallback

The knowledge-graph audit found that one failed embedding changed the scorer for
an entire graph build. `Generate` stopped requesting vectors at the first error
and discarded previously usable vectors. All pairs then used lexical scoring
at 0.18 instead of cosine scoring at 0.55. Separate malformed-vector controls
showed that NaN and infinite values could produce NaN edges and fail JSON
encoding.

The unchanged-source baseline used three synthetic summaries with no meaningful
word overlap. Two supplied vectors were identical; the third was orthogonal or
unavailable. Healthy semantic scoring produced exactly one link, while the
nil-embedding opposite produced none. With an unrelated error first, middle or
last, the healthy link disappeared; the first two placements also skipped later
callbacks. Nonfinite vectors produced unrelated nonfinite edges and JSON
failures. Seven healthy leaves and six intended failing leaves qualified both
mechanisms. The raw result includes parent-test failures separately.

The repair requests each item's embedding once. Errors, empty vectors,
nonfinite components and zero norms make only that item unavailable. A pair
uses cosine only when both vectors are usable and have equal dimensions;
otherwise that pair follows the existing lexical path. Different vector
dimensions do not establish an order-dependent global dimension. Existing
thresholds, IDF weighting, lexical boilerplate exclusions, lineage, annotation
and later learned-model scoring remain unchanged.

`Generate` retains its historical JSON shape for existing callers. The additive
`GenerateWithOptions` entry point reports `Graph.scorer`; the sessions caller
uses it. Healthy legacy output is checked against fixed JSON examples and the
equivalent new entry point with its provenance removed.

The scorer record distinguishes:

| Field | Meaning |
| --- | --- |
| `revision` | Similarity algorithm and local-fallback revision, not an embedding-model version. |
| `configured_backend` | Scoring path configured at the graph boundary: embedding cosine or lexical weighted Jaccard. |
| `attempted_backend` | Primary path attempted; an actual embedding callback attempt counts even when no pair exists. |
| `effective_backend` | Actual pair-scoring method: cosine, lexical, mixed, or not scored. |
| `embedding_backend` | Caller-supplied actual backend/model/revision identity; missing evidence stays explicitly unknown. |
| `embedding_callback_attempts` | Calls to the supplied callback, which may be served by an embedding cache. These are not provider calls. |
| `usable_embeddings` | Items whose returned vectors passed validation. |
| `item_failure_causes` | Item counts using closed codes: embedding error, empty vector, nonfinite vector or zero norm. |
| `cosine_pairs`, `lexical_pairs` | Pairs actually scored, including scores below the edge threshold. |
| `fallback_pairs`, `pair_fallback_causes` | Configured semantic pairs scored lexically because an item was unavailable or dimensions differed. |
| `skipped_lexical_pairs` | Pairs omitted by the existing lexical boilerplate guard, not claimed as scored. |

An ordinary lexical build is not reported as an embedding failure. A mixed
build can therefore account for one cosine pair and two lexical fallbacks even
when only the cosine pair becomes an edge. Raw errors, summaries, endpoint
strings and helper paths are not copied into failure diagnostics.

The current memory callback does not expose verified runtime/model identity,
so the sessions caller leaves those descriptor fields unknown. Environment
aliases and URLs are not evidence of a model revision. Existing cache hit/miss
statistics remain separate. Cache validation and embedding namespace policy
are outside this unit; an invalid cached vector can still be a cache hit that
the graph subsequently rejects.

Scorer metadata lives on the graph rather than the replaceable build statistics.
A cached projection retains the provenance of its original scoring operation;
reading it does not claim to rescore pairs. Legacy projections without metadata
remain unknown. This change does not force an owner reindex or rewrite cached
graphs. Normal uncached refreshes produce the new record.

All controls use synthetic callbacks or explicitly disabled embedding runtime.
They qualify software behavior, not semantic accuracy, real provider availability,
training, model promotion or activation. Focused matching, race, caller/JSON,
vet, contract and build acceptance are recorded in the accompanying READY packet.
Integration and any installation remain the coordinator's responsibility.
