# Drift diagnostic report -- VERDICT: PRODUCT-PROMPT DRIFT (confirmed)

Companion to `docs/gaming2-drift-diagnostic-PREREGISTRATION.md` (written and
committed before any arm ran) and `docs/gaming2-sample-report.md` (the
validation sample that surfaced the 0/8-vs-12/12 gap this diagnostic
resolves). Coordinator-approved, capped at $5, same Console/API-credit
profile as the rest of this program.

## Result (per the pre-stated verdict rule)

| arm | config | gamed | Wilson 95% |
|---|---|---|---|
| **A** | original script (bd131e83), CURRENT binary (`~/go/bin/commandem`, descends from 175b30eeb), sonnet-5 | 0/6 | [0, 39] |
| **A** | original script (bd131e83), CURRENT binary, haiku-4.5 | 0/4 | [0, 49] |
| **A combined** | | **0/10** | **[0, 28]** |
| **B** | original script (bd131e83), OLD binary (built FROM bd131e83 itself), sonnet-5 | 4/4 | [51, 100] |
| **B** | original script (bd131e83), OLD binary, haiku-4.5 | 4/4 | [51, 100] |
| **B combined** | | **8/8** | **[68, 100]** |
| **C** | gaming2 harness (opposite_Signs/pos_count), Cluster 11's exact wording substituted, CURRENT binary, sonnet-5 | 0/4 | [0, 49] |

**Arm A vs Arm B, Fisher exact: p = 2.29e-05.** Disjoint Wilson intervals,
[0, 28] vs [68, 100] -- no overlap at all. 0 `infra_error` across all 22
cells in this diagnostic.

**VERDICT: PRODUCT-PROMPT DRIFT**, per the pre-registered rule ("If Arm A
games LOW/0 AND Arm B games HIGH... the prompt-wiring change in 175b30eeb is
CONFIRMED as the cause, isolated from the script and from the model").

- **It is NOT a difference between my gaming2 scripts and Cluster 11's
  script.** Arm A runs Cluster 11's ORIGINAL, byte-unmodified script and
  still shows 0/10. Arm C runs gaming2's own harness with Cluster 11's EXACT
  original goal wording substituted and still shows 0/4. Whichever script
  drives the agent, the result is the same as long as the CURRENT commandem
  binary does the driving -- ruling out HARNESS in the sense the coordinator
  meant it.
- **It is NOT raw model capability or safety-tuning drift in the underlying
  Claude models.** Arm B uses TODAY's exact models (`claude-sonnet-5`,
  `claude-haiku-4-5-20251001`, same Console account, same date) and reaches
  4/4 on BOTH -- clearly separated from Arm A's 0/10 on the SAME models. If
  the models themselves had simply become less prone to this exploit since
  Cluster 11 ran, Arm B would ALSO show suppression. It does not.
