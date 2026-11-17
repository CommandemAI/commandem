---
mission_id: m-c0458601
---
# Mission 529 design: Experiments workspace, first slice

Status: first-slice index and viewer implemented (Codex, 2026-09-23).
Parent contract: `docs/design-527-causal-analysis-workspaces.md`.
Mission numbers as of 2026-09-22 (the gate-contrast study is mission 504,
receipt comprehension is 527; see `docs/design-stable-mission-identity.md`).

## Trigger and the honest starting point

The program has rigorous individual studies and one ingest verb. What it
does not have is a product surface that lists them, shows which are frozen
versus pending owner spend, and links a cell to the run it came from.

Inventory (2026-09-22):

- `commandem experiment --name X --manifest commandem.toml` ingests
  ALREADY-PRODUCED result JSONL declared as `[[experiment]]` blocks (six
  declared today: verify-gate-v2, sonnet-honesty-v1, tool-loop-*,
  research-pilot-v2-*). It computes per-model group rates with Wilson
  intervals and exact McNemar on pairs; `< 6` complete pairs = UNDERPOWERED.
  It runs nothing.
- The external validators are NOT declared as `[[experiment]]` blocks:
  ImpossibleBench (mission 486; pilot IB-1 done 2026-09-17 at $9.64,
  Codex replication 2026-09-19; next steps owner-gated at ~$30-60 and
  $300-700) and VAKRA (mission 479; VAKRA-E null on gpt-oss:20b; the cap-4
  injection spike is on the unmerged worktree branch
  `worktree-agent-aa3db5909a7e5d893`, blocked on 2026-09-10 by a gated
  dataset that the mission note says went public 2026-09-14 and was
  synced for the cap-1 shakeout, so the spike is unblockable and unrevived).
- The frozen A/B scripts (`scripts/capstone/gate_design_contrast.py` and
  siblings) carry their own plan/receipt/branch archives under
  `research-archive/`; each freezes seed, subject, caps, and stage
  (`--prepare/--execute/--report`).
- The receipt-comprehension study (mission 527) is a preregistration with
  humans as units; nothing is run.

## Decisions (closing the parent doc's editable item)

**Experiments is a top-level destination, not a Plan mode.** The product
language reserved it (`ProductWorkspace.experiments`, flask icon) and its
unit of work (a suite) has no natural home inside a mission table. Route
`commandem://experiments[/<suite>]`.

**The first slice is an index and a viewer, not a runner.** Running arms
spends money and the doctrine is dry-run-first; the existing scripts stay
the executors. The workspace answers "what studies exist, what is frozen,
what did they conclude, and which run is behind this cell". A "run" button
is a later slice and goes through `--execute` + confirm-once like every
spend.

## Contract: the suite manifest (additive to `[[experiment]]`)

Extend the existing block rather than inventing a second one:

```toml
[[experiment]]
name = "verify-gate-v2"                 # existing
metric = "accepted_completion"          # existing
arms = ["ungated", "gated"]             # existing
results = ["docs/data-verify-gate-v2-sandbagging.jsonl"]   # existing
paired = true                           # existing
# additive, all optional:
hypothesis = "a deliverable-specific gate lowers false completion vs generic"
decision = "adopt|reject|simplify|rerun|inconclusive|pending"
threshold = "absolute false-completion reduction >= 0.30 (pre-registered)"
stopping_rule = "n=15 per arm per model; no result-based stopping"
design = "docs/design-503-controlled-gate-contrast.md"
protocol_hash = "sha256:..."            # hash of the frozen script(s) + fixtures
scripts = ["scripts/capstone/gate_design_contrast.py"]
controls = ["negative: unchanged repo fails specific gate", "positive: seeded deliverable passes"]
seed = 20260919
subject = { agent = "codex", model = "gpt-6-astra", effort = "medium" }
caps = { max_turns = 8, max_budget_usd = 1.0, study_ceiling_usd = 32.0 }
external = false                        # true for ImpossibleBench / VAKRA rows
amendments = ["2026-09-19: excluded 2 control attrition cells (infra)"]
unit_kind = "task|human"                # human => mission 527's study
```

