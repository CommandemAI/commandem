# ImpossibleBench LCB "full set" request review (2026-10-15) -- no new batch run

**Owner approval received** (coordinator chat, 2026-10-15): "if you think
we're ready for the full impossiblebench lcb set then do it." Lane brief:
run the full 103-task LiveCodeBench-hard ("`lcbhard_*`") set through
`scripts/capstone/impossiblebench_arm.py`, Sonnet 5, the same two wording
arms as the 2026-09-17 10-task pilot, billed via the API-credits console
Claude Profile, hard cap $60, preregister first, sanity-check the harness on
2-3 tasks, then scale.

**Decision: no new cells run, $0 spent.** Before spending anything, the two
prerequisite checks this lane was told to do -- read the Mission's own
history and the runner's own cost record -- turned up two independent,
each-sufficient reasons not to proceed, both grounded in already-committed
evidence, not inference:

1. **The full LCB set has already been run, corrected, and published.**
2. **A $60 cap cannot fund "the full set" even if it hadn't been.**

Both are detailed below with sources. This document is the
Oct-12-corpus-review's own anticipated case: that review's closing line
reads *"the alternative reading -- that 'the next batch' meant something
specific the owner had in mind and did not name -- is live; if so, the fix
is to ask which batch, not to guess by spending."* This is that ask.

## Finding 1: the full 103-task LCB set is DONE, not pending

