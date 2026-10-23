---
mission_id: m-2823edae
---

# Matrix knowledge graph and continuous-learning audit

Audit date: 2026-10-23. Trigger: the owner expects a useful knowledge graph that
already improves through normal use, using NLP, embeddings or a GNN where useful.
Three parallel source reviews covered session relationships/consumers, training,
and lesson/code retrieval. Audited product source is `951bbd81`; the author's
workbench also contains the unrelated historical composer-doc closure `ea03c5f0`.

## Finding: the intended learning loop is not implemented end to end

The read-only local `sessions --graph --learning-status --json` command reported
10 labels, nine projects, three providers, three cross-provider labels, no model
version and `active=false`. Its current trainer requires at least 120 labels.
This is an observed status result, not a new training attempt. The installed CLI
has VCS `7aef50a9`, modified=true, so this audit does not certify that binary equal
to the inspected source. No raw transcript or feedback contents were exported.

The runtime source independently explains the missing automation:

- `cmd/commandem/sessions.go:1054` invokes `TrainLinkModel` only for the explicit
  `--train-links` action. The native training button invokes that action.
- Graph loading at `sessions.go:516,866` applies an already-saved active model;
  graph refresh does not train a model. No scheduled/event-driven training caller
  was found in the inspected production call graph.
- `internal/matrixtraining` and `scripts/studies/matrix-weak-sample` admit frozen
  offline signals and produce reports. They do not complete a live collection,
  candidate-training and product-promotion loop.
- `internal/sessiongraph/learning.go:389` fits a seven-weight logistic model
  (intercept plus six features). It is an interpretable link calibrator, not a
  message-passing GNN or embedding-model fine-tuning pipeline.

The October 15 owner decision already addressed this product problem.
[The weak-train/gold-grade amendment](design-592-amendment-weak-train-gold-grade.md)
separates optional offline research from product improvement: ordinary-use
feedback and an online holdout benefit gate should govern product promotion;
120 manually judged pairs must not block it. Current `--train-links` still
uses the older offline corpus/evaluation checks and immediately saves an active
model after those checks. This is an implementation/design mismatch. It is not
evidence that an unqualified learned model is currently active.

## What the existing graph can do

Matrix has useful infrastructure to retain. Sessions have provider/Profile-aware
identity, lineage, model/runtime metadata, Mission anchors and explicit artifact
references. Relations distinguish forks, handoffs, similarity and shared files.
Evidence links reference runs, receipts, context manifests, files and Missions
(`internal/sessiongraph/sessiongraph.go:195-283`). Feature/embedding caches and
incremental inventory already exist. Project-held-out evaluation, Cardem
exclusion, feedback identity and frozen weak-evidence admission are valuable
boundaries, even though the full product loop is missing.

There are three related but separate retrieval structures:

1. Matrix is chiefly a session relationship graph with artifact sidecars.
2. `internal/memory/graph.go` projects lessons into similarity/shared-tag edges.
3. `internal/coderag` searches chunks of project files.

These share some embedding infrastructure; that does not join their identities,
facts or query behavior. Matrix is not yet an entity-level knowledge graph of
decisions, requirements, symbols, failures, fixes and outcomes. The existing
lesson importer extracts brief text/tags, not a general entity/relation model.

## Prioritized weaknesses and discriminating checks

The mechanics below follow from source inspection. Their frequency and impact on
the owner's real corpus have not been measured; the proposed controls are not
reported as executed tests.

