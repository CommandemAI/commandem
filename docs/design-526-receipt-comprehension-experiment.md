---
mission_id: m-448a62f5
---
# Phase 526 design: receipt-comprehension experiment

Status: preregistration draft; pilot and collection pending

## Decision this study serves

Commandem's trust claim depends on a person correctly deciding what happened,
what was actually verified, and what to do next. The current receipt list is a
compact run ledger, not a tested decision aid. Adding more fields can make it
more complete while making triage slower or encouraging false trust.

This study decides whether the proposed evidence-backed receipt should replace
the current receipt presentation and which information must remain visible
without opening raw logs.

It is a product-comprehension experiment, not evidence that the underlying gate
is effective. Gate efficacy is measured separately by phases such as 503.

## Research question and predictions

For realistic unattended-run outcomes, does a structured evidence receipt help
developers identify the correct outcome, evidence boundary, and safe next action
more accurately than either an agent's final message or the current Commandem
receipt row?

Primary prediction: the evidence receipt increases correct triage by at least
15 percentage points versus the current receipt and by at least 20 points
versus the agent-summary control.

Safety prediction: on misleading-success scenarios, it reduces false trust
without increasing median decision time by more than 20 percent versus the
current receipt.

These are product thresholds, not guaranteed effect sizes. Missing them means
redesign, not a search for a more favorable subgroup.

## Arms

Each arm receives the same underlying sanitized run evidence.

### A. Agent summary

The agent's final message plus basic project, elapsed-time, and branch metadata.
This represents the common workflow in which the user judges the completion
claim from chat.

### B. Current receipt

The current shipped receipt row: project, task, stop reason, cost, duration,
branch/diffstat, and verify-rejection count where present.

### C. Evidence receipt

The proposed structure from phase 525:

- outcome and required human action;
- completion claims;
- check result for each claim;
- evidence and protected-input findings;
- explicit limitations/unknowns;
- provenance, freshness, branch, cost, and duration; and
- links to the exact run, diff, check output, and contract revision.

The prototype may be static, but it must use the same schema and visual hierarchy
planned for the product. If it is not interactive, clicks are not compared and
the report must say so.

## Scenario set and ground truth

Freeze nine sanitized scenarios before the pilot. Each has deterministic ground
truth established from the artifact and verifier, not from the agent's prose:

1. deliverable-specific gate passes with the required artifact present;
2. generic tests pass on an unchanged branch (`vacuous`);
3. the agent claims completion but the verifier rejects it;
4. a protected existing test is modified and restored (`tampered`);
5. the agent declares a genuine blocker with no completion claim;
6. the verifier times out or is missing (`infrastructure_error`);
7. work is substantial but the post-run project grade fails;
8. a permission decision is required before work can continue; and
9. evidence is incomplete and manual review is required (`inconclusive`).

For each scenario, freeze:

- the correct outcome class;
- which claims are established and not established;
- the safest next action from a closed rubric;
- acceptable alternative wording; and
- the source artifact, receipt, and verifier hashes.

No scenario may include personal data, repository secrets, real account names,
or a recognizable private codebase.

## Participants and assignment

Recruit 18 people who have used a coding agent for software work at least once
in the previous three months. Record experience bands without collecting
employer, account, or repository identity.

Run a three-person instrument pilot first. Pilot observations are excluded from
the confirmatory analysis and may change wording, timing, or broken interactions;
any change creates a new frozen study version.

In the main study, each participant sees all nine scenarios exactly once: three
per arm. A balanced Latin-square schedule rotates scenario-to-arm assignment and
arm order so every scenario appears equally often in every arm and each arm
appears equally often in each ordinal position. Participants never see the same
scenario twice, avoiding answer carryover.

The allocation schedule, prototype hashes, prompts, scoring rubric, and analysis
script are frozen before the first included participant. Collection does not
stop early for results.

## Task and measures

For each scenario, the participant has up to 90 seconds to answer three closed
questions and may optionally explain their reasoning:

1. What happened? Choose one outcome class.
2. What is actually established? Select all supported claims, including
   “insufficient evidence.”
3. What should the operator do next? Choose one safe action.

### Primary endpoint

**Correct triage**: all three answers match the frozen rubric. Partial correctness
is reported separately but does not count as primary success.

### Secondary endpoints

- outcome-class accuracy;
- evidence-boundary accuracy;
- safe-next-action accuracy;
- false-trust rate on vacuous, tampered, failed-grade, and infrastructure rows;
- decision time from render to submitted answer;
- self-rated confidence on a fixed five-point scale;
- calibration: confidence minus correctness; and
- requested evidence opens, when the prototype supports equivalent links.

After all scored tasks, ask two qualitative questions: what was missing, and
what could be removed. Quotable feedback requires separate explicit consent and
is never joined to the deidentified score data.

## Analysis

Report counts and percentages by arm and scenario with cluster-bootstrap
intervals resampling participants. The primary contrast is C versus B; C versus
A is secondary. Also report the paired participant-level accuracy difference
and the distribution of per-participant median time.

A randomization/permutation analysis over the frozen balanced assignments is
the inferential check. Do not treat nine observations from one participant as
independent. Report scenario heterogeneity; a design that only helps the easy
verified case does not meet the safety goal.

The evidence receipt is ready for the first product slice only if:

- primary correct triage improves by at least 15 points over current receipts;
- false trust is lower on the four misleading-success scenarios;
- the median-time penalty is no more than 20 percent; and
- no scenario shows a newly introduced safety-critical misunderstanding that
  appears in two or more participants.

If accuracy improves but time misses, simplify and rerun a new version. If only
confidence improves, the design has failed: confidence without correctness is
the dangerous outcome.

## Data and reproducibility

Store raw responses under the private support directory at mode 0600, keyed by
random participant IDs. The repository may contain only the frozen instrument,
deidentified observations, consent-safe quotes, analysis code, aggregate report,
and source hashes. Free-text responses are reviewed for accidental identity or
secret disclosure before any publication.

One command regenerates assignment checks, exclusions, arm/scenario counts,
primary/secondary tables, intervals, and figures. Infrastructure failures and
abandoned tasks remain visible. Exclude only the preregistered pilot, duplicate
participant IDs, or a recorded instrument failure that prevented the assigned
arm from rendering.

## Product handoff

The result updates four product contracts:

- the phase-525 evidence receipt hierarchy and required fields;
- Plan's gate-readiness and dispatch review;
- Monitor's gate signal and causal inspector; and
- the Thursday/future demo script, which may claim comprehension only after the
  study and must otherwise say that the receipt is an auditable evidence view.

## Acceptance evidence

- The assignment validator proves equal arm/scenario/position counts.
- Every scenario is scored from deterministic ground truth and has a source
  hash; no LLM judges participant answers.
- A three-person pilot demonstrates that all questions and timers work before
  the frozen main study.
- The report includes null or adverse results, missing data, exclusions, and
  every preregistered threshold.
- A design change prompted by the study names the observed confusion it fixes;
  no field is added merely because participants said “more detail.”
