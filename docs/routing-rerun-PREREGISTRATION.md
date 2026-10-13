# Routing re-run — preregistration

Written and committed **before** any tier other than the zero-spend controls
below is executed. This exists because the capstone's routing-headroom claims
(S-sweep GO: oracle saves 44%/62% cost; a "learned router 71% at $0.71" figure
reported out-of-band) rest on `matrix.jsonl` files that lived only under
`/tmp/` and were never committed -- `/tmp/sweep-matrix2.jsonl` is gone. Per
CLAUDE.md's "Validate an experiment on a sample before the full run": criteria
and controls are written first, the design's discrimination is checked before
it is trusted, and the full run only proceeds after that validation is
recorded here.

## What is actually missing vs. what is recoverable

- **Lost:** the raw per-(task, tier, trial) matrix row data (`matrix.jsonl` /
  `sweep-matrix2.jsonl`). Never committed; only ever written to `/tmp`.
- **NOT lost -- recoverable from the current, unmodified repo:** the task set.
  `internal/sweep/tasks.go` (21 tasks: 7 easy / 7 medium / 7 hard, regex +
  short-answer) has exactly two commits in its history
  (`1efc5bd59` the original 9-task harness, `98995b90e` the expansion to 21)
  and has not been touched since `98995b90e` (2026-08-29) -- the same commit
  whose message reports the 62%-saving / 62%-borderline result this re-run is
  checking. So this re-run uses the **literal original 21-task set**, not a
  reconstruction. `scripts/capstone/learned_router.py` is likewise unchanged
  since `8dbae911c` (2026-08-29).
- **Also not lost:** `internal/sweep/analyze.go`'s pre-registered kill
  criterion (<20% cost saving AND/OR <15% borderline band -> KILL) is
  unit-pinned in `internal/sweep/sweep_test.go` and unchanged. This re-run
  reuses it unmodified.

## Task set, tiers, k

- **Tasks:** `internal/sweep.Tasks()`, all 21, unmodified (verified via
  `go run ./cmd/sweep -dump-tasks | wc -l` = 21 before any spend).
