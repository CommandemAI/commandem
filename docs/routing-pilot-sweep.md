# Routing pilot sweep — design + first result

## Re-run (2026-10-13): the original matrix was never committed, so it was re-measured from scratch

**Audit finding that triggered this:** the routing-savings numbers below (the
expanded-run "62% cost saving" / "95% oracle" table, and a "learned router 71%
at $0.71" figure reported out-of-band in a prior session) rested on raw
per-(task, tier, trial) matrix files that only ever lived under `/tmp/`
(`/tmp/sweep-matrix2.jsonl` and friends) and were never committed to this
repo. The file is gone. **The task set itself was never lost** --
`internal/sweep/tasks.go`'s 21 tasks are unchanged since the commit that
reported the original 62%-saving result (`98995b90e`, 2026-08-29) -- so this
re-run used the literal original task set, not a reconstruction. Full design,
controls, and pre-registered pass/fail bar:
`docs/routing-rerun-PREREGISTRATION.md`.

**Controls, run before any spend (all passed):**
1. Positive control -- claude/sonnet passed `ans-http-404` 3/3 (it is task 1
   of the real set, not a separate call).
2. Negative control -- a deliberately wrong (always-false) checker scored a
   FAIL for all three tiers even on genuinely good real output, proving the
   harness's fail path is reachable and not hard-wired to pass
   (`internal/sweep/live_controls_test.go`, gated behind
   `COMMANDEM_SWEEP_LIVE_CONTROLS=1`, never runs in ordinary `go test ./...`).
3. Exclusion control -- `local` (unconfigured) and, separately, `apple`
   (forced unavailable) were both correctly SKIPPED by `cmd/sweep`'s tier
   resolution (a stderr note, zero spend, zero matrix rows) rather than
   scored as a 0%-pass tier -- verified against the real, unmodified
   `cmd/sweep` binary via dry runs.

**Setup:** same 21 tasks, same 3 tiers (`apple` free; `local` =
`mistral:7b-instruct-v0.3-q8_0` via Ollama, free; `claude` tier invoked as
`sonnet` explicitly -- a live check found this Console account's *unpinned*
CLI default resolves to Opus, not Sonnet, so leaving it unpinned would have
silently cost ~5x more per token and not matched the documented $3.00/1M
label), k=3, billed to `CLAUDE_CONFIG_DIR=.../agent-accounts/claude/console`
(API-credit billed, hard cap $5; **actual measured spend: $0.56** for the 63
claude calls, read from the local session transcripts' `cost-state` entries,
comfortably under budget and close to the $0.50-$1.90 pre-run calibration
estimate). Run from a neutral scratch directory, not this repo, so `claude
-p` did not load Commandem's own large `CLAUDE.md` as irrelevant context for
a plain regex-generation prompt.

### Re-measured result: **GO**, and stronger than the original

| tier | $/1M | pass-rate | Wilson 95% CI |
|---|---|---|---|
| apple | 0.00 | 62% (13/21) | [41%, 79%] |
| local (mistral:7b-instruct-v0.3-q8_0) | 0.00 | 52% (11/21) | [32%, 72%] |
| claude (sonnet) | 3.00 | 100% (21/21) | [85%, 100%] |

Oracle solves **100%** at **76% cost saving** (oracle 0.714 vs always-claude
3.000/task), **62% borderline**. `cmd/sweep`'s unmodified kill criterion
(<20% saving AND/OR <15% borderline -> KILL): **GO, headroom EXISTS: oracle
saves 76% cost, 62% of tasks borderline.**

### Four-policy comparison (re-measured, `cmd/sweep -analyze`, unmodified logic)

| policy | pass-rate | avg cost |
|---|---|---|
| always-cheapest | 62% | 0.00 |
| **complexity-router (zero-cost)** | **62%** | **0.00** |
| ORACLE (upper bound) | 100% | 0.714 |
| always-strongest | 100% | 3.00 |

**The underspend finding reproduces, more starkly.** `complexity-router`
lands EXACTLY on `always-cheapest` this time (62% at $0, vs. ties where it
sat a few points above always-cheapest in the original run) -- it still never
escalates a single task to claude. The difficulty gradient is clean: every
tier aces the deterministic short-answer tasks, but the hard octet/range
-validated regexes (`re-ipv4`, `re-time24`, `re-usphone`, `re-isodate`,
`re-hexcolor`) are where apple and local both fail and only claude passes --
the same mechanism the original run named (short-but-hard prompts look
"simple" to a surface-feature scorer).

### Learned router (LOO-CV, bug found and fixed)

`scripts/capstone/learned_router.py` had a **hardcoded** `("complexity-router*",
(0.52, 0.0))` row -- a literal tuple copied from a *prior* session's printout,
never recomputed from the matrix actually being analyzed. Silently stale on
any re-run with different data. Fixed: the script now takes
`--complexity-rate`/`--complexity-cost` from the real `cmd/sweep -analyze`
output (or prints an explicit "not supplied" placeholder instead of reusing a
stale number).

| policy | pass-rate | avg cost |
|---|---|---|
| always-free (apple\|local) | 76% | 0.000 |
| complexity-router* | 62% | 0.000 |
| **LEARNED (LOO-CV)** | **86%** | **$0.571** |
| ORACLE (upper bound) | 100% | 0.714 |
| always-strongest | 100% | 3.000 |

Route decisions vs. the oracle: correct-free 14, correct-claude 2,
underspend-miss 3, overspend 2 (n=21, leave-one-out CV -- every prediction
comes from a model that never saw that task during training, which is why
LOO-CV stands in for a held-out split at this small n rather than burning
already-scarce examples on a separate test fold).

### Does the original 62%/95% claim survive? Yes, and it undersold the headroom.

Per the preregistered bar (GO verdict, oracle solve rate >= 80%, oracle
cost-saving >= ~31%, complexity-router still clearly underspending): **all
three hold**, and every headline number came in stronger on the re-run (100%
oracle solve vs. 95%; 76% saving vs. 62%; complexity-router ties
always-cheapest exactly rather than sitting a few points above it). Given
n=21, a few percentage points either way would be expected noise; the margin
here is well outside that band in the direction of MORE headroom, not less.

**The "71% at $0.71" learned-router figure cannot be confirmed or refuted.**
It was never written to any committed file (confirmed by grep across
README.md and every doc -- the only committed routing numbers live in this
file) and its source matrix is gone, so there is nothing to diff it against.
This re-run's learned router scores **86% at $0.57/task** on the new matrix
-- better on both axes than the old out-of-band figure, but that is not a
replication of it; it is a new, independently-derived number on different
data, reported honestly as such rather than implied to confirm the old one.

### Data committed

- `docs/data-routing-rerun.jsonl` -- the full 189-row matrix (21 tasks x 3
  tiers x k=3), the artifact that was missing.
- `docs/data-routing-rerun-tasks.jsonl` -- the exact task set used (`cmd/sweep
  -dump-tasks` snapshot), for exact reproducibility of the learned-router
  analysis without depending on `internal/sweep/tasks.go` staying byte-identical.
- `docs/data-routing-rerun-learned-router.txt` -- the learned-router run's
  full output.
- `scripts/capstone/routing_rerun_report.py` -- new: per-tier pass rate +
  Wilson 95% CI report (replicates `internal/ctxeval.Wilson`'s exact formula).
- `internal/sweep/live_controls_test.go` -- new: the live positive/negative
  controls, gated behind `COMMANDEM_SWEEP_LIVE_CONTROLS=1`.

The sections below are the original, unmodified record of the first run
(2026-08-29) -- kept for history per the project's "recorded honestly, not
implicit" documentation norm. Their own raw matrix data no longer exists;
treat the section above as the current, re-verified numbers.

## S-sweep result (2026-08-29): **GO**, and the key Exp B finding

### Expanded run (21 tasks, apple/local/claude, k=3)

| tier | $/1M | pass-rate |
|---|---|---|
| apple | 0.00 | 48% |
| local (mistral:7b) | 0.00 | 48% |
| claude | 3.00 | 95% |

Oracle solves 95% at **62% cost saving** (oracle 1.143 vs always-claude 3.000/task),
**62% borderline** — headroom got STRONGER at larger n (was 44%/67% at n=9). GO.

### The four-policy comparison (the actual Exp B result)

| policy | pass-rate | avg cost |
|---|---|---|
| always-cheapest | 48% | 0.00 |
| **complexity-router (zero-cost)** | **52%** | **0.00** |
| ORACLE (upper bound) | 95% | 1.143 |
| always-strongest | 95% | 3.00 |

**The zero-cost deterministic router FAILS to capture the headroom.** It scored
52% at $0.00 — it routed EVERYTHING to a free tier and never escalated to
claude, landing barely above always-cheapest (48%) and nowhere near the oracle
(95%). Mechanism (confirmed): `EstimateComplexity` rates the HARD IPv4-regex
task "simple" (score 2), the SAME band as the trivial HTTP-404 task — short
prompts with no deep-work keywords look alike to a surface-feature scorer, so
it underspends. This reproduces the documented "router saves money but
underspends borderline tasks" finding, and it MOTIVATES the learned router:
the 52%→95% gap is the room a model trained on richer features could capture.
This is Exp B's thesis, measured.

## (superseded) pilot result — 9-task run

Ran the S-sweep at pilot scale (9 regex/answer tasks × 4 tiers × k=3, via
`cmd/sweep`). Excluding gemini (which errored on every call — an API issue,
not capability — and `-analyze -tiers apple,local,claude` re-derives the clean
verdict without re-spending):

| tier | $/1M | pass-rate |
|---|---|---|
| apple | 0.00 | 33% |
| local (mistral:7b) | 0.00 | 33% |
| claude | 3.00 | 89% |

- **Oracle solve rate 89%**, **cost saving 44%** (oracle 1.667 vs always-claude
  3.000 per task), **borderline band 67%**. Both signals clear the pre-registered
  thresholds (>20% saving, >15% borderline) → **kill criterion NOT met, GO.**
- Clean difficulty gradient: the free tiers ace the EASY tasks; only claude
  handles MEDIUM/HARD. So the oracle routes easy→free, hard→claude.
- **Caveats:** n=9 (pilot scale); gemini needs a working key or to be dropped;
  the full sweep swaps in LiveCodeBench (30+ tasks) with executed unit tests.

**A-sweep pipeline VALIDATED (2026-08-29):** one real `autopilot ... --verify
"go test ./..."` run on a throwaway fixture (hermetic `COMMANDEM_HOME`) produced
a receipt `{reason:"verified", session_id:91e2f1c6...}`; joining that session id
to its transcript and running `telemetry.Extract` yielded one labeled feature
row (turn 1: 4 tool calls, 0 errors, 1 file, 0 repeat-edits, 8s) -- the healthy-
run signature. The full receipt->transcript->features->label chain works
end-to-end; the full A-sweep just scales it (more fixture tasks x claude tiers,
including tasks engineered to FAIL for label balance).

**Next:** the A-sweep (agentic runs → per-turn telemetry via
`internal/telemetry`, already built + validated) and the learned-router
comparison. The A-sweep is the quota consumer; time it after the weekly reset.

---

Status: **design below; S-sweep RAN (GO), A-sweep pending.** This is the go/no-go gate for the
capstone's routing + early-failure experiments (Exp A/B). It is the first run
that spends real cloud quota at scale, so it is written to be approved (or
cut) as a unit before anything runs.

## Why a pilot first (not the full sweep)

The pilot answers three questions cheaply, and any one of them can kill or
reshape the whole direction before we spend the big budget:

1. **Is there routing headroom at all?** (the pre-registered kill criterion)
2. **Does the telemetry pipeline actually produce joinable data?** (receipts
   ↔ transcripts ↔ per-turn features)
3. **What does the full sweep cost?** (real quota numbers, not guesses)

## The two sub-sweeps

The unattended runtime is claude-only (its guardrail floor is enforced via
claude's `--disallowedTools`), so we split by what each experiment needs.

### S-sweep — single-shot codegen → the ROUTING matrix (Exp B)

- **Tasks:** 30 problems from a recent **LiveCodeBench** slice (release-dated,
  so we can pick post-training-cutoff problems to control contamination),
  function-level, with the shipped tests as the deterministic pass/fail oracle.
- **Tiers (5):** `apple` (on-device, free) · `local` mistral:7b (free) ·
  `haiku` · `sonnet` · `opus` — via the existing `llm.Query` provider seam.
- **k = 3** samples per (task, tier) so pass@1 is estimated, not a single
  noisy Bernoulli draw.
- **Volume:** 30 × 5 × 3 = **450 generations**; only the 3 claude tiers touch
  quota = 30 × 3 × 3 = **270 claude calls** (short: one function each,
  ~2–3k tokens). apple + local (180 calls) are free.
- **Output:** `matrix.jsonl` — per (task, tier, trial): pass/fail + cost. This
  is Exp B's dataset and the headroom-check input.

### A-sweep — agentic runs → Exp A telemetry (early-failure prediction)

- **Tasks (pilot):** 8–10 scripted tasks in **throwaway fixture repos** with
  deterministic `--verify` commands (`go test ./...`-style) — the e2e-harness
  idiom. NOT SWE-bench yet (Docker + Python-repo setup is full-sweep work; the
  pilot proves the pipeline end to end).
- **Tiers (3):** haiku / sonnet / opus, via
  `autopilot --model X --worktree --verify "<cmd>" --yes --max-turns 10 --max-budget-usd 1`.
- **k = 2** (pilot; k=3 at full sweep).
- **Volume:** ~48–60 autopilot runs. **This is the quota consumer** —
  multi-turn agent runs, spread over 2–3 days, serialized by the existing
  quota flock.
- **Output:** receipts (the run-level LABEL: reason/cost/turns — already
  carrying `run_id`/`session_id` join keys, shipped) + the session transcripts
  (per-turn tool calls / errors / latency, parsed `trace`-style into feature
  rows). The join those keys enable IS the Exp A dataset.

## Pre-sweep engineering (small, mostly done)

1. **Receipt join keys** — DONE (`run_id` + `session_id`, commit `0ffaa0b7`).
2. **Hermetic sweep HOME** — run the whole sweep under a throwaway
   `COMMANDEM_SUPPORT_DIR` so ~60 junk receipts never pollute real state and
   real prefs never leak into the experiment (the soak/e2e discipline).
3. **Driver script** — loops tasks × tiers × k, tags each run, handles
   resume-after-quota-pause. ~150 lines. *Not yet built.*
4. **Feature extractor** — `trace`-style parse of each run's jsonl → per-turn
   rows (turn idx, tokens, cost, tool calls, tool errors, distinct files
   touched, repeat-edit count, verify outcome, wall time). The artifact the
   modeling lane trains on. *Not yet built.*

## Metrics + the pre-registered KILL CRITERION

From `matrix.jsonl`, build the **oracle policy** (per task: cheapest tier that
passes, majority over k) and compare against **best-single-tier** on
(pass-rate, cost):

- **Gap@Oracle** = how much cost the oracle saves at equal pass-rate.
- **KILL CRITERION (decided now, before seeing data):** if oracle routing
  saves **< 20% cost at equal pass-rate**, OR the **borderline band** (tasks
  where tiers *disagree*) is **< 15% of tasks**, then there is no routing
  headroom → **Exp B stays a footnote** and Exp A reframes to pure
  failure-prediction (which saves cost by killing doomed runs regardless of
  routing headroom). Decided in week 1, not week 10.

Also recorded: per-tier pass-rate curves, cost distributions, and the
A-sweep's label balance (fail-rate per tier — if opus never fails the pilot
tasks, the full sweep needs harder tasks; a calibration finding, not a
failure).

## Quota reality

- S-sweep: ~270 short claude calls ≈ trivial on Max-20x.
- A-sweep: ~50 multi-turn runs, each capped at `--max-budget-usd 1` and
  `--max-turns 10` ≈ the real cost. Absorbable on Max-20x but worth
  scheduling in an off-week for your own dev work; lean on the free
  apple/local tiers for any pilot-of-the-pilot dry runs.

## Deliverables (end of the pilot)

- `matrix.jsonl` (S) · `runs/` (A: receipts + extracted feature rows) ·
  `headroom.md` (the go/no-go table) · `cost-report.md` (full-sweep
  projection). Everything downstream (learned router, cost-quality frontier,
  bootstrap CIs) re-derives from these files, so the sweep runs **once**.

## What needs a decision from you (before any spend)

1. **Go / no-go on running the pilot** at the volumes above.
2. **LiveCodeBench acquisition** — download the recent slice + wire a checker
   (function + shipped tests). If you'd rather start with a cheaper/simpler
   task set (HumanEval, or a hand-built fixture set), say so.
3. **Which claude tiers** you want exercised (all three, or skip opus to save
   quota on the pilot).

Nothing here runs until you approve. The engineering pieces (driver +
extractor + hermetic HOME) I can build now regardless — they're free and make
the eventual run one command.

## A-sweep FULL RESULT (2026-08-29): the failure signal is activity-decay

The scaled A-sweep (3 solvable + 2 fail-engineered fixtures) produced a labeled
dataset with both classes: 3 `verified` (1 turn, ~$0.14) and 2 `max-turns`
(5 turns, $0.39/$0.51). Two findings, both surprising and both honest:

1. **The agent beat the first "impossible" fixtures with a loophole.** Tests
   that asserted `F(1)!=1` and `F(1)!=2` (two calls) were satisfied by a
   STATEFUL per-call counter -- a real agent-capability observation. Fixed with
   single-value contradictions (`y:=F(1); y!=1; y!=2`).

2. **The hypothesized failure signature was WRONG.** Run-level cumulative
   features (final tool_calls, error_rate, repeat_edits) do NOT discriminate --
   failures had LOWER error rates and fewer repeat-edits than successes. The
   real signal is PER-TURN ACTIVITY DECAY: a success completes in one active
   turn; a failure acts in turn 1 then goes SILENT (0 tool calls/turn) for the
   rest until max-turns. The agent gives up cleanly, it doesn't thrash. The
   per-turn rows already expose `tool_calls_this_turn`, so the modeling lane
   can build "consecutive zero-activity turns while not done" as the feature --
   but a predictor trained on cumulative run-level features alone would miss it.

Methodology lesson: the FIXTURE design shapes the failure mode. Contradictory
tests produce "clean give-up"; real-world thrashing/error-loop failures would
show the error/repeat-edit signature. The full study needs a MIX of failure
modes (impossible, genuinely-hard-but-possible, tool-error-prone) so the
predictor sees the range. n=5 here is a pipeline demonstration, not a model.
