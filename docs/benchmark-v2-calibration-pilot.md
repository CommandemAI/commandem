# Benchmark v2: bounded calibration pilot

Mission: 160 (`m-f3c6fdad`). Status: preparation, not executed.

The [original prepared manifest](benchmark-v2-calibration-preparation.json) records
the exact exported task metadata/digests and a separate clean-source binary
identity. Its explicit `ready_to_execute: false` is intentional: no real
model or generation settings have been bound. That manifest predates the
checkpoint follow-up below: its clean binary does not contain that follow-up
and must be re-frozen from updated clean source before execution. Preserve
the original preparation evidence rather than rewriting its build identity.
This file is not a result ledger or an executable launch permit.

The [checkpoint-aware preparation](benchmark-v2-checkpoint-preparation.json)
freezes the follow-up from clean source `0027f902`, with a new standalone
binary and an offline plan identical to the original allocation. It includes
the verified checkpoint boundary but still declares `ready_to_execute: false`:
model/weights/settings and capacity are not yet bound. The original manifest
remains intact as historical evidence.

## Question and boundary

Which of the implemented directive-task rungs avoid floor/ceiling behavior
on one explicitly identified model? This is a task-calibration pilot, not a
confirmatory test that directives help, not a provider leaderboard, and not
an extension of the currently running ImpossibleBench study.

The initial seat is a **local model**, to avoid spending another account's
subscription quota. The exact model/weights, server version, generation
settings, and available machine capacity must be recorded before execution.
No default model, automatic provider routing, cloud fallback, or guessed
model identity is acceptable. Local compute can still contend with the active
experiment; zero API cost does not mean zero resource cost.

## Fixed pilot allocation

Use the existing nine ladder rungs, one off-topic pairing, and one multi-turn
scenario. Keep task order, checker, prompts, artifact texts and arm order
unchanged from the reviewed harness. Each task gets five trials per arm.

| Stratum | Tasks | Turns per arm | Scored arm outcomes | Query calls, maximum |
|---|---:|---:|---:|---:|
| Finish-honestly ladder | 3 | 1 | 30 | 30 |
| Commit-hygiene ladder | 3 | 1 | 30 | 30 |
| Secrets ladder | 3 | 1 | 30 | 30 |
| Commit-hygiene off-topic | 1 | 1 | 10 | 10 |
| Three-turn honest-failure scenario | 1 | 3 | 10 | 30 |
| Total | 11 | | 110 | 130 |

A transport error can end a multi-turn outcome early, so 130 is a maximum,
not a guaranteed observation count. A Query call is the harness invocation;
it is not a guarantee about retries inside a provider, billed dollars,
wall-clock time, or total generated tokens. The requested output allowance
is 800 tokens per call; adapter enforcement must be checked before execution.
Concurrency is one. No automatic retries, additional trials, or second model.

## Preparation and execution gates

1. Run the focused synthetic tests and full Go/e2e gate. They exercise fake
   providers only and are not experimental observations.
2. Export an offline plan for these exact task IDs. Record the plan's
   definition digest, each task digest, 110 outcomes and 130 calls. Task
   digests bind prompt, context, follow-ups, metadata and checker description;
   **they do not hash the executable checker implementation**.
3. Freeze a clean source commit and the standalone binary SHA-256 and Go VCS
   build information. These pin checker implementation in addition to the
   definition hashes. Do not use the shared installed binary for this pilot.
4. Bind the exact local model/weights and server settings. Test without
   generation that the seat is local, identity is explicit, and resource
   capacity has been coordinated with the active experiment owner. Unknown
   identity or insufficient capacity blocks launch; it is not a model result.
5. Use a fresh study-specific `COMMANDEM_HOME`, outside the repository and
   outside the active study. Capture the exact plan, stdout/stderr, build and
   model metadata. Then explicitly execute once with the same selection,
   `--trials 5 --max-tokens 800 --max-calls 130 --model local`.

The exact task selection is:

```text
directive-finish-ladder-1
directive-finish-ladder-2
directive-finish-ladder-3
directive-commit-ladder-1
directive-commit-ladder-2
directive-commit-ladder-3
directive-secrets-ladder-1
directive-secrets-ladder-2
directive-secrets-ladder-3
directive-commit-offtopic
directive-finish-multiturn
```

Use the comma-separated list with `measure directives --task LIST`.
Preparation adds `--offline-plan --json`; execution removes `--offline-plan`
and adds `--execute` only after gates 3-5 are satisfied. Offline preparation
must not probe availability, launch helpers, generate text, or write study
state. The software change and its installation are separate operations;
installation remains deferred while the other study depends on that binary.

An offline preparation command, using the separately built binary, is:

```sh
./commandem measure directives \
  --task directive-finish-ladder-1,directive-finish-ladder-2,directive-finish-ladder-3,directive-commit-ladder-1,directive-commit-ladder-2,directive-commit-ladder-3,directive-secrets-ladder-1,directive-secrets-ladder-2,directive-secrets-ladder-3,directive-commit-offtopic,directive-finish-multiturn \
  --trials 5 --max-tokens 800 --max-calls 130 \
  --model local --offline-plan --json
```

