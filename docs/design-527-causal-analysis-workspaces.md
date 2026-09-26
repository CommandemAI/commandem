---
mission_ids:
  - m-947cd496
  - m-c0458601
  - m-d2916bc2
  - m-3161d944
---
# Missions 528-531 design: causal analysis workspaces

Status: shipped. Run Replay (528), Experiments (529), Automations (530), and
Knowledge & Context (531) now share the connected causal-analysis contract.
See each workspace's implementation record for verified scope and explicit
unknowns.

## Mission mapping

This document was written 2026-09-21 when these missions sat at 527-530. A
mission inserted at position 420 on 2026-09-22 (`27103352`) renumbered them.
Mission numbers are ordinal today; see `docs/design-stable-mission-identity.md`.

| Workspace | Mission (2026-09-22) | Was (2026-09-21) | First-slice spec |
| --- | --- | --- | --- |
| Run Replay | 528 | 527 | `docs/design-528-run-replay.md` |
| Experiments | 529 | 528 | `docs/design-529-experiments-workspace.md` |
| Automations | 530 | 529 | `docs/design-530-automations-workspace.md` |
| Knowledge & Context | 531 | 530 | `docs/design-531-knowledge-context-inspector.md` |

Related studies also moved: the controlled gate contrast is mission 504
(design-503) and receipt comprehension is mission 527 (design-526).

## Trigger and evidence

Commandem already records most of the ingredients needed to explain agent work:
chat transcripts, queue transitions, run timelines, tool and policy decisions,
branches and diffs, verifier attempts, receipts, evidence bundles, provider
routing, memories, directives, and research experiments. Those records are
split across panes, files, and CLI commands. The shipped run timeline answers
when lanes ran, but not which context reached a decision, which permission
allowed an effect, or which evidence justifies a completion claim.

Adding a larger dashboard does not make an explanation causal. Temporal order
supports reconstruction; it does not establish that an earlier event caused a
later result. Commandem therefore needs four connected workspaces with an
explicit evidence ladder:

1. **Run Replay** reconstructs one execution from immutable events.
2. **Knowledge & Context** shows what information was available and delivered.
3. **Automations** explains why work started and what effects it was authorized
   to produce.
4. **Experiments** introduces controlled variation and measures whether changing
   one factor changes an outcome.

## Causal-claim boundary

Every surface grades its language using four levels:

- **Observed**: a source record directly contains the fact.
- **Reconstructed**: explicit identifiers and parent/child links connect
  observed events into an execution path.
- **Suggested mechanism**: timing, correlation, or repeated patterns support a
  hypothesis, but alternatives remain.
- **Measured effect**: a frozen experiment or justified quasi-experiment
  changes one factor, measures the outcome, and reports uncertainty.

Only the final level may use product language such as “X increased Y” or “X
caused this difference.” Replay may say “the tool call followed this retrieved
context” or “the policy decision enabled this write”; it may not claim that a
text chunk caused the model's choice merely because it was present.

## Shared event and evidence contract

The workspaces consume existing sources through an additive, versioned causal
event projection rather than creating four stores. Each projected event has:

- stable event identity, source identity, schema version, observed time, and
  capture freshness;
- project, phase, session, run, worker, branch, account, model, and Mission
  references where known;
- event kind, actor, explicit parent and child identities, and ordering key;
- bounded input/output references with hashes and redaction state;
- configuration revisions for prompts, directives, context selection, policy,
  gate, automation, and model routing;
- an optional intervention/experiment identity;
- relation type: structural parent, declared trigger, authorized effect,
  evidence-for, deterministic correlation, or inferred relationship;
- the rule and confidence for every inferred relationship; and
- collection errors, missing references, retention limits, and permissions
  that constrain the explanation.

An event can be joined only by stable identity, captured revision, or an
explicit deterministic rule. Similar timestamps are not a causal edge.
Unknown, expired, or inaccessible evidence stays visible as a boundary.

## Mission 528: Run Replay

Run Replay is the selected-run detail workspace behind Runs, Monitor, Plan,
Chat, and receipts. It extends phase 382's lane timeline rather than replacing
it.

The canvas combines:

- goal, frozen plan, worker hierarchy, state transitions, and final disposition;
- ordered messages, tool requests/results, approvals, policy verdicts, and
  operator steering;
- files, commits, branches, diffs, tests, gate claims, and protected-input
  findings;
- model/account routing, tokens, cost, latency, retries, and infrastructure
  errors;
- the context snapshot delivered at each model turn;
- receipt and evidence-bundle results; and
- missing evidence and known retention/redaction limits.

Selecting an event opens a causal inspector with trigger, observed evidence,
declared mechanism, downstream effects, alternatives, and claim grade. The raw
source remains one click away. A compact flame/timeline view and a readable
narrative view use the same events.

**Compare Replay** aligns two runs by structural event type and configuration
revision. It is descriptive until the runs belong to a frozen experiment design;
only then may the comparison report a measured treatment effect.

## Mission 529: Experiments workspace

Experiments is the reusable workspace above individual studies such as the
controlled gate contrast and receipt-comprehension experiment. It contains:

- hypothesis, decision served, outcome, useful-effect threshold, and stopping
  rule;
- frozen scenarios/datasets, variants, controls, assignment, random seed, and
  instrument hashes;