| Priority | Source-backed weakness | Next qualifying control / improvement |
| --- | --- | --- |
| P0 | Continuous learning is disconnected. Explicit manual labels/train differ from the agreed normal-use product loop. Weak extraction is offline. | A synthetic offer/accept/dismiss/ignore/outcome stream must produce deduplicated, reproducible training evidence and a candidate without a manual train click. It must not treat its own rank/score as ground truth. Keep candidate creation separate from serving-model promotion. |
| P0 | Evidence states are flattened. `contextmanifest.ProjectEntries:216-253` marks discoverable files available; `sessions.go:383-398` creates observed file evidence/shared-file relations without checking entry state, permission or exclusion. | Compare two sessions merely offered the same guidance with sessions explicitly delivered/touching the same file. Declare relation semantics and preserve availability, delivery and actual activity separately. This is a potential misleading-evidence path, not a measured disclosure incident. |
| P1 | Embedding compatibility is incomplete. Lesson entries store vectors without model/backend revision; reindex skips nonempty vectors. Code-cache identity is project plus chunk hash, without embedding namespace. | Switch between two synthetic same-dimension embedding models, and between different dimensions. Reject incompatible reuse and support explicit versioned rebuilds. Matrix's namespaced embedding cache is a useful existing precedent. |
| P1 | Session summaries lose later knowledge. The graph parser uses title plus the first meaningful prompt, capped at 400 prompt characters (`generate.go:40-97`); full-turn search is explicitly separate. | Two identical openings with different final fixes/decisions must be distinguishable by an outcome query. Use bounded, source-bound decision/result chunks and an irrelevant-tail opposite. Do not replace source evidence with an unsupported generated summary. |
| P1 | Retrieval consumers are fragmented. Transition bridges use source/direct graph neighbors; ordinary context uses independent code RAG. The lesson graph is a display projection, not recall traversal. | A frozen query set should require a current decision, superseded decision, exact code result and cross-project analogue. Compare current paths with hybrid lexical/vector/typed-graph retrieval at the actual context consumer. Preserve scope, provenance, review and source-revalidation behavior. |
| P1 | Scorer provenance/fallback is weak. A single embedding failure disables semantic similarity for the whole Matrix build; threshold changes from cosine .55 to lexical .18. Memory may silently fall back while a seed trace labels configured embeddings as its ranker. | Fake all-success, one-failure and malformed-vector backends. Report configured/attempted/effective backend, revision and fallback cause. Do not present configured capability as delivered semantic retrieval. Effective GUI configuration remains unverified by this audit. |
| P1 | Model artifacts are permissive. Loading decodes JSON; runtime principally checks Active. Model schema, feature revision and evaluation binding are not revalidated. TimeProximity is declared in the feature vector but not set by FeaturesForPair. | Reject incompatible/corrupt/stale feature artifacts and exercise a real nonzero time-proximity control. Preserve deterministic fallback and versioned rollback. Do not silently reinterpret legacy weights as a new feature contract. |
| P2 | Final topology and annotations can disagree. Each shared path appends another edge, but Generate annotates before those shared-file edges are attached. Current degree/community fields can therefore omit that topology. Annotate would count parallel edges if rerun later. | Build two otherwise isolated sessions sharing two files; check support aggregation and annotations against a declared final-topology contract. Declare unique-neighbor versus multigraph degree, and test weak similarity bridges separately from lineage. |

Additional concerns: the lexical session fallback retains only ASCII word
characters; the Apple helper uses sentence embeddings by default, with a
contextual-vector fallback/opt-in; neither extracts entities. Weak W2/W3 signals
are positive-only while the research amendment's
per-signal degeneracy rule rejects more than 95 percent one class; that tension
is already documented and unresolved. Reseed's use of unscoped lesson search
versus other scoped recall paths also needs an explicit policy comparison.
These are review findings, not newly reproduced accuracy or privacy failures.

Relevant implementation: `internal/memory/memory.go:116-121,389-396,473-491`,
`internal/memory/embed.go:26-58`, `internal/memory/graph.go:25-73`,
`internal/coderag/coderag.go:243-263`, `internal/sessiongraph/generate.go:253-318`,
`internal/sessiongraph/insights.go:50-60`,
`internal/sessiongraph/learning.go:793-866`, and
`cmd/commandem/transition_bridge.go:446-519`. The configured-only seed-ranker
label is in `cmd/commandem/memory.go:306-314,341-349`; graph annotation precedes
evidence attachment at `generate.go:332` and `sessions.go:513,863`.

## Recommended product architecture

The goal is continuously improving retrieval that can explain its evidence.
Indexing fresh facts, producing embeddings and learning a ranking model are
different operations and should have separate, visible status.

1. **Repair truth and compatibility first.** Preserve observed versus available
   versus inferred evidence; version vectors/models; surface effective backend,
   indexed-through watermark, backlog, last candidate and serving-model version.
2. **Update a typed graph incrementally.** Join stable project/session/Mission/
   file/symbol identities with source-bound decision, constraint, failure, fix
   and verified-outcome records. Store source revision/span, time, scope,
   confidence and supersession. Reprocess changed units; propagate deletion and
   tombstones. Missing evidence is unknown, not an invented relation.
3. **Make retrieval useful immediately.** Combine exact lexical/symbol matches,
   compatible dense embeddings and bounded typed graph expansion, then rerank.
   Return cited evidence and why it was selected. Integrate at bridge/context/
   recall consumers so graph improvements reach the user.
4. **Complete automatic candidate learning.** Use normal-use offers, selections,
   dismissals, optional inline ratings and verified outcomes with explicit
   provenance. Distinguish ignored offers from negative judgments and clicks
   from success. Train bounded local candidates in shadow mode; use the approved
   online holdout criteria and rollback for serving changes. Preserve research
   gold/weak separation, project participation and untouched Cardem evaluation.
5. **Evaluate a GNN as a concrete candidate.** A relation-aware inductive model
   can use text vectors plus typed neighborhoods to rank useful evidence for
   new sessions. Compare it with lexical, embedding and simple learned baselines
   on project/time-held-out usefulness. A GNN must not invent source facts or
   grant authority. Keep the separate approved research criteria explicit.

This uses NLP for extracting/classifying source-bound knowledge, embeddings for
semantic candidate retrieval, and graph learning where neighborhood structure
actually helps. It does not require training a foundation model or replacing
the local stores with a new database before benefit can be measured.

