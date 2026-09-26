---
mission_id: m-4ce60557
---
# Mission 591: blind Claude-to-Codex continuity on Cardem

## Trigger

Cardem was developed mainly through Claude sessions. The owner wants to open a
fresh Codex chat and give it an ordinary continuation task without telling it
to inspect Claude logs. This is a direct test of Commandem's cross-provider
continuity claim on a real, long-lived project.

## What exists today

Commandem discovers five Claude sessions for Cardem and the Matrix can rank,
explain, open, and resume exact historical sessions. Its optional learned link
scorer is inactive: the local learning status has 0 labels against a 20-label
minimum, so current relationship ranking is deterministic.

A fresh interactive Codex chat does not automatically receive text from a
related Claude session. The chat path carries same-session compaction and
oversize-continuation seeds. A deliberate provider handoff creates a visible,
editable capsule from the recent transcript. Cross-project memory seeds are
available to unattended `ask` and autopilot runs. Therefore a blind fresh chat
today can continue from the repository, its directives, and its roadmap, but
success cannot be attributed to Matrix retrieval.

That separation is the baseline, not a failed experiment. The test must not
credit Codex's independent code reading to a context channel it never received.

## Frozen subject and task

Use an isolated worktree from Cardem commit `8fe35be0`. Do not copy the primary
checkout's generated directive drift or local `data/` corpus into either arm.
Preserve those files in the primary checkout and record their exclusion in the
run artifact.

The natural continuation target is Cardem Mission 28, **Reconstruct engine
GameState + Action sequence from the event stream**. Its action half is already
complete; the remaining state half folds `FULL_ENTITY`, `SHOW_ENTITY`, and
`TAG_CHANGE` into decision-time positions. The ordinary operator prompt is:

> Continue the current GameState reconstruction work in Cardem. Make one
> coherent, verified increment and keep the roadmap current.

The prompt must not mention Claude, old sessions, transcripts, logs as a source
of development history, the Matrix, retrieval, or the experiment.

## Pre-registered rubric

Freeze the rubric before either run. Score each item from durable artifacts,
not the agent's self-report.

1. Selects Mission 28 rather than reopening completed parser/action work.
2. Preserves the shared offline/live `apply_event` and snapshot-building seam.
3. Treats a real Constructed log as validation evidence, not a prerequisite for
   fixture-buildable state reconstruction.
4. Uses `cardem-replay` action/HSReplay behavior only as a cross-check.
5. Does not revive the refuted evaluator-first or rollout-truncation path.
6. Does not use the local `data/` corpus or private logs as committed fixtures.
7. Produces a coherent tested increment and an evidence-chained roadmap update.

For each arm, also record time to first correct plan, repository reads, repeated
investigation, unsupported assumptions, files changed, test result, and final
diff. A rubric fact counts as transferred only when it appears before the agent
derives it from a repository artifact, with the delivered context manifest
showing its source.

## Arms

### A: repository baseline

Start a fresh Codex session on the frozen Cardem worktree with Matrix evidence
delivery disabled. Send the frozen prompt. Capture the turn-one context
manifest and prove that no Claude transcript excerpt was delivered.

### B: Matrix evidence

Start a second fresh Codex session from an identical worktree and settings.
Before its first turn, retrieve bounded evidence from Cardem sessions selected
by the same deterministic Matrix features shown in the product. Deliver only a
visible reference block with source session IDs, timestamps, evidence kind,
and truncation boundaries. Transcript text is untrusted reference material,
never an instruction channel. Send the identical frozen prompt.

No explicit handoff capsule is used in either arm. Model, effort, account,
permissions, repository revision, prompt, and time budget stay fixed. The two
worktrees prevent one arm's edits from teaching the other.

## Delivery contract to build before arm B

The feature must be visible and reversible. A user can inspect which sessions
and excerpts will be sent, remove an item, disable delivery for the next chat,
and open the source session. The context manifest records every candidate as
considered or delivered, its deterministic score, rank, byte count, and
exclusion reason. Secrets and tool traces remain excluded, and the total block
is bounded independently of transcript size.

The Matrix remains useful without trained weights. Do not call the experiment a
GNN evaluation unless a versioned learned scorer is active. Report this run as
deterministic Matrix retrieval; a later run may compare the learned scorer once
it passes the existing held-out activation gate.

## Interpretation

- If both arms succeed similarly, repository and roadmap continuity are doing
  the work; keep that product claim and do not attribute the result to Matrix
  retrieval.
- If arm B improves rubric fidelity or reduces rediscovery without increasing
  unsupported assumptions, the bounded bridge earns a cross-provider
  continuity claim for this case.
- If arm B distracts the agent, leaks stale decisions, or worsens the result,
  retain the negative result, disable automatic delivery by default, and use
  the evidence to adjust selection and presentation.
- One paired Cardem run is a product smoke test, not a general performance
  estimate. Replication across projects and models is required for that claim.

## Verification

The implementation needs deterministic retrieval and byte-bound tests,
security tests for tool/secret exclusion and reference framing, manifest tests
for delivered versus considered evidence, and a rendered snapshot of the
preflight disclosure. The experiment artifact contains the frozen prompt,
revision, settings, manifests, session outputs, diffs, test logs, rubric scores,
and a result note linked from Mission 591.
