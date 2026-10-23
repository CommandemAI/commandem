# Configured embedding spaces for lessons and code retrieval

Mission: m-2823edae. Trigger: the knowledge-graph audit found vector reuse keyed by lesson or source text without a model/backend namespace.

Unchanged-source fake controls reproduced stale same-dimensional vector reuse after a model/endpoint switch, different-dimension reuse, non-finite scores, invalid vector admission, stale-vector incremental reindex, and cross-space lesson graph cosine. Lexical/default-off and same-config healthy controls distinguished failure from a broken fixture. Raw failures remain in the private evidence packet.

Vectors now carry version1 configured-space metadata: backend, opaque configured model and endpoint or helper-byte identity, requested Apple pipeline and actual dimensions. Keys, raw endpoints, paths and model names are absent. Hashes remain linkable metadata, not anonymization. Model revision remains unknown. Remote aliases can change weights without observable configuration changes; Apple's bare-vector helper does not attest which fallback engine ran. No provider attestation or retrieval-quality claim follows from admission.

Lesson recording binds only vectors returned by the guarded embedding call. Unbound, mismatched or malformed rows use lexical fallback and name `commandem recall --reindex`; the same guard protects lesson graph cosine while tag edges remain. Normal scoped retrieval keeps its filters, exclusions, boosts and limits. Trace revision2 names this admission change, with an optional rebuild command copied into context manifests. MCP strips both vectors and namespace metadata.

Code retrieval uses an explicit descriptor/callback pair. The legacy opaque-callback API cannot establish identity and uses disclosed lexical fallback without vector-cache I/O. A version2 cache envelope binds configured namespace and dimensions. Incompatible, legacy and malformed caches stay untouched until `commandem context <project> "<query>" --reindex`; only a complete validated semantic run is cached. No automatic cache reindex or owner corpus operation occurs.

The explicit recall maintenance command observes dimensions using one fixed synthetic probe, then repairs only unknown, incompatible or malformed stored vectors. Already-compatible lesson vectors are skipped. Empty stores do not probe. Incremental internal Reindex remains a no-op for valid current rows. A probe cannot certify model weights or every future response; each actual vector is validated again.

This is vector compatibility and truthful fallback, not a self-training loop, GNN fitting, scoring activation or changed provider routing. Tests use synthetic callbacks/loopback fixtures and private lesson/git stores. No real backend/helper, owner reindex, native build or installation was run.

Qualification: unchanged production baselines reproduced 28 semantic failing leaves across lesson search/graph/reindex, opaque code cache reuse and invalid vectors; healthy opposites passed. Additional candidate controls convicted MCP namespace disclosure, excessive maintenance regeneration and four URL identity collisions before their respective repairs. These are distinct source stages, not pooled failures.

The first matching run passed 192 test identities and retained a failing test-only cache decode assertion: reusing an Apple struct for remote JSON left omitted fields behind. A fresh decode target preserved all assertions. The broader R2 normal/race chain then passed the same 497 identities in each mode: 496 PASS and one explicit real-embedding opt-in SKIP per mode. Its vet/build passed. Independent review subsequently caught the endpoint collision; that passing R2 is retained as pre-repair evidence.

After the endpoint repair, final R3 ran all 170 memory/code-retrieval identities and 15 selected CLI identities in normal and race modes: 370 PASS, zero FAIL/SKIP, identical per-mode IDs, plus scoped vet/build. Source pins were exact. The broader unchanged context-manifest/reseed/retrieval-quality and MCP/CLI cases remain covered by R2. These functional fixtures do not measure retrieval usefulness, certify a backend, or establish operating-system runtime parity.

Endpoint identity preserves the actual configured path and empty-query marker; raw fragment delimiters are refused because existing suffix concatenation routes them differently. The controls construct real request targets without sending requests. Query-bearing endpoints remain hashed opaque identity inputs; this change does not redesign the transport URL or attest its destination.

Apple helper identity uses a bounded regular-leaf byte digest on Darwin/Linux; other platforms refuse that helper namespace and retain fallback. Vector validation caps dimensions at 65,536; this is not a bound on total HTTP decoding, all cache allocations, filesystem latency or adversarial concurrent mutation. Version2 code-cache parsing is bounded and compatibility-checked; it is not cache authenticity or repository containment.

The private packet is `orchestration/evidence/codex-embedding-namespace-20261023` under the support directory. It retains raw baseline/matching/failure logs, exact source pins, per-criterion grades and independent baseline/R2/R3 review. Source READY is not a landing, installation or runtime verification claim.