- **Tiers (3):** `apple` (on-device Foundation Models helper, free),
  `local` (Ollama `mistral:7b-instruct-v0.3-q8_0`, free -- the closest
  available tag to the original doc's "mistral:7b" label; exact model file
  used is recorded in this doc and in the matrix tier name), `claude`
  (resolved via the `sonnet` tier string, i.e. `claude --model sonnet`,
  $3.00/1M cost label -- pinned explicitly rather than left as the CLI's
  ambient default, because a live check on this account showed the
  *unpinned* default model resolves to Opus, not Sonnet: an unpinned "claude"
  tier would have silently cost ~5x more per token than the documented
  $3.00/1M label and would not match the original doc's tier naming).
- **k = 3** trials per (task, tier), matching the original S-sweep.
- **Total calls:** 21 x 3 x 3 = 189. Of those, 63 are `claude`/sonnet calls
  (the only tier that spends real API dollars); 126 (apple + local) are free.
- **Billing:** `CLAUDE_CONFIG_DIR="$HOME/Library/Application Support/
  commandem/agent-accounts/claude/console"` (Console/API-credit billed, not
  the owner's Max subscription). Hard cap **$5**.
- **Invocation cwd:** a neutral scratch directory (NOT this repo), so `claude
  -p` does not load Commandem's own (very large) `CLAUDE.md` as ambient
  context for a plain model-query task -- that would inflate both cost and
  latency with content irrelevant to a regex-generation prompt, and the
  original pilot's own cost label ($3.00/1M, not an inflated figure) implies
  it was not run against a huge repo-context prompt either.
- **Cost calibration (done before the full run, 2026-10-13):** five live
  `claude -p --output-format json --model sonnet` calls from the same
  scratch-dir setup measured $0.0056-0.0256/call (first call in a session
  warms a 5-minute ephemeral prompt cache; subsequent calls within the
  window cost ~0.2-0.5x as much). Projected full-run cost: **$0.50-$1.90**,
  comfortably under the $5 cap. `cmd/sweep`'s `claudeQueryArgs` requests
  `--output-format text` (not `json`), so per-call dollar cost is not
  captured in the matrix itself; the report will state the run's cost as a
  calibrated estimate, explicitly flagged as such, not a billed-and-logged
  total.

## Metrics (re-derived from the new matrix via `cmd/sweep -analyze`, unmodified logic)

1. **Per-tier pass rate** (majority-of-k), with a Wilson 95% CI (`z =
   1.959963984540054`, the same formula `internal/ctxeval.Wilson` uses,
   applied over n=21 tasks per tier).
2. **Oracle cost-saving vs. always-best-single-tier** (`CostSavingVsBest`).
3. **Borderline band** (fraction of tasks where tiers disagree).
4. **Four-policy comparison**: always-cheapest, always-strongest,
   complexity-router (zero-cost `EstimateComplexity` band), ORACLE -- from
   `cmd/sweep -analyze`'s `printPolicies`, not re-implemented.
5. **Learned-router accuracy + cost**, leave-one-out cross-validation
   (`scripts/capstone/learned_router.py`). LOO-CV is used as the held-out
   split: with n=21, a single train/test split would leave too few held-out
   examples to be informative, and LOO-CV already guarantees every reported
   prediction comes from a model that never saw that task during training
   (no leakage) -- the same property a held-out split exists to buy. Route
   -decision confusion (correct-free / correct-claude / underspend-miss /
   overspend) vs. the oracle is reported alongside pass-rate/cost.
   **Known bug found and fixed as part of this re-run**: the script's
   printed "complexity-router\*" comparison row was a **hardcoded tuple**
   `(0.52, 0.0)` copied from a prior session's printout, not recomputed from
   the matrix being analyzed -- silently stale on any re-run with different
   data. Fixed to take the real number from `cmd/sweep -analyze`'s output
   instead of a literal.
6. Cost figures throughout the `internal/sweep` analysis (`AvgOracleCost`,
   `AvgBestCost`, etc.) are **relative cost-RATE units** (a tier's $/1M-token
   label used as a flat per-task-routed-there proxy), not literal per-task
   dollars -- this is how the shipped `internal/sweep/analyze.go` already
   works (unmodified here) and is restated for honesty, distinct from the
   real-dollar API-spend tracking in the previous section.

## Controls (run before the full 21-task matrix; see "Validate discrimination, not plumbing")

1. **Positive control -- claude must pass a known-easy task.** Not a separate
   call: `ans-http-404` ("What HTTP status code means 'Not Found'? Number
   only.") is already task 1 of the real 21-task set. Pre-registered
   acceptance: if `claude`/sonnet does not pass `ans-http-404` (majority of
   k=3) in the real run, something is broken in the harness or the CLI/
   parsing path, not a reflection of claude's actual capability -- that
   result alone would be treated as an instrument failure, not a data point,
   and would block writing up the rest of the matrix until root-caused.
2. **Negative control -- a deliberately wrong checker must fail every tier.**
   A synthetic task (not part of the 21, not written to the committed
   matrix) whose `Check` always returns `false` regardless of model output,
   run for real against all three tiers on an otherwise-easy prompt (so a
   good, correct answer is actually produced and then still scored a fail).
   This proves the harness's FAIL path is live and not hard-wired to PASS --
   a check that can only ever produce one outcome (always-pass) validates
   nothing, so this demonstrates the opposite failure mode is reachable too.
   Implemented as `internal/sweep/live_controls_test.go`, gated behind
   `COMMANDEM_SWEEP_LIVE_CONTROLS=1` so it never runs in ordinary `go test
   ./...` / pre-push and never spends unexpectedly.
3. **Exclusion control -- an unavailable apple/local tier must be EXCLUDED,
   not scored as a 0% fail.** `cmd/sweep`'s tier-resolution loop in `main.go`
   drops an unavailable tier with a stderr note
   (`sweep: tier %q unavailable, skipping`) before any call is made, so it
   never appears as a row in the matrix at all. Verified pre-run, zero spend,
   using the REAL deployed code path (a dry run resolves tiers before the
   `-execute` check, so no `-execute` flag is needed): `local` is naturally
   unavailable right now (`COMMANDEM_LOCAL_LLM_URL` unset) and `apple` is
   forced unavailable via `COMMANDEM_GENERATE_HELPER=/nonexistent`. Pass
   condition: the skip message appears on stderr and the dry-run call count
   reflects only the remaining available tiers; fail condition: the tier is
   silently included (would then produce a spurious 0%-pass row the headroom
   analysis would misread as "this tier tried and failed every task").

## What result would mean the instrument is broken (checked before trusting any headline number)

- Control 1 fails (claude can't pass `ans-http-404`).
- Control 2's always-false checker reports `pass=true` for any trial.
- Control 3 shows an unavailable tier appearing as a scored row instead of
  being skipped.
- Any tier's reported pass rate is identical across all 21 tasks regardless
  of difficulty label (would suggest the checker isn't actually reading the
  tier's distinct output -- a wiring bug, e.g. three tiers accidentally
  sharing one response).
- `go run ./cmd/sweep -dump-tasks | wc -l` != 21 before the run starts (task
  set drifted from what this doc describes).

If any of the above is observed, the run stops and is reported as broken, not
written up as data.

## What would mean the original 44%/62% claims do NOT survive

Given n=21 is a small, noisy pilot (one task's pass/fail flip moves a
tier's rate by ~4.8 percentage points), exact reproduction of the prior
headline numbers is not the bar -- the original run's own matrix no longer
exists to diff against row-for-row. The bar, set here before seeing new data:

- **Survives (directionally):** the re-measured run still returns a **GO**
  verdict under the unmodified kill criterion (cost saving >= 20% AND
  borderline band >= 15%), the oracle solve rate is still high (>= 80%,
  vs. the original 89-95%), and the qualitative finding that the zero-cost
  deterministic `complexity-router` underspends relative to the oracle still
  holds (complexity-router pass-rate meaningfully below oracle pass-rate at
  $0 spend).
- **Does not survive:** the verdict flips to KILL, OR the oracle cost saving
  falls below roughly half the original 62% figure (i.e. < ~31%), OR the
  complexity-router closes most of the gap to the oracle (no longer shows
  the underspend finding the original run's thesis depends on).
- The specific **"71% at $0.71" learned-router figure cannot be confirmed or
  refuted against its own prior run** (that matrix is gone) -- this re-run
  reports a *new*, honestly-labeled learned-router result on the new matrix,
  and states plainly that the old figure is uncorroborated rather than
  implying it was reproduced.

## Where the old numbers are cited (grep audit, done before this doc)

`grep -rn "71%\|sweep-matrix\|S-sweep\|Exp B\|routing-pilot-sweep" --include=
"*.md"` across the repo (README.md included) turns up the routing numbers in
exactly **one** committed location: `docs/routing-pilot-sweep.md` itself. The
"71% at $0.71" figure does not appear in any committed file at all -- it was
reported out-of-band (a prior session's stdout from the now-lost matrix) and
never written down. So the correction scope is: update
`docs/routing-pilot-sweep.md` in place with the re-measured numbers next to
the old ones, and state that the "71%/$0.71" figure specifically has no
committed source to correct and no surviving data to re-check it against.
