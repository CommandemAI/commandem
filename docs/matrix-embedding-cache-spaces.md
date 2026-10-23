---
mission_id: m-2823edae
---

# Matrix embedding-cache configured spaces

## Trigger and evidence

The knowledge-graph audit found that Matrix cache hits bypass the lesson embedding-space checks. Before this change, Matrix derived its cache namespace from only `COMMANDEM_EMBED_MODEL`, `COMMANDEM_EMBED_URL`, and `COMMANDEM_LOCAL_LLM_URL`. The actual backend also depends on the selected Apple helper's contents and requested helper mode. A cache hit returned its stored vector before the embedding callback could validate either input.

The preregistered synthetic baseline completed with two intended failing methods, six intended assertions, and one healthy passing method on unchanged product source. The helper/mode controls therefore demonstrate a configured-space omission; they do not show that any owner's cache was affected. No owner cache, transcript, provider, or helper was executed for these controls.

## Mechanism and change

Each actual Matrix graph build now captures `memory.CurrentEmbeddingSpace` once before creating its cache. This includes reconstruction from a compatible inventory when no compatible materialized projection is available; it does not include a compatible projection hit. This metadata lookup does not run the helper or call a provider. The captured descriptor includes the existing backend, model digest, endpoint digest, helper digest, requested mode, schema, and explicitly unknown model revision. Configured dimensions are zero because no dimension has yet been observed. A cache hit performs no additional configuration lookup, helper digest, or backend call.

The new explicit-space cache format is versioned separately from the legacy string namespace API. Its header carries the captured configured descriptor with dimension zero; each admitted entry carries its own bound descriptor and positive observed vector dimension. The loader refuses to assign current identity retrospectively to legacy rows. A legacy or changed configured namespace becomes an ordinary cache miss. A valid same-space row is reusable only when its bound dimensions match a finite, nonempty, nonzero vector within the existing embedding dimension cap.

A cache miss calls `EmbedWithSpace` and checks that the returned bound descriptor matches the captured configuration. A backend refusal, changed descriptor, or malformed result is a closed item-level error and is not stored. Different valid per-item dimensions remain possible; no global dimension is selected from the first item. Existing pair-level scorer validation determines whether two such items can be compared semantically.

Known malformed rows in an otherwise admitted namespace are refused locally without a backend retry. The existing scorer can use lexical fallback for that item. This avoids turning a poisoned row into an extra implicit backend request. This unit does not evict or automatically repair such rows.

The legacy generic cache API remains available for existing callers and controls. Its loader requires an explicitly present, non-null string namespace, so a new explicit-space file cannot enter the legacy API through an absent namespace interpreted as an empty string. A legitimately empty legacy namespace remains compatible with its existing saved format.

## Rebuild and observation

An existing explicit normal graph refresh, for example `commandem sessions --graph --all --json`, lazily rebuilds entries invalidated by legacy or changed configured-space identity when embeddings are configured. An unconfigured refresh remains lexical. No owner refresh or rebuild was run for this change.

That command does not automatically repair a known malformed row in an otherwise compatible cache. Item-local refusal remains in force. Cache observation reports only a versioned categorical namespace state, refusal count, and closed last-refusal reason. Namespace hashes, raw model names, helper paths, endpoint values, transcript text, and backend errors are not added to graph statistics.

## Confidence and limits

The namespace omission is demonstrated by fake-backed controls. The owner's affected-cache prevalence is unknown. Configured identity does not attest actual provider weights, model revision, or the effective Apple fallback engine. A server can change its implementation under unchanged configured inputs. An all-hit build cannot detect that without a new backend call, and this change deliberately adds none.

The once-per-build snapshot is historical: a configuration change after capture during an all-hit build is noticed by the next actual graph build, not by a per-hit probe. A compatible projection hit does not perform that new build. Actual misses retain the existing embedding layer's before/after validation. Neither behavior certifies arbitrary concurrent mutation.

Existing compatible materialized Matrix projections remain historical. No evidence, feature, projection, scorer, or capture revision is changed here; returning a compatible projection does not refresh its vectors or probe configuration/backend state. Cached-only is not synonymous with projection-hit: if a compatible inventory has no compatible projection, the existing path reconstructs the graph and can invoke embeddings, read/write the disposable embedding cache, and apply the new configured-space admission. That reconstruction still does not scan transcript trees, publish inventory/projection, or record a normal-refresh attempt. This unit changes neither similarity thresholds nor serving decisions, and implements no training, fitting, activation, outcome joining, or generated summary.

Filesystem and storage admission remain unchanged. Cache reads retain their existing whole-file read and path behavior. The writer's 2,000-entry retention cap bounds what that writer persists; it is not a bound on hostile input decoding, total memory, filesystem containment, atomic snapshots, or wall-clock I/O. The cache remains disposable best-effort state.

## Validation status

The original baseline's two intended failing methods and one healthy method are retained unchanged for the matching run. Candidate package controls and the three original baseline methods have passed in the current source qualification. Five integration arms initially stopped on a test witness that compared scoped global Matrix IDs with raw per-project IDs; the witness correction and its retained diagnostics are test preparation, not evidence of a product regression.

Candidate R2 completed naturally with exit zero in 34.676 seconds after the scoped/raw-ID witness correction; its source pins remained unchanged and its owned process group was absent. This is targeted candidate evidence, not the final affected normal/race grade. The initial invalid witness and its diagnostics remain retained.

The cost observation completed naturally with exit zero in 6.405 seconds. With a synthetic 1 MiB shell helper and three synthetic nodes, the seed build took 118,610 microseconds and made three fake helper calls. Five warm paired observations had configured-metadata median 840 microseconds and all-hit graph-build median 1,102 microseconds, with zero helper calls after the seed. These graph timings include graph/cache I/O and configuration metadata admission but exclude public CLI JSON serialization. They are not owner-data, cold-start, throughput, provider-latency, or general command-latency claims.

Direct test serialization of `sessiongraph.Graph` can inspect `Graph.Scorer`, but the actual global/project CLI JSON branches assemble maps of nodes, edges, evidence edges, and build statistics (plus truncation in global output). They do not expose the full direct `Graph.Scorer` object. The new categorical cache observation is carried under the existing `build_stats` map; this unit does not widen those maps with full scorer provenance. Direct-Graph privacy/scorer assertions must not be described as proving a new public scorer field.

Affected library normal/race each passed the same 270 test/subtest identities. The final selected CLI normal/race each passed 671 identities with the same two explicit opt-in cost skips, including the two cached-path follow-through controls. Thus each affected normal/race mode has 941 passes and two skips; these are test/subtest counts, not independent experiments. The 65 selected CLI end-to-end checks passed. Vet, a private CLI build, and Windows/Linux ARM64 package compile checks passed; cross-compilation is not runtime certification. Every execution closed naturally with unchanged source pins and absent owned process groups.

The original three baseline methods remain byte-identical to the qualified RED source. Their changed-configuration arms now pass without relaxing the assertions. The two additional cached-path controls prove that a compatible projection hit invokes no helper or cache work, while missing-projection reconstruction uses the existing embedding path, rejects a changed configured namespace, and then reuses the new space on the next unchanged reconstruction. Both paths preserve inventory bytes, scan no transcript tree, and write no normal-refresh ledger. These follow-through controls describe existing caller policy, not a new read-only guarantee.

The original invalid scoped-ID witness, its discriminating diagnostic, and the corrected matching run remain retained. No provider calls, owner reindex, native build, installation, serving activation, or live usefulness certification is part of this unit.
