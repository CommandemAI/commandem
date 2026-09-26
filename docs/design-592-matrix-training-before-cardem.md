---
status: approved
approved_at: 2026-09-26T18:07:00Z
approved_hash: 2757bef6945bffe2a18a52996e9cd38a8455fadb96b83c66f79b68cffc75af03
mission_id: m-2823edae
---
# Mission 592: train Matrix retrieval before the Cardem transfer test

## Trigger

The owner asked to delay the blind Claude-to-Codex Cardem test until the
Matrix has received more training. That is the correct experimental order.
The untouched Cardem history is more valuable as an external transfer case
than as training data.

## Current evidence

`commandem sessions --graph --all --learning-status --json` reports zero link
labels, a 20-label minimum, and no active model. The shipped scorer is an
interpretable seven-feature logistic calibrator over deterministic similarity,
shared file, shared Mission, same model, cross-provider identity, and time
proximity. It is not a message-passing graph neural network.

The 20-label value is a mechanical refusal floor. It is not evidence that 20
labels are representative. The current holdout hashes session-pair IDs, so
sessions from one project can appear in both training and holdout. That split
can overstate the result we care about: generalization to an unseen project.

## Data contract

Collect at least 120 unique human judgments before the first promotion
decision. This is a product-training pilot, not a general GNN benchmark. The
frozen corpus must satisfy all of these coverage requirements:

- at least eight projects, with Cardem excluded;
- at least three session providers when the local inventory supports them;
- at least 30 cross-provider pairs;
- related and unrelated classes each represent at least 40 percent;
- no project contributes more than 25 percent of judgments;
- duplicate and reverse-duplicate session pairs count once;
- labels retain session IDs, project/provider identities, timestamp, feature
  revision, and feature values, but no transcript content.

The Matrix should offer a bounded labeling queue rather than requiring the
operator to hunt through the canvas. Sampling prioritizes uncovered projects,
providers, cross-provider pairs, score bands, and uncertain pairs while still
including a seeded random fraction. The UI shows corpus progress and why each
pair was sampled. A label remains an operator judgment, never an automatic
inference from the same features being trained.

## Evaluation contract

Freeze dataset revision, feature revision, split seed, metrics, and promotion
gates before training. Cardem cannot appear in any fold.

Use grouped evaluation so all sessions from a project stay together. With at
least eight projects, report leave-one-project-out folds and macro averages.
Also report related/unrelated class results and same-provider/cross-provider
subgroups. Compare with the current deterministic scorer on exactly the same
examples.

The learned calibrator remains inactive unless:

1. macro project-held-out log loss is lower than the deterministic baseline;
2. macro accuracy is no worse than the baseline;
3. at least 75 percent of held-out project folds improve in log loss; and
4. the cross-provider subgroup does not regress by more than 0.05 log loss.

Report uncertainty with project-level bootstrap intervals. The interval does
not need to exclude zero for this pilot, but the point gates above are strict;
the small-sample limitation stays visible in the model status.

Activation records the dataset hash, feature revision, split definition,
weights, fold metrics, subgroup metrics, and software revision. Rollback keeps
all feedback and restores deterministic ranking immediately.

## GNN go/no-go gate

Do not equate training the calibrator with training a GNN. A message-passing
model is justified only when the corpus reaches at least 500 judgments across
at least ten projects and three providers, the graph has enough connected
multi-hop structure for grouped folds, and residual analysis shows systematic
topological errors that the interpretable model cannot capture.

If those conditions are absent, keep the calibrated model. A smaller, legible
model that generalizes is a better product result than a nominal GNN that
memorizes projects. If the conditions are present, preregister a separate
architecture and evaluation against both deterministic and calibrated
baselines before implementation.

## Cardem handoff

Mission 591 remains blocked until this Mission produces either:

- an activated, frozen learned scorer that passed every gate; or
- a recorded negative result retaining deterministic ranking.

In either case, Cardem stays unseen during collection and model selection. Its
paired continuity trial then measures honest external transfer. The turn-one
context manifest identifies the exact frozen scorer version or deterministic
fallback used to select evidence.

## Verification

- Unit tests cover unique-pair identity, provenance, coverage counters,
  sampling determinism, and Cardem exclusion.
- Split tests prove a project never appears in both train and holdout.
- Training tests exercise every promotion refusal and rollback.
- A frozen fixture regenerates all fold and subgroup metrics byte-for-byte.
- A rendered Matrix snapshot verifies the labeling queue, progress, sampling
  reason, and model status without exposing transcript text.
- The roadmap records the corpus hash, model status, metrics, and limitations
  before Mission 591 moves back to `next`.