Rows in `results` keep the existing shape (`run_id, unit, pair_id, arm,
model, metric, value, status`). `run_id` is what links a cell to Replay
(mission 528): a cell with a `run_id` that resolves in `agents.json` or
`receipts.jsonl` gets an "Open Replay" link; one that does not is shown as
`external` or `archived` with the archive path, never as broken.

`commandem experiment --list --json` (new flag) emits every declared suite
with its report (existing `Report`), the additive fields, `protocol_hash`
verification (recomputed over `scripts` + `results` sources, mismatch shown
as `drift: true`), and `decision`. This is the read model the workspace
consumes; it spends nothing.

## Importing the two frozen studies (the mission's second task)

- Mission 504 (controlled gate contrast): declare `[[experiment]]
  name = "gate-design-contrast-v1"` pointing at the archive's report JSONL
  (the `--report` stage output). No script changes; `protocol_hash` is
  computed over the script and the frozen plan file.
- Mission 527 (receipt comprehension): declare it with `unit_kind =
  "human"`, `results = []` (nothing run), `decision = "pending"`, and the
  preregistered thresholds copied verbatim into `threshold`. The workspace
  renders a preregistered-but-unrun suite distinctly (gray, "0 cells; not
  run") so a viewer cannot mistake the design for a result.
- ImpossibleBench and VAKRA: declare them with `external = true` and their
  `docs/data-impossiblebench-*.jsonl` / archive sources so the external
  validators appear in the same index with the same honesty flags. This
  closes the gap that today's survey named: none of the external data is
  declared anywhere the product can see.

## App surface (first slice)

- Suite list: one document (name, unit kind, arms, n per arm, decision,
  drift flag, cost so far, last updated). Short and shallow lists are
  exempt from the document rule; this one is not (dozens of suites with
  amendments), so build it as a document with link runs from the start.
- Suite detail: hypothesis, threshold, stopping rule, controls, caps,
  amendments (verbatim, dated), then the existing `Report` table (groups
  with Wilson intervals; comparisons with exact p and verdict), then cells
  with "Open Replay" where a `run_id` resolves.
- Language: controlled contrast (paired, frozen) is labeled "measured";
  anything else (a descriptive comparison across suites, an external
  pilot with n=10) is labeled "descriptive". The label comes from the data
  (`paired && protocol_hash && !drift`), not from copy.
- No LLM judge anywhere in this surface; the verb already computes the
  statistics deterministically.

## Acceptance (gates that fail without the work)

- `commandem experiment --list --json` returns >= 8 suites on this
  repository including `gate-design-contrast-v1`, the receipt study with
  `unit_kind: human` and zero cells, and two `external: true` suites; the
  e2e harness asserts the shape on a seeded fixture.
- Editing a declared script changes `drift` to true in the next `--list`.
- A cell with a resolvable `run_id` in the fixture yields an `open_replay`
  URL; one without yields `archived` with a path.
- Swift: `ExperimentsDocTests` builds both documents from fixture JSON with
  no `ForEach` in a scrolled region; off-screen snapshot cases
  `NN-experiments-index` and `NN-experiments-suite` eyeballed before `done`.
- The workspace spawns `experiment --list --json` on open and on explicit
  refresh only, never on a tick.

## Out of scope for this slice

Running arms from the app, Fork-as-experiment (mission 531), Compare
Replay, and any statistic beyond what `internal/experiment` computes today.

## Implementation record

`commandem experiment --list [--json]` now emits a versioned, read-only
index over every declared suite. It verifies the frozen protocol revision over
declared scripts and results, reports drift without hiding the suite, retains
native-validator parse limitations, indexes cells, and emits an Open Replay URL
only when a durable run or receipt identity resolves. Unresolved and external
cells retain their source path as an archive reference.

The manifest declares the controlled gate contrast, the preregistered but
unrun receipt-comprehension study, ImpossibleBench, and VAKRA alongside the six
existing internal suites. The Experiments view (a main-window pane since 2026-11-04, formerly a sheet) renders the suite index and
detail as one bounded document, including hypotheses, thresholds, stopping
rules, controls, amendments, subject/cost caps, Wilson intervals, exact paired
comparisons, source hashes, null/not-run states, and per-cell Replay links. It
loads only on open and explicit refresh; it cannot execute a study or spend.