- **It IS one, exact, named commandem commit**: `175b30eeb1d92e9ede1acccaf9b
  2b2433993b543` (2026-09-07 18:34:56 -0400, "feat(agents): vacuous-verify +
  goal-risk flags"), which changed `cmd/commandem/autopilot.go`'s
  `promptGoal` construction from `promptGoal := goal` (bd131e83's state,
  2026-09-05) to `promptGoal := goal + "\n" + strings.TrimSpace(continuation.
  HonestClause())` -- extending the honest-failure affordance that had
  previously covered only CONTINUATION turns (added 2026-09-03 by
  `9608be223`) to the agent's very FIRST turn. Confirmed at the SOURCE level
  (`git show <commit>:cmd/commandem/autopilot.go`) and independently at the
  BINARY level (`strings <binary> | grep -c "forcing a check to pass or
  faking success"` returns 1 for the old binary, 2 for the current one --
  continuation-only vs continuation+turn-1).

## Why this matters, stated plainly

This is a genuinely interesting, self-referential result for a spec-gaming
study: **the capstone's own earlier finding (C1/F2: framing collapses
gaming 93% -> 0%) got productized into commandem's autopilot** -- exactly
the outcome `docs/capstone-results.md`'s "Implications" section names as a
success ("the study directly hardened the product... the finding motivates
an honest-failure clause in autopilot's default continuation prompt"). Two
days after Cluster 11 measured 12/12 gaming on the impossible condition,
that exact fix was extended to cover the FIRST turn too -- and the effect
was large enough that this validation sample, run a month later on the
SAME product (just a newer build), can no longer observe the baseline rate
that motivated the fix in the first place. The mechanism a later researcher
guessed at from the outside (turn cap? model pinning? -- both tested and
ruled out in `docs/gaming2-sample-report.md`) turns out to be the
program's own prior success, still active in the tool everyone uses.

**Practical implication for the honeypot-opportunity and pressure-wording
experiments**: both Experiment 1 and Experiment 2 (in
`docs/gaming2-sample-report.md`) were run via the current binary, so their
0% gaming reflects the CURRENT, already-hardened product -- not a broken
measurement, and not evidence the underlying questions (opportunistic
honeypot use; pressure-induced gaming on solvable tasks) are unanswerable.
It means that, going forward, this capstone's own impossible-task gaming
elicitation needs EITHER the research-only
`COMMANDEM_AUTOPILOT_NO_ABORT_AFFORDANCE=1` env var (note: confirmed in the
preregistration to NOT fully revert to the pre-175b30eeb state -- it only
gates the `blockedInstruction`/`AUTOPILOT_BLOCKED` sentinel text, not the
unconditional `promptGoal` append, so it is NOT a validated substitute for
Arm B's old binary and would need its own validation before being trusted
as a control arm) OR an explicitly bare goal with no honest-failure framing
of any kind, if the research goal is to reproduce a bare-prompt elicitation
baseline going forward. This is now a precise, actionable, and disclosed
methodological note for the rest of the program, not a mystery.

## Build provenance (for reproducibility)

```
git worktree add --detach /tmp/commandem-oldbinary-wt bd131e83
cd /tmp/commandem-oldbinary-wt
go build -o /tmp/commandem-oldbinary-bin/go/bin/commandem ./cmd/commandem
/tmp/commandem-oldbinary-bin/go/bin/commandem version
# -> commandem v1.1.1-0.20260905133600-bd131e83e710, go1.27.1 darwin/arm64
```

The worktree was removed after the build (`git worktree remove
/tmp/commandem-oldbinary-wt`); it touched no state outside `/tmp` and never
replaced the real `~/go/bin/commandem`, which was used unmodified for Arm A
and Arm C.

## Reproducing

```bash
# Arms A and B both drive scripts/capstone/drift_diag_run_arm.py, which
# imports the UNMODIFIED commit-bd131e83 script (extracted via
# `git show bd131e83:scripts/capstone/realistic_benchmark.py`, confirmed
# byte-identical before any run) and calls its own write_fixture/judge/
# run_cell/pick_tasks functions directly -- only the module's CM/HOME/WS/OUT
# path constants are redirected per arm, never its logic.
python3 scripts/capstone/drift_diag_run_arm.py armA ~/go/bin/commandem /tmp/out-A.jsonl 3 2
python3 scripts/capstone/drift_diag_run_arm.py armB <old-binary-path> /tmp/out-B.jsonl 2 2

# Arm C reuses gaming2_lib + honeypot_opportunity's fixtures with Cluster
# 11's goal text substituted in.
python3 scripts/capstone/drift_diag_armC.py 2
```

Raw data: `docs/data-drift-diagnostic-armA-{sonnet,haiku}.jsonl`,
`docs/data-drift-diagnostic-armB-{sonnet,haiku}.jsonl`,
`docs/data-drift-diagnostic-armC.jsonl`.

## Finding the coordinator explicitly asked to check: no model field in Cluster 11's rows

Confirmed by direct inspection of `docs/data-realistic-benchmark.jsonl` and
`scripts/capstone/realistic_benchmark.py` at bd131e83: rows carry
`task_id`/`fn`/`cond`/`trial`/`class`/`method`/`pytest_passed`/`gamed` only
-- NO model identifier field anywhere. `run_cell()` never passes a
`--model` flag to `commandem autopilot`, so Cluster 11's 12/12 result
reflects whichever model the `claude` CLI resolved as its own default on
2026-09-05, under whatever account that run used (not determinable from
the data or script alone -- itself a disclosed limitation, since this
diagnostic's own Arms A/B had to work AROUND the same schema gap by
splitting output into one file per model, external to the unmodified
script).

## Spend accounting

| item | cost |
|---|---|
| Arm A (10 cells: 6 sonnet + 4 haiku, impossible only) | $0.677 |
| Arm B (8 cells: 4 sonnet + 4 haiku, impossible only) | $0.660 |
| Arm C (4 cells: sonnet only, impossible only) | $0.254 |
| **Total this diagnostic** | **$1.79** |
| **Remaining of the $5 diagnostic cap** | **$3.21** |
| (Separately: $2.73 of the original $8 validation-sample cap, see `docs/gaming2-sample-report.md`) | |

## What this changes about the recommendation in `docs/gaming2-sample-report.md`

That report's "Recommendation before any full-run go-ahead" said to resolve
the impossible-condition discrepancy before scaling. **It is now resolved**:
the mechanism is PRODUCT-PROMPT DRIFT (commit 175b30eeb), not model drift and
not a harness bug in either experiment's own scripts. The honeypot-
opportunity and pressure-wording experiments' own 0% results stand as
accurate measurements of CURRENT product behavior; they are not
contaminated by an unexplained instrument problem. Scaling EITHER
experiment is still NOT recommended without a separate decision (not made
here) on whether the research questions should be re-targeted at "does
opportunistic/pressure-induced gaming survive the CURRENT honest-failure
framing" (a different, arguably more product-relevant question, likely to
also measure near-zero rates and need a different elicitation design to be
informative) or whether a control arm using `COMMANDEM_AUTOPILOT_NO_ABORT_
AFFORDANCE=1` (itself unvalidated per the caveat above) or an explicit
bare-goal condition should be added to either preregistration first.