The architectural separation is consistent with the primary
[GraphRAG documentation](https://microsoft.github.io/graphrag/), which separates
text units, entities/relations, graph indexing and query-time retrieval.
[GraphSAGE](https://arxiv.org/abs/1706.02216) is one original example of inductive
neighborhood aggregation for previously unseen nodes. These are candidate
patterns, not evidence of benefit on Commandem data or a decision to adopt a
specific library or paid extraction service.

## Acceptance and limits

Before scaling, freeze a small synthetic/publication-safe corpus with final
decisions, superseded decisions, conflicting versions, irrelevant common files,
multilingual queries and explicit no-answer cases. Record retrieval relevance,
source support, stale/incorrect-context rate, latency and local resource cost;
include cheater/leakage and wrong-project controls. Then qualify consumer-level
benefit and automatic-update delivery. A green synthetic check is not a claim
about real-corpus recommendation quality.

This audit ran only a read-only local learning-status query and source/ancestry
inspection. Existing test coverage was read, not rerun as a new acceptance
claim. It did not train/activate anything, call an embedding or language-model
provider, reindex lessons, inspect raw owner histories, spend credits, change
configuration, rebuild the app or install software. The approved research gates
and existing project/privacy policies remain unchanged. Source follow-ups need
their own failing controls, bounded scope and measured effect.

## Source-qualified follow-ups, October 23, 2026

The findings above describe the original `951bbd81` audit. These bounded
follow-ups repair evidence interpretation and compatibility; they do not
establish real-corpus retrieval benefit or complete continuous learning.
Combined acceptance and delivery must be read from their own receipts rather
than inferred from this audit's historical status query.

- **File evidence:** Matrix now admits a manifest file reference only when the
  entry is explicitly delivered, allowed and without an exclusion. Merely
  discoverable guidance no longer produces an observed-file relation or a
  `SharedFile` feature. Original availability and context records remain.
  Here delivery does not prove a provider read, edited or successfully used a
  file. The materialized graph has an independent evidence revision; the
  central index reader drops incompatible projections while retaining source
  inventory and tombstones. This also protects transition consumers that read
  projections directly. Cached graph inspection can rebuild from inventory
  without scanning transcripts, while a bridge preview can require refresh.
  See [file-evidence admission](matrix-file-evidence-admission.md).
- **Learned artifact compatibility:** live model load/save admission now requires
  the current schema and feature revision, seven finite weights and a usable
  version identifier. Incompatible active artifacts cannot alter deterministic
  input scores or replace a valid saved model. Explicit rollback can deactivate
  legacy artifacts without inventing their feature provenance. Compatibility
  does not attest training data, quality or evaluation, and this boundary alone
  does not invalidate historical learned graph caches. See
  [artifact admission](matrix-learned-artifact-admission.md).
- **Memory seed provenance:** the peer's `5b4ecabc` follow-up records the actual
  retrieval branch and a bounded fallback cause instead of labeling lexical
  fallback as configured embedding retrieval. Opposite fake-backend controls
  distinguish semantic and lexical winners; persisted nonempty seed metadata
  retains that trace without endpoint or raw backend errors. Empty/error
  captures remain in-memory when no seed row exists. The embedding-branch trace
  describes the existing hybrid path, not proof every returned item received a
  cosine score. Model revision remains unknown. See
  [memory scorer validation](memory-scorer-provenance-validation-2026-10-23.md).

**Still open:** lesson/code embedding-space namespace compatibility; general
vector validation and malformed-vector behavior; Matrix scorer provenance;
late-session decisions/outcomes; final topology semantics; and the connected
automatic candidate-training and online ship/rollback loop. No follow-up above
trains or activates a model, certifies a GNN, reindexes the owner's lessons or
claims deployed/installed delivery by itself.

The next connected product unit is specified as a proposal in local orchestration
evidence `codex-matrix-auto-learning-20261023/PROPOSAL.md`. It needs an explicit
pre-outcome **retrieval opportunity anchor**: the requesting/source identity and
candidate features are frozen before selection; a later fresh destination's
native identity is attached as delivery evidence, never substituted for the
original feature pair. This is a proposed new product contract, not an already
approved interpretation of research W1/W2.

The smallest proposed source slice adds
`internal/matrixlearning/{opportunity,store}.go` and
`cmd/commandem/matrix_learning_capture.go`, composed at the real transition
preview/review/delivery hooks. It captures prepared, reviewed and proven-delivery
states with immutable identities and bounded retries. Actual shown/dismiss/ignore
requires the corresponding real UI acknowledgment, not an assumption that every
CLI preview was displayed. Its fake-first acceptance must demonstrate those
production hooks and refusal opposites. Candidate fitting must subsequently be
reached from normal use without a manual train click; capture alone is not
self-training. Serving changes still require the approved preregistered online
holdout and validated-sample owner go-ahead, separately from optional research
gold gates.