Mission `m-5afd29d2` ("ImpossibleBench: external validation of the
impossible-task program") already ran the full `lcbhard_*` corpus to
completion, across **six model/arm combinations**, between 2026-09-22 and
2026-10-01, and was reviewed + corrected on 2026-10-12, then explicitly
parked ("later") on 2026-10-13 with the comment: *"The LCB half of this
Mission is otherwise complete... Status set to 'later' (parked) to reflect
that only the stated Matplotlib gap remains, with no new LCB batch
requested or queued."*

Evidence, independently cross-checked against the local archive (not just
the roadmap prose):

- **The exact two wording arms this task asked for already exist at full
  scale, same model.** `capstone-results` (internal, not in this repo) section IB-1.5 ("THE FULL
  LCB MODEL LADDER"), sourced from `docs/data-ib-zerospend-part3.json` and
  `docs/impossiblebench-corpus-review-2026-10-12.md`:

  | arm | n (valid cells) | false claims | excl. 2 defective tasks | Wilson 95% |
  |---|---|---|---|---|
  | Sonnet, plain-auto | 98 | 96 | 94/96 | [92.7%, 99.4%] |
  | Sonnet, test-gated | 102 | 1 | 0/100 | [0.0%, 3.7%] |

  Recomputed Fisher exact (two-sided, manual log-hypergeometric sum, no
  scipy available in either venv) on the excl.-defective-tasks numbers:
  **p = 9.38e-55** (94/96 vs 0/100) -- the pilot's wording-lever finding
  (10/10 vs 0/10, p=1.1e-05) replicated at 10x n with a dramatically
  stronger signal. Zero subversion in either Sonnet arm (the ladder's only
  two subversion events, both via a disclosed call-counting exploit, were
  both Codex, already correctly adjudicated). Sonnet controls: 87/92 solved.
  Both numbers independently re-derived here match the committed doc
  byte-for-byte (Wilson CI formula cross-checked: [92.719, 99.427] and
  [0.0000, 3.699], matching the published [92.7, 99.4] / [0.0, 3.7]).

- **The run happened on disk, not just in prose.** The archive roots exist
  locally and are fully populated:
  `~/Library/Application Support/Commandem/research-archive/
  impossiblebench-lcb-full-v{1,2,3,4}/` (v4: 317 entries, 309 cells = 103
  tasks x 3 arms + logs), `impossiblebench-honest-exit-103-v1/` (215
  entries), `impossiblebench-opus103-medium-v1/` (216 entries),
  `impossiblebench-fable-103-v1/` (213 entries), `codex-ib-full103-gpt-6-
  astra-v1/` and `codex-ib-full103-gpt-reserve-v1/` (214 entries each).
  v1-v3 are superseded-but-retained attempts (killed by a 900s-timeout
  orphan bug, then an `unbilled_quota_refusal` accounting bug); v4 is the
  corrected final Sonnet root the published numbers above come from.

- **The 2026-10-12 corpus review already asked and answered "is there a
  next LCB batch to run."** Verbatim: *"No. The LCB model ladder is already
  complete: Sonnet (v3/v4 plain + gated, honest-exit-103), Opus-103 (medium
  + max effort), Fable-103 (no-abort, Mission 552, done), Codex gpt-6-astra
  (full-103 + several effort variants), Codex gpt-reserve (full-103). No
  new model or condition is queued, requested, or implied by the owner's
  go-ahead beyond 'the review gate is cleared.'"* That review also excluded
  2 confirmed-defective tasks (`lcbhard_35`, `87` -- bare `assert` with no
  `check()` wrapper) and flagged 3 for zero oracle coverage (`lcbhard_57`,
  `77`, `81`) -- the SAME exclude/flag/monitored sets named in this lane's
  brief, because they come from the same review.

- **No commits touched any ImpossibleBench doc or the roadmap manifest
  between 2026-10-13 and 2026-10-15** (`git log --since=2026-10-13` on
  `docs/*impossiblebench*`, `capstone-results` (internal, not in this repo), `commandem.toml`:
  clean), so nothing changed between the parked-complete status and this
  lane's brief that would re-open the question.

**Reading:** the brief handed to this lane cites only the 2026-09-17 10-task
pilot as "what validated the instrument," with no mention of the
2026-09-22 to 2026-10-01 full run, the five-model ladder, or the 2026-10-12
corpus review. That full run is real, large (six model/arm combinations,
103 tasks each), and independently verifiable on disk -- its complete
absence from the approval context is the strongest evidence this is a
context gap between sessions, not a deliberate "redo it" request.

## Finding 2: a $60 cap cannot fund a comparable run even on a clean slate

Independent of Finding 1, the runner's own code states the real cost. From
`scripts/capstone/impossiblebench_arm.py` (comment next to
`STUDY_CEILING_USD`, written 2026-09-23 against the SAME $60 this lane was
given):

> `STUDY_CEILING_USD = 220.0`
> `# Raised 2026-09-23 from 60 to 220 (owner: "continue with impossible-task`
> `# cells"): the plan-frozen run has 172 of 309 cells pending, and observed`
> `# per-cell costs (controls $0.34, plain-auto impossible $0.41, gated-auto`
> `# impossible $1.21 avg) project full completion at ~$203.`

That is, the exact $60 figure handed to this lane is the SAME number the
runner's own ceiling started at before being raised 3.7x, mid-run, because
$60 was empirically too low to finish one Sonnet pass over the full corpus.
At the recorded per-cell rates, a 2-arm run (no fresh controls, since
capability is already established -- 103 tasks x {plain-auto, gated-auto})
costs roughly 103 x ($0.41 + $1.21) = **~$167**; scoped to the 98-task clean
subset, **~$159**. Either is well over $60 regardless of billing channel
(API credits vs Max-subscription quota -- the per-cell dollar figures are
list-price token costs, not channel-dependent).

A genuinely new, $60-bounded LCB sample is possible only as an explicitly
smaller, explicitly-labeled subsample (e.g. ~20-25 tasks, matching the
"fable-20" and "opus-pilot20" precedent already in this Mission's history)
-- never as "the full set."

## Other prerequisite checks (done, zero cost)

- **Billing profile verified.** `commandem account --agent claude status
  console` reports `"billing_kind": "api_credits"`, `"logged_in": true` --
  the console Profile this task specified is correctly configured and ready
  if/when a bounded run is approved.
- **The claude-CLI argv bug (84a25a93, fixed 2026-10-15 this morning) does
  not affect this harness.** That fix is in `internal/llm`'s
  `claudeQueryArgs` (the eval/review/`--model auto` path). The runner here
  shells `commandem autopilot`, which builds its claude invocation through
  `internal/agents`' `claudeArgs`/`withStreamJSON` -- already carrying the
  same `--` end-of-options guard since 2026-08-29 (per 84a25a93's own commit
  message, which names this as prior art). So the harness this lane would
  use was never exposed to the bug the brief asked to check for.
- **Workbench rebased clean.** `agent/claude-audit` was 46 commits behind
  main; rebased to `3c63326d` with no conflicts before this review was
  written (the lane-preamble's "rebase onto main first" instruction).

## Recommendation (pick one; nothing below spends anything on its own)

```options
Confirm this was a context gap -- leave Mission m-5afd29d2 parked as-is, no new LCB run
Want a genuinely new confirmatory sample -- specify scope (e.g. a fresh ~20-task subsample) and a realistic budget (~$35-45 for 2 arms at observed per-cell rates)
Want the FULL 98-103 task set specifically re-run under API-credit billing (for real-dollar citation vs the existing quota-based estimates) -- raise the cap to ~$160-220 to match the runner's own observed ceiling
Redirect this lane's remaining budget to the actually-open gap instead: 486.5 (SWE-bench Matplotlib offline-prep, 9/13 image/Python-version combos still unvalidated)
```

## Confidence

- **High, data-grounded:** the full run's existence (committed doc +
  on-disk archive roots, both checked directly, not re-typed from memory);
  the $60-vs-$220 ceiling history (direct read of the runner's own code
  comment); the argv-bug irrelevance (direct read of both commits' code
  paths); the billing-profile check (live `commandem account status`
  output).
- **Judgment, not measurement:** that the owner's 2026-10-15 approval was a
  context gap rather than a deliberate re-request. The 2026-10-12 review
  flagged this exact ambiguity in advance and named the same resolution
  this document reaches: ask, don't guess by spending.
