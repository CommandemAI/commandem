---
mission_id: m-46b2e9f5
---

# Matrix batch labeling and reachable cross-provider coverage

## Trigger and evidence

The owner asked to judge five Matrix relationship pairs in one interaction.
The shipped sheet showed one pair at a time and wrote one CLI command per
click. A live inventory then proved a harder blocker: the 234-node Matrix had
only three cross-provider `similar` edges, one already labeled, while model
promotion requires 30 cross-provider judgments. The queue sampled only
existing `similar` edges, so that gate was unreachable regardless of operator
effort.

## Causal mechanism

Graph generation calculates a deterministic similarity for every meaningful
pair, then discards scores below the graph-edge threshold. The labeling queue
received only the retained edges. This conflated two different decisions:
whether a pair is worth asking a human about, and whether deterministic
retrieval should already connect it.

The UI compounded the cost by advancing one card after every write. Five
judgments required five render/decision/write round trips, and a failure on a
later write could leave an unnoticed partial batch.

## Contract

1. Graph generation may retain a transient, non-serialized review pool for
   cross-provider pairs. Each entry carries the pre-threshold similarity from
   the same deterministic feature pass and two-decimal rounding as graph edges.
2. A review-only pair is not an edge and cannot affect retrieval, degree,
   communities, or Replay. Its queue source is disclosed as
   `measured_below_threshold`; retained links remain `similar_edge`.
3. Boilerplate, insufficient-text pairs, Cardem, previously labeled pairs,
   duplicate/reversed pairs, and missing provider/project identities remain
   excluded.
4. `sessions --label-queue --cross-provider` samples only cross-provider
   candidates, preserving project caps and deterministic ordering.
5. The Matrix sheet displays five rows. Every row must be marked Related,
   Unrelated, or Skip before Save. Skip is reviewed locally but never becomes a
   training label.
6. One `--label-batch` request contains only pair IDs and human decisions. The
   CLI reloads the current graph, resolves the exact candidate and feature
   tuple itself, rejects stale/unknown/duplicate pairs, then appends every
   judgment under one lock and one atomic file replacement. Any validation or
   write failure records none of the batch.
7. Transcript content is neither serialized in the review pool nor written to
   feedback. Titles remain the existing bounded display metadata.

## Effect and limits

This makes the cross-provider coverage target reachable and reduces five
judgments to one Save action. It does not activate a model, create graph edges,
or claim that a low deterministic score means Unrelated; the human supplies
that label. Skip advances the current sheet but is intentionally not persisted,
so a skipped pair may reappear after the sheet is reopened. Candidate quality
remains unknown; a future non-training dismissal ledger is required to measure
skip rate before expanding beyond the existing promotion contract.

## Verification

- Go tests prove below-threshold scores are measured, review-only, stable, and
  excluded from serialized graph output.
- Queue tests prove cross-provider filtering, Cardem/boilerplate exclusion,
  reverse-pair deduplication, and at least five eligible candidates on a
  multi-provider fixture.
- Batch tests prove all-or-nothing validation and persistence, server-derived
  features, and newest-judgment semantics.
- Swift tests prove five-row slicing, complete-decision gating, Skip omission,
  and the exact batch JSON contract.
- A snapshot verifies five legible rows and the single Save action at the real
  sheet width.