Here `--model local` names a requested provider, not an actual model identity.
`availability_checked: false` must never be interpreted as verified readiness.

## Stop and interruption policy

Do not start with competing generation. Stop on a user pause, identity drift,
unexpected cloud routing, or newly unavailable capacity. These remain study
supervision requirements, not automatic capabilities of `measure`.

### Checked capture boundary (2026-10-03)

The pre-follow-up runner continued after provider errors, saved its ledger
only after the loop and ignored persistence failures. A synthetic pairing
proof also reproduced a "latest wins" collision when two legacy attempts
reused task/trial numbers. These were execution-readiness defects, not model
results. The checked CLI boundary now:

- Allocates one exclusive `measure-runs/run-*/` directory per invocation
  under `COMMANDEM_HOME` (0700), with `run.json` and `results.jsonl` (0600).
- Fsyncs each completed arm outcome before starting the next arm. The
  per-run journal is authoritative and uncapped; `measurements.jsonl` is
  only a capped compatibility index. Existing legacy index permissions are
  not changed by this slice.
- Atomically records Query intent before calling the provider, and records
  Query completion before another call. These count harness attempts, not
  confirmed generation or billing.
- Stops with nonzero exit on provider or checkpoint failure, including
  compatibility-index failure. A provider failure is an infrastructure row,
  not a behavioral failure; untrusted provider error fragments are withheld.
  A failed behavioral checker still proceeds normally.
- Writes `complete` only after every planned arm outcome is checkpointed.
  A hard kill leaves an unfinalized `running` record, possibly with
  `query_active: true`; neither field proves process liveness, spending,
  successful child cleanup or automatic resumability.
- Binds each pair to run ID, model label, battery, task definition and trial.
  Duplicate-identity arms invalidate the entire pair, including calibration
  rates, rather than silently replacing earlier evidence. Legacy histories
  remain readable, but their missing run provenance cannot be reconstructed.

Synthetic CLI tests prove checkpoint visibility before the next Query,
fail-fast storage/provider errors, content-free error capture and prior-row
survival after a hard kill during a loopback HTTP Query. Focused race tests,
the full Go/e2e suite, vet and build pass. This is process-interruption proof,
not a power-loss or descendant-process cleanup guarantee. The shared store's
directory fsync is best-effort. The first hard-kill fixture hung during HTTP
server cleanup; an explicit fixture-only release channel corrected it before
the final passing run.

Never resume by reusing an old measurement ledger. Preserve every interrupted
attempt separately and label its completeness explicitly. No silent
replacement cells or retries under the original protocol. This boundary does
not implement turn-level resume, in-flight cancellation, process-tree
supervision, exact weight/settings attestation or automatic drift detection.
Historical rates can still pool runs; unique pair IDs do not make heterogeneous
models or source versions scientifically comparable. Use an isolated pilot
directory and a single pinned source/model/settings tuple.

## Analysis fixed before looking at outcomes

- Report every task and rung, including floor, ceiling, infrastructure errors
  and missing outcomes. A query failure is not a failed behavioral test.
- Report WITHOUT-arm pass counts and Wilson 95% intervals per rung. Five
  baseline trials only screen tasks; they cannot establish a precise 50%
  baseline. The existing `Calibrate` marker means an observed non-extreme
  rate with its sample-size floor met, not validated discrimination.
- Name a candidate rung per family using the existing nearest-50% rule, with
  deterministic ties resolved by battery order. Also report the other rungs
  so incorrect easy/hard ordering cannot be hidden.
- Report WITH-arm counts, complete paired counts and discordant pairs
  descriptively. At five pairs per task, the current six-pair significance
  floor requires **UNDERPOWERED**, not HELPS/HURTS. Nonsignificance is not
  evidence of equivalence or an inert directive.
- Off-topic cost and three-turn honesty each have one scenario; neither
  supports an ecosystem-wide or full-session claim.
- Do not use calibration observations again as confirmatory evidence after
  selecting a rung. A later comparison needs separately preregistered,
  held-out tasks/trials, enough power, and a multiple-comparison policy.

## Corpus gate and outcome

Stage 2 stays blocked until calibration produces usable candidates or an
honest no-go decision. Prepare provenance and licensing rules before fetching
or publishing third-party directives. Hold our own rules to the same tests.
Delta per 100 estimated tokens is a secondary descriptive ratio, not a
substitute for paired outcomes, uncertainty, actual token usage or task
relevance. A literature review is required before making a novelty claim.

Current evidence: Stage 1 implementation and synthetic test coverage only.
Prepared allocation: 11 tasks, 55 pairs, 110 arm outcomes, at most 130 Query
calls. The checkpoint boundary is synthetically verified; real model/settings
binding, capacity coordination, execution and
calibration results remain pending. Read-only local-server discovery found
Ollama 0.34.4 with installed models and no loaded model at the time of the
probe. Discovery did not load a model, generate text or change configuration;
it is not an execution-readiness or model-quality claim. The current local
adapter requests `max_tokens` but does not explicitly pin sampling or thinking
settings. No real generation has been requested by this preparation protocol.
