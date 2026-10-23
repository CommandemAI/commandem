---
mission_id: m-2823edae
---

# Memory scorer provenance validation

Trigger: the Matrix knowledge-graph audit identified configured embedding
capability being recorded as delivered semantic retrieval. This slice changes
provenance only; ranking, scope, privacy exclusions and model policy stay fixed.

## Criteria registered before the sample

Run only `TestMemorySeedTraceReportsEffectiveRanker` initially. Its synthetic
store, preferences, registry and home resolve inside `t.TempDir`. Its only HTTP
target is an `httptest` loopback server. No provider, native app, owner history,
reindex, training, installation or model activation is involved.

The two stored lessons deliberately disagree about relevance: the semantic
lesson has no query-word overlap and vector `[1,0]`; the lexical lesson contains
the query words and vector `[0,1]`. No embedding is requested while recording
the fixtures. Each search must make exactly one request to the fake endpoint,
with the synthetic query and configured fixture model, proving delivery.

| Arm | Required winner | Required effective ranker |
| --- | --- | --- |
| Healthy query vector `[1,0]` | Semantic lesson | `embedding` |
| Query embedding HTTP failure | Lexical lesson | `term-overlap` |
| Empty query embedding | Lexical lesson | `term-overlap` |

The instrument is broken if the winners do not differ, a request is absent or
contains unexpected input, fixture writes call the backend, or production
preferences/registry/store paths escape the temporary root. Such a failure is
not an accepted red baseline. Before production changes, healthy ranking and
label must pass, while both fallback arms must fail only because their label
incorrectly says `embedding`. The after-change verdict requires all arms pass
with the same winners and request counts. An additional consumer assertion will
check that persisted retrieval metadata uses the effective label and bounded
fallback codes, without raw backend response, endpoint or credentials.

This is a bounded regression check, not an accuracy benchmark or a claim about
the owner's corpus. No full-scale experiment is authorized by this sample.

## Baseline verdict

At unchanged production source `afcb06ef`, the qualified sample passed healthy
semantic selection and failed exactly the two fallback ranker assertions:
`term-overlap` ranking was reported as `embedding`. All three winner assertions
and exact one-query-request delivery assertions passed. The process exited
naturally with code 1. This qualifies the source mechanism before its repair.

An earlier run showed the same semantic result but emitted lock warnings because
the fixture had not precreated its private state directory. The fixture was
corrected and the sample repeated without warnings before production edits.
Both original runs, exit codes and source pins are retained byte-for-byte under
the authorized local evidence root's `consumer-baseline` child. The qualified
pre-change test and preregistration are retained there too.

The HTTP adapter rejects an empty response vector as an embedding error, so
both consumer fallback arms must report `query_embedding_failed`. The separate
core fake-function control covers a successful empty-vector return and its
`empty_query_embedding` reason. This distinction preserves existing behavior.

## Additional after-change controls

The unchanged three-arm baseline assertions remain required. The consumer test
also adds a zero-query-vector arm: existing cosine behavior produces no results,
but the capture must retain its embedding-branch trace without fabricating a
seed or manifest entries. For nonempty seeds, write and read the real context
manifest and check its effective ranker and complete bounded trace. Its raw JSON
must exclude the fake endpoint, configured model name and backend error body.

`TestRetrievalRankingTraceJSONCompatibility` independently checks that legacy
retrieval JSON retains its ranker and omits the new optional trace, while a
present trace preserves an explicit `attempted=false` through JSON roundtrip.
The new trace describes the existing hybrid embedding ranking branch; it does
not claim every returned lesson received a cosine score or that a provider
request occurred. Model revision is explicitly unknown.

## Targeted after-change verdict

The targeted consumer run exited naturally with code 0: three command-package
tests passed, including all four ranking-control subcases, and the independent
context-manifest JSON compatibility test passed. The original three baseline
arms retained their winner and exact one-query-request checks. Healthy retrieval
selected the semantic lesson and reported `embedding`; both fallback arms
selected the lexical lesson and reported `term-overlap` with the bounded
`query_embedding_failed` cause. All three written manifests roundtripped the
same effective labels and trace fields, excluding endpoint, requested model
name and raw backend error details.

The zero-vector arm retained an embedding-branch capture with no delivered
results. The store-directory control proved a real read error, then retained
`none`/not-attempted provenance with zero fake-backend calls. Neither empty
capture fabricated a seed or manifest entry. Legacy captures omitted the new
trace, and JSON preserved a present trace's explicit `attempted=false`.

The run used the cached Go toolchain with two build jobs, priority 15, private
home/state and disabled module-network access. Exact source hashes, command,
raw output and natural exit code are retained in the authorized evidence root's
`consumer-green` child. This targeted verdict does not replace the integration
owner's subsequent scoped normal/race/build checks.

Known limits: no-result/error traces survive in the in-memory capture only;
the existing context-manifest flow records no memory result row for them.
Embedding-model revision remains unknown, malformed-vector behavior is unchanged,
and this slice neither measures retrieval quality nor changes Matrix scorer
provenance, embedding compatibility, training, admission or promotion policy.

## Frozen affected acceptance

The combined affected run passed 162 test identities (132 library and 30 CLI)
with identical normal/race terminal sets and no failures. The sole skip in each
library run was `TestRetrievalQualityEmbedding`, which requires a configured
real embedding backend; this validation intentionally configured none. All 152
contract test identities and the numbered-design Mission binding check passed;
affected `go vet` and the CLI build exited zero. Required new witness identities
were checked explicitly, and source hashes plus the complete changed-path set
remained fixed throughout the run. Raw output, source freeze, exact identities
and the external acceptance grade are retained in the local evidence root's
`acceptance-20261023T053739Z` packet.

This establishes truthful provenance for the delivered memory seed and keeps
legacy consumers compatible. It does not establish embedding-space identity,
vector validity, model accuracy, automatic learning, or Matrix graph provenance.
A trace for an absent seed remains in the in-memory capture; no persisted
retrieval row is invented. Source acceptance is separate from main integration
and installed-binary delivery.
