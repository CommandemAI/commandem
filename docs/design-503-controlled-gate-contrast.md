# Phase 503 design: controlled gate-design contrast

Status: Draft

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

## Open decisions

- Task set and replicate count after a power and budget calculation.
- Exact model tier, subject to using the same resolved model in both arms.
- Maximum spend and the minimum effect considered practically useful.