- preflight and positive/negative controls;
- active cells, cost/usage caps, infrastructure failures, exclusions, and
  protocol amendments;
- aggregate metrics with uncertainty plus per-case Replay;
- version/model/prompt/gate/policy comparisons; and
- decision: adopt, reject, simplify, rerun, or inconclusive, with the evidence
  supporting it.

The first slice imports missions 504 and 527 without rewriting their frozen
protocols. Experiments does not manufacture statistical significance or use an
LLM judge where deterministic ground truth exists.

## Mission 530: Automations workspace

Status: shipped. The implementation and remaining limits are recorded in
`docs/design-530-automations-workspace.md`.

Automations unifies existing event triggers with phase 181's scheduled work. It
answers why work began, what identity and permissions it used, what it could
affect, and what happened afterward.

The workspace provides:

- trigger, schedule, condition, scope, owner, arming state, and next evaluation;
- an explicit effect graph including notifications, staged plans, dispatches,
  fallbacks, retries, and downstream automations;
- dependency and loop warnings before arming;
- dry-run/preflight output and estimated quota/cost exposure;
- versioned configuration and change history;
- event history grouped by trigger evaluation and effect execution; and
- pause, resume, run-now, inspect, and open-result actions through existing
  policy and approval paths.

No schedule silently widens execution authority. A trigger that only stages a
plan remains visually distinct from one authorized to dispatch work.

## Mission 531: Knowledge & Context inspector

Status: shipped. The implementation and provider-owned unknowns are recorded in
`docs/design-531-knowledge-context-inspector.md`.

The inspector reconstructs the information boundary for one model turn or run.
It distinguishes four sets:

1. **Available** sources the system could access under the effective permission.
2. **Considered** candidates produced by retrieval or selection.
3. **Delivered** content actually serialized into the model request.
4. **Referenced** sources explicitly cited, opened, or used by a recorded tool.

“Referenced” does not mean cognitively decisive, and absence of a citation does
not prove the model ignored delivered text.

For every source, show where applicable:

- source kind and canonical identity: user message, system instruction, project
  directive, skill, memory, file, search result, tool output, agent handoff, or
  prior-turn summary;
- owning project/account, permission decision, classification, and redaction or
  quarantine treatment;
- captured revision/hash, retrieval time, source freshness, and later drift;
- query, ranker/version, score, rank, filters, and competing candidates;
- precedence and conflict resolution among system, user, project, Mission, and
  tool instructions;
- token estimate, budget allocation, truncation, compaction, and exclusion
  reason; and
- downstream turns, tools, claims, and experiments linked by explicit identity.

The inspector supports **Fork as experiment**: construct a new experiment draft
that holds the run configuration fixed while adding, removing, or replacing a
selected context source. It never rewrites the historical run or presents the
counterfactual result as what would certainly have happened.

## Cross-workspace navigation

- Plan opens the attached gate, planned automation, resulting run, or experiment.
- Dispatch/Runs opens Replay.
- Replay opens the exact turn in Knowledge & Context, the effective policy, the
  gate result, or an Experiments comparison.
- Monitor opens Replay at the event that generated a signal.
- Automations opens every produced run and downstream automation edge.
- Experiments opens matched Replays and context/configuration differences.
- Matrix shows these stable identities and typed relationships at fleet scale;
  it does not replace their focused inspectors.

## Implementation order

1. Define the additive event projection and relation vocabulary over existing
   run, receipt, policy, chat, gate, and context records.
2. Extend phase 382 into Run Replay using only already-recorded evidence; expose
   missing fields rather than synthesizing them.
3. Capture a bounded, redacted context manifest at the model-request boundary
   and ship the Knowledge & Context inspector.
4. Build Experiments by importing two existing frozen experiments and linking
   their cells to Replay.
5. Build the Automations workspace over existing triggers, then add scheduled
   work from phase 181.

## Acceptance evidence

- One run can be reconstructed from plan/trigger through context, decisions,
  effects, gate, and receipt without timestamp-only joins.
- Replay labels observation, reconstruction, hypothesis, and measured effect
  distinctly and never upgrades correlation into causation.
- The context manifest proves exactly what was delivered, including precedence,
  truncation, redaction, and stale or missing sources, without storing secrets.
- A retrieval omission can be turned into a frozen add/remove-context experiment
  whose paired results and uncertainty appear in Experiments.
- Automation history identifies the exact trigger/configuration revision,
  execution identity, permissions, effects, and downstream runs.
- Permission-limited or expired evidence remains visibly unavailable rather than
  disappearing from the causal chain.
- Fixtures cover prompt injection in retrieved content, conflicting directives,
  compaction, cache reuse, reranking, automation loops, missing logs, and legacy
  runs without context manifests.

## Decisions (closed 2026-09-22; rationale in the first-slice specs)

- The shared projection is a new CLI read model (`commandem replay <run-id>
  --json`), not an extension of evidence bundles or stream events.
- Context manifests retain identity + hash by default and content only for
  text Commandem itself rendered (seed, steer/a2a note, clipped task); 64 KB
  per manifest, 0600, pruned with receipts, redacted before write, no
  encryption in v1.
- Experiments is a top-level destination with its own route; the first slice
  is an index/viewer over an additive `[[experiment]]` manifest, not a runner.
