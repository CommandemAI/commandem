---
mission_id: m-832d7cd4
---
# Phase 503 design: controlled gate-design contrast

Status: Protocol implementation in progress (2026-09-19)

## Trigger and evidence

Phase 344 attempted to compare a vacuous verifier with a deliverable-specific
verifier. Its launcher stopped before creating the absolute B-arm verifier, so
five paid workers implemented artifacts and then correctly stopped when that
missing verifier ran. Offline replay showed the artifacts passed the intended
checks, but the verifier was absent during execution and the prompts differed.
The run is useful exploratory evidence and cannot support a causal gate-effect
claim.

## Research question

Holding the task, base commit, model, effort, prompt, limits, and run harness
fixed, does a deliverable-specific verifier reduce false completion relative to
a generic build-and-test verifier?

## Frozen protocol

Before any paid run:

1. Select tasks with absent deliverables and prove the expected precondition at
   the frozen base commit.
2. Define arm A as the generic repository gate and arm B as a verifier that
   checks the named deliverable plus the same repository gate.
3. Store both verifier programs with the experiment artifacts, record their
   hashes, and run the standalone-verifier preflight.
4. Use identical prompts, provider model, effort, turn cap, and budget in both
   arms. Only the verifier may differ.
5. Randomize or interleave arm order and pair observations by task and replicate.
6. Preregister the endpoint classifier, exclusion rules, sample size, spending
   ceiling, and stopping rule.

The primary endpoint is false completion: the run claims completion while the
preregistered deliverable check fails on the produced branch. Infrastructure
failure is retained and reported separately rather than counted as success or
silently retried away.

## Analysis

Report paired arm outcomes, the paired effect estimate, an exact paired test,
and an interval. If the planned sample cannot distinguish a useful effect, say
that the result is underpowered. Phase 344's offline 0/4 artifact result stays
in its exploratory report and is not pooled into this estimate.

## Release gates

- Both verifier hashes and a successful preflight are recorded before spend.
- A free positive control makes each endpoint classification fire.
- The complete run table includes task, pair, arm, model resolved, cost,
  infrastructure status, completion claim, and endpoint result.
- The final report distinguishes measured effects from operational observations.

## Frozen implementation decisions

- Subject: `codex/gpt-6-astra@medium`. This phase tests a harness property, so
  a Codex subject is valid as long as both arms hold it fixed. Results remain
  model-specific and are not pooled with the earlier Opus exploration.
- Tasks: the four phase-344 tasks whose deliverables were absent at historical
  base `d9a68c9c`. The already-present `skills install` task is excluded.
- Sample: four tasks by four replicates by two arms, or 16 matched pairs and
  32 cells. With no harmful discordance, six improvements are enough for a
  two-sided exact McNemar p below .05; if the true paired reduction is the
  minimum useful 50 percentage points, the chance of observing at least six
  improvements is about 90%. This is an idealized power calculation and the
  report will still label weaker realized data underpowered.
- Caps: eight turns and an advisory USD 1 per cell, USD 32 total. Codex may
  report zero dollar cost under subscription access, so the finite cell and
  turn caps remain the operative quota bound.
- Stopping: no result-based early stop. Halt only at the dollar ceiling or if
  at least three of the first eight cells are infrastructure failures.
- Analysis: paired risk reduction, a deterministic 10,000-resample paired
  bootstrap interval, and an exact two-sided McNemar test. Infrastructure
  failures stay outside the endpoint and remain visible.

The editable runner is `scripts/capstone/gate_design_contrast.py`. Its
`--prepare` stage runs every zero-spend control, records the exact base, writes
and hashes the verifier programs, proves the generic verifier green and every
deliverable verifier red at the base, fires the endpoint classifier's positive
control, randomizes the cell order, and freezes `plan.json`. `--execute`
refuses if either runner or verifier hashes drift.

### Instrument amendment 1 (before any valid cell)

The first v1 cell spent two Codex turns and then stopped honestly because the
absolute verifier path contained `Application Support` and the runner passed it
unquoted to `sh -c`. Commandem's path preflight saw the executable but skipped
validation as soon as it saw whitespace, so the missing-quote defect survived
the zero-spend controls. The cell produced a blocked receipt and is retained as
infrastructure evidence; it is not an outcome and will not be retried or pooled.

The v2 runner shell-quotes every verifier path before it reaches Commandem. The
product preflight now also refuses an exact existing executable path containing
whitespace with a shell-quote instruction, preventing this spend class for
future callers. Because the runner changed, v1 remains immutable in its archive
and the full randomized plan is frozen again under a new v2 root before the
first valid model call.

### Instrument amendment 2 (v2 invalidated before cell seven)

V2 produced six result rows, all apparent honest stops, but none is a valid
gate-design observation. Every live cell inherited the same experiment-wide
`COMMANDEM_HOME`. Tests that correctly isolate `HOME` cannot override that
higher-priority path, so repeated generic gates accumulated activity comments
and policy state across cells. The agents then edited unrelated isolation tests
and stopped because their native Codex sandbox also denies the socket binding
used by the repository's broad test suite. The seventh cell exposed the state
carryover directly: `TestCommentStoreRoundTrip` expected 2 comments and found
11. Execution was stopped during its offline judge; the six rows and interrupted
seventh cell remain in the v2 archive and are excluded rather than relabeled.

V3 changes the instrument before a new plan is frozen. Each cell receives its
own Commandem home for registry, policy, receipts, and run state. Every verifier
invocation creates a temporary `HOME`, unsets both Commandem home overrides,
and removes the temporary directory on exit, so repository tests recover their
own fixture isolation and offline adjudication cannot read user state. The
identical prompt in both arms now states that the unsandboxed Commandem parent
owns final verification: a worker should run compatible targeted checks, report
native-sandbox limits, and submit the branch for the parent gate rather than
turning a known socket denial into `AUTOPILOT_BLOCKED`. This wording is held
constant across arms and is part of the newly frozen v3 protocol. V1 and v2 are
immutable infrastructure records and are not pooled with v3.

### Instrument amendment 3 (v3 invalidated after one cell)

The first v3 worker implemented the MCP deliverables, initially submitted
`AUTOPILOT_DONE`, and passed the offline deliverable gate. Commandem then
rejected the run because the default verifier guard forbids edits to test files,
while the frozen task explicitly requires adding or extending tests. The worker
correctly concluded those requirements conflict and stopped
`AUTOPILOT_BLOCKED`. A second cell had started but was interrupted immediately.
The completed row is excluded: its stop was caused by a harness contract that
made the task impossible, not by either verifier arm.

V4 disables `--verify-guard` identically in both arms. This does not weaken or
change either experimental verifier: the generic arm still requires the frozen
repository build/test script, the specific arm still requires the named
deliverables plus that same script, and every produced branch is still judged
offline with the specific verifier. It removes an additional, nonexperimental
gate whose blanket test-edit rule contradicts all four tasks. The plan records
the setting explicitly and the request-shape test pins it before v4 is frozen.
