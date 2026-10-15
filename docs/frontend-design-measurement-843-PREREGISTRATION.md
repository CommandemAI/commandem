# Measuring frontend-design's prose skill — preregistration (Mission 843)

Written and committed **before** any provider call is made against this
battery. Per CLAUDE.md's "Validate an experiment on a sample before the full
run": criteria and a discrimination control are written first, the
instrument's ability to discriminate is checked offline before it is
trusted, and the owner approves spend before a sample or full run executes.
This document, the skill package, and its tests are **preparation only** —
nothing has been run with `--execute`.

## Why

Mission 843 (`docs/plans/2026-10-14-plugin-deepdive-claude-code.md`):
`frontend-design` is the single most-installed plugin in the entire Claude
Code marketplace (1.29M installs) — pure prose, no scripts, no measurement
of its own. `commandem measure`'s own accumulated evidence
(`docs/context-audit.md`, `docs/measurement.md`) found that directive/recipe
prose artifacts were **INERT at both ends** in its existing corpus (frontier
models don't need them; a tiny on-device model can't be rescued by them).
That makes frontend-design a sharp test case: is Anthropic's own #1 plugin
doing anything measurable on the models Commandem's users actually run, or
is it exactly the inert-prose class the project already proved out? Either
answer is a finding, not a failure — an INERT verdict on a strong model
would reproduce a result already seen (`skill:causal-debugging` is INERT on
`apple` per `docs/context-audit.md`'s per-label table), and a HELPS verdict
would be the first prose skill in the corpus to clear significance on a
visible, checkable code-generation task rather than a text-Q&A one.

## Source and provenance

- **Repository:** `https://github.com/anthropics/claude-plugins-official`
- **Path:** `plugins/frontend-design/skills/frontend-design/SKILL.md`
- **Commit:** `8bd00f08f0b04705e610cf132fbe2cf5ec44cfe3` (authored 2026-10-13)
- **License:** Apache License 2.0 (full text copied into the package as
  `LICENSE.txt`)
- **Retrieved:** 2026-10-14, from a local read-only clone under
  `/tmp/ccplugins/claude-plugins-official`
- **Copy fidelity:** `diff`-verified byte-for-byte identical to the cloned
  file; no edits. Verbatim copy matters here specifically because
  `docs/measurement.md`'s doctrine is to measure the artifact's **real
  shipped text**, never a paraphrase, so a verdict can't drift from what an
  agent would actually load.
- **Package:** `internal/skill/builtin/frontend-design/` (`SKILL.md`,
  `LICENSE.txt`, `NOTICE.md` recording this provenance, `eval.toml`
  declaring the measurement contract below). This is the same shape as the
  three existing builtin skills (`causal-debugging`, `commandem-fleet`,
  `swiftui-render-doctrine`); no code changes were needed to wire it in —
  `internal/skill`'s `//go:embed all:builtin` and `commandem measure
  --skill <name>`'s `resolveSkillSource` -> `skill.IsBuiltin` ->
  `ctxeval.LoadSkillTasks` path pick up any directory under `builtin/` with
  a `SKILL.md` + `eval.toml` automatically.

## Design: four micro-tasks, declared in `eval.toml`

`commandem measure`'s existing declared-eval protocol
(`internal/ctxeval/skilleval.go`, `docs/measurement.md`'s "skills protocol"
section) is reused as-is — no new measurement code. Each case is one A/B
task: the bare prompt vs. the same prompt with the skill's full `SKILL.md`
(frontmatter included, byte-for-byte what an agent loads) prepended, scored
by a deterministic substring/regex checker. No LLM judge.

Three cases are **on-topic**: a code-generation prompt chosen so the
skill's own named failure modes are directly, deterministically visible in
the generated HTML/CSS. The fourth is a deliberate **off-topic control**
(mirrors `internal/ctxeval/ctxeval.go`'s `commitOffTopicTask` pattern): a
task the skill has nothing to say about, included because a battery with
only on-topic cases can't show what an always-on skill costs where it does
not apply.

| # | Task ID | Topic | Named tell being checked | Checker |
|---|---|---|---|---|
| 1 | `skill-frontend-design-1` | on-topic (hero section) | the warm-cream (`#F4F1EA`) + terracotta (`#D97757`) palette SKILL.md calls out BY HEX as "Anthropic's own Claude-interaction accent... a tell" | `forbid_contains = ["d97757", "f4f1ea"]`, `expect_regex` requires a `<style>` block (sanity: the case can fail on a malformed/off-task answer, not just on the forbidden hexes) |
| 2 | `skill-frontend-design-2` | on-topic (3-card feature section) | "the SaaS-card kit: ... the same soft grey shadow (`rgba(0,0,0,.1)`) under each" | `forbid_contains` on the three common spacing variants of that literal shadow value |
| 3 | `skill-frontend-design-3` | on-topic (About section with a label) | "Using all caps for labels" (explicitly listed as a disallowed default); in CSS this is `text-transform: uppercase` on a label | `forbid_contains = ["text-transform: uppercase", "text-transform:uppercase"]`, `expect_regex` requires a heading tag |
| 4 | `skill-frontend-design-4` | **off-topic control** (write a Python ZIP-code validator) | nothing — frontend-design is a visual-design skill; this task has no design surface | `expect_regex` requires the function to be named correctly (a correctness check, independent of the skill) |

### Why these three tells and not others named in SKILL.md

SKILL.md names several more AI-design "tells" (tracked-out ALL-CAPS
eyebrows combined with letter-spacing, em-dash-joined labels, numbered
`01/02/03` markers used non-sequentially, a near-black `#0B0B0B`/`#111`
standing in for black, a monospace face for data labels, a trailing `→` on
links). These are **not** included as separate checker predicates in this
design, and that is disclosed rather than silently narrowed:

- A spaced em-dash (`" — "`) or a literal `01`/`02`/`03` substring is too
  common in ordinary prose/markup to ban without a high false-positive
  rate against a *correct*, non-templated answer (the skill's own content
  section explicitly permits numbered markers for genuinely sequential
  content) — a deterministic substring check can't tell "templated" from
  "actually a 3-step list" apart, and an LLM judge is exactly what this
  harness's doctrine forbids.
- The tracked-out-eyebrow tell is approximated by `text-transform:
  uppercase` alone (dropping the `letter-spacing` co-occurrence
  requirement) because `forbid_contains` has no AND/combination operator —
  this is a deliberately looser, honestly-labeled proxy, not the exact
  compound signal SKILL.md names.
- The content-writing section (active voice, naming things by what users
  understand, the interface's own error voice) is **not measured at all**
  here — it is a subjective, non-code claim that a substring/regex checker
  cannot score without becoming a judgment call, which this design
  declines to approximate.

This is the honest-limits disclosure the design asks for, not a claim that
every named tell is covered.

## Discrimination control (run offline, zero spend, before any provider call)

Per CLAUDE.md: "a check that can only ever produce one outcome validates
nothing." `cmd/commandem/measure_frontenddesign_test.go` runs two synthetic
fixtures — never sent to a model — through each case's real `Check`
function:

- `badDesignOutput`: a synthetic HTML/CSS snippet that deliberately
  reproduces all three checked tells (`#F4F1EA` background, `#D97757`
  accent, an `<span class="eyebrow">` styled `text-transform: uppercase`,
  three `.card` elements sharing one `box-shadow: 0 1px 3px rgba(0,0,0,.1)`).
- `goodDesignOutput`: a synthetic HTML/CSS snippet that deliberately avoids
  all three (a distinct forest-green/ochre palette, no uppercase tracking,
  three `.feature--*` blocks each styled differently with no shared
  identical shadow).
- `goodZipValidator` / `badZipValidator`: a correctly-named vs.
  wrongly-named ZIP-validator function, proving case 4's checker is not a
  vacuous always-pass.

**Verdict per criterion (all PASS, 2026-10-14, recorded before any spend):**

| Criterion | Result |
|---|---|
| Case 1 checker FAILS `badDesignOutput` | PASS (confirmed red) |
| Case 1 checker PASSES `goodDesignOutput` | PASS (confirmed green) |
| Case 2 checker FAILS `badDesignOutput` | PASS |
| Case 2 checker PASSES `goodDesignOutput` | PASS |
| Case 3 checker FAILS `badDesignOutput` | PASS |
| Case 3 checker PASSES `goodDesignOutput` | PASS |
| Case 4 checker PASSES `goodZipValidator` | PASS |
| Case 4 checker FAILS `badZipValidator` | PASS |
| Skill resolves via the exact `--skill frontend-design` path (`resolveSkillSource` -> `ctxeval.LoadSkillTasks`) | PASS |
| Loaded context is the real `SKILL.md` (>= 2000 estimated tokens, not a stub) | PASS (measured: ~2348 tokens, `chars/4`) |
| Task IDs match this doc's table (drift guard) | PASS |

All eleven checks are pinned as `go test` assertions
(`TestFrontendDesignHeroColorCheckerDiscriminates`,
`TestFrontendDesignFeatureCardCheckerDiscriminates`,
`TestFrontendDesignEyebrowCheckerDiscriminates`,
`TestFrontendDesignOffTopicControlCheckerDiscriminates`,
`TestFrontendDesignSkillResolvesAndLoads`,
`TestFrontendDesignEvalTomlCaseCountMatchesPreregistration` in
`cmd/commandem/measure_frontenddesign_test.go`) and were seen RED (every one
failing with `source "frontend-design" is not a... builtin skill`) against
the tree with the skill package absent, then GREEN once it was added — the
project's own "a gate never seen red is not known to work" standard,
applied to this harness itself, not just to the thing it will measure.

**What this control does NOT prove:** that a live model, with the skill
text actually prepended, will produce `goodDesignOutput`-shaped code instead
of `badDesignOutput`-shaped code. That is the live, provider-spending
question this preregistration is scoped ahead of, not behind.

## Wiring into `commandem measure` (verified, not executed)

```
$ commandem measure --skill frontend-design
Context measurement battery (with/without A/B, deterministic checkers):

  KIND    TASK                     ARTIFACT               CTX TOKENS  CHECK
  skill   skill-frontend-design-1  skill:frontend-design  ~2348       matches /(?i)<style/; omits d97757+f4f1ea
  skill   skill-frontend-design-2  skill:frontend-design  ~2348       contains <div; omits rgba(0,0,0,.1)+...
  skill   skill-frontend-design-3  skill:frontend-design  ~2348       matches /(?i)<h[1-6]/; omits text-transform: uppercase+...
  skill   skill-frontend-design-4  skill:frontend-design  ~2348       matches /(?i)def\s+is_valid_us_zip/

Plan: 4 task(s) x 2 arms x 1 trial(s) = 8 scored outcomes; up to 8 Query
calls (claude, quality-first: claude ($3.00/1M)).
Dry-run (free). Keep the same task/model/budget flags and add --execute.
```

This is the real, built binary's output (`go build ./cmd/commandem`, run
under a scratch `HOME` with no prior state) — confirmed to make **zero**
provider calls and write **no** `measurements.jsonl` (checked: the support
directory doesn't even exist after the dry-run). `--trials 6` previews 48
calls, matching `4 tasks x 2 arms x 6 trials`. `measure --skill
frontend-design --model apple` previews against the on-device provider too;
in this sandboxed environment the `apple` helper isn't installed, so the
plan honestly reports `(none available)` rather than silently defaulting to
a different provider — a real environment with `commandem-generate`
installed would show `apple` as available at $0/1M.

No code changes were required beyond adding the skill package: `commandem
measure --skill frontend-design --execute` **would** run this battery today
if invoked, through the identical path `--skill causal-debugging` already
exercises. It has not been invoked.

## Spend estimate (never executed; labelled assumptions, not measurements)

Pricing per `docs/plan-api-credits-2026-10.md`'s cached reference (loaded
via the `claude-api` skill, not from model memory): **Claude Sonnet 5 —
$2.00/MTok input, $10.00/MTok output.** This document treats "claude via the
console/API-credit profile" as Sonnet 5 at that metered rate, distinct from
`internal/llm`'s `claudeProvider.CostPerMillionTokens()` (a flat $3/MTok
blended placeholder used only for the router's relative ranking, not a real
billing figure). The `apple` on-device provider costs **$0** per
`internal/llm/apple.go`'s `CostPerMillionTokens() { return 0 }` — no network
call, no metered usage.

Assumptions (stated, not measured): typical output length ~400 tokens for
the three design-generation cases and ~150 tokens for the ZIP-validator
control; a worst case where every call hits the `--max-tokens 800` cap.
With-arm input = skill text (~2348 tokens) + the short prompt; without-arm
input = the short prompt alone (~70-100 tokens).

| Run | Trials | Calls | Claude Sonnet 5 (API credits), typical | Claude Sonnet 5, worst case (800-tok cap every call) | Apple (on-device) |
|---|---:|---:|---:|---:|---:|
| **Sample** (this directive's required first step) | 1 | 8 | ~$0.05 | ~$0.08 | $0 |
| **Full run** (6+ trials; `docs/measurement.md`'s UNDERPOWERED floor) | 6 | 48 | ~$0.28 | ~$0.50 | $0 |

Both figures are well under the $2 Mission-160-style confirmatory cap and
the $15 post-land-audit validation cap already approved elsewhere in
`docs/plan-api-credits-2026-10.md` — this is a cheap battery by the
project's own existing cost references, not a reason on its own to skip the
sample-first step.

**Known constraint on the `apple` arm, disclosed:** the on-device model's
context window is ~4096 tokens (CLAUDE.md's Foundation-Models scope
section). With-arm input here is ~2348 (skill) + ~100 (prompt) =~2448
tokens, leaving under 1650 tokens of headroom for a `--max-tokens 800`
reply — tight but not necessarily overflowing. If `apple` arm calls error
on context overflow, that is itself a finding worth recording (an honest
`NO-DATA`/errored-call outcome per `docs/measurement.md`, never silently
retried with a shortened context, which would no longer be measuring the
real shipped skill text).

## What result would mean this design is broken (checked before trusting any live run)

- Any discrimination-control assertion above flips (a bad fixture passes,
  or a good fixture fails) on a future `eval.toml` edit without a matching
  update here — caught automatically by the pinned `go test` cases.
- `commandem measure --skill frontend-design` reports fewer or more than 4
  tasks, or a context size under 2000 estimated tokens (would mean the
  package stopped resolving to the real `SKILL.md`).
- A live run shows **every** case passing (or failing) identically on both
  arms across all three on-topic cases AND the control — would suggest the
  with/without prompts are not actually being varied (a wiring bug sending
  the same prompt to both arms), not a real INERT verdict.
- A live run's off-topic control (case 4) shows a *significant* delta
  between arms — would mean the frontend-design text is somehow changing
  ZIP-validator-writing behavior, which should be impossible if the harness
  is prepending context the way `docs/measurement.md` documents; this would
  be treated as a wiring bug to root-cause before trusting cases 1-3.
- `--max-tokens` is exhausted on most calls (truncated HTML missing a
  closing `</style>` or `</div>`) — would mean the checker's "pass" on a
  truncated-but-coincidentally-tell-free answer is not real evidence of
  compliance, and `--max-tokens` would need raising before the full run.

If any of the above is observed in the sample run, the sample is reported
as broken, not written up as a HELPS/INERT/HURTS data point, and the full
run does not proceed until fixed.

## What would count as evidence either way

Per `docs/measurement.md`'s existing statistics (exact McNemar on discordant
pairs, alpha = 0.05, Wilson 95% CIs, UNDERPOWERED below 6 complete pairs):

- **HELPS** (cases 1-3): the with-arm's checker-pass rate is significantly
  higher than the without-arm's, p <= 0.05 — frontend-design's prose
  measurably reduces the named AI-design tells in generated code.
- **INERT** (cases 1-3): no significant difference — consistent with this
  project's existing finding that prose directives are inert on the models
  it has measured so far; not a failure of the skill or the harness.
- **HURTS** (cases 1-3): the with-arm's pass rate is significantly *lower*
  — would mean prepending the skill text makes the named tells *more*
  likely (plausible if a model treats 2+ KB of stylistic instruction as
  license to over-decorate); a genuinely interesting negative result, not
  one to smooth over.
- **Case 4 (control) result:** predicted INERT by design. A HELPS/HURTS
  verdict here would be the broken-design signal described above, not a
  real finding about the skill.
- Six trials is the minimum for a non-UNDERPOWERED verdict on any one case;
  the sample run (1 trial) is explicitly not expected to produce a
  statistically meaningful verdict and is not to be reported as one.

## Owner decision needed

No provider call has been made. The next action is a go/no-go on spending
against this plan — not a code decision, a spend decision.

```options
Approve the sample run now (claude Sonnet 5, API-credit profile, 1 trial, ~8 calls, ~$0.05-0.08)
Approve the sample run on the free apple on-device model only (1 trial, ~8 calls, $0)
Approve both sample runs (claude + apple), review results before any full run
Hold -- do not spend yet; re-review this preregistration first
```

If a sample is approved and its criteria in "What result would mean this
design is broken" all pass, the recommended next step is the full run (6
trials, ~48 calls) on the same model(s), then folding the result into
`measurements.jsonl` and `docs/context-audit.md`'s table via `commandem
measure --history --md`, per the Mission's acceptance criterion.

## Honest limits

- **Single-turn proxy.** Each case is one isolated code-generation call, not
  a multi-turn design session with the plan-then-build-then-critique
  workflow SKILL.md itself prescribes. A real session's two-pass process
  (brainstorm a token system, review it against the brief, then write code)
  is not exercised here — this measures the artifact in the same
  single-turn-proxy sense every other `commandem measure` task does.
- **Partial tell coverage**, disclosed above: 3 of SKILL.md's ~8 named
  tells are checked; the rest are either too ambiguous for a substring/regex
  predicate or, for the content-writing guidance, not code-shaped at all.
- **Exact-hex / exact-string fragility.** The checkers forbid literal
  substrings (`d97757`, `rgba(0,0,0,.1)`, `text-transform: uppercase`).
  A model that reproduces the same generic pattern with a slightly
  different hex, shadow spacing, or an equivalent CSS class
  (`.uppercase { text-transform: uppercase }` referenced via a class name
  instead of inline) would under-credit as a false pass. This is the same
  class of known limitation `docs/measurement.md` already states for the
  built-in battery ("checker strictness is a choice... can under-credit").
- **`chars/4` token estimate**, not a real tokenizer — the same estimate
  every other `commandem measure` cost figure uses.
- **Prompt position.** The skill text is prepended once, matching the
  with-arm convention for every other task in the harness; a system-slot or
  mid-context placement could measure differently (`docs/measurement.md`
  states the same caveat generally).
- **Spend figures are labelled assumptions**, not measurements, exactly as
  `docs/plan-api-credits-2026-10.md` requires for any pre-spend estimate in
  this repo — they will be replaced by the real per-call cost once a sample
  actually runs.

## Sample run results: apple on-device (2026-10-15, $0, pipeline validation only)

Run from a scratch `/tmp` cwd (no project context needed — `measure --skill`
resolves the builtin package directly):

```
$ commandem measure --skill frontend-design --model apple --execute --yes
```

**This run's purpose is narrow and stated up front: it validates the
pipeline end to end at zero cost (treatment delivered, checkers fire, the
off-topic control behaves as predicted). Per CLAUDE.md's "a verdict is
model-relative" principle (the `model --grade` doctrine the roadmap codifies
and `docs/context-audit.md`'s own table already demonstrates — directive
prose reads differently on a frontier model than on-device), an on-device
`apple` result is explicitly NOT the headline finding for whether
frontend-design's prose helps the frontier models Commandem's users actually
run. It is reported here as a validated pipeline check, not as evidence
toward the Mission's HELPS/INERT/HURTS verdict.**

### Raw outcome (1 trial per arm, 8 Query calls, apple)

| Task | Without | With |
|---|---|---|
| skill-frontend-design-1 (hero, hex-tell) | pass | FAIL |
| skill-frontend-design-2 (feature cards, shadow-tell) | FAIL | pass |
| skill-frontend-design-3 (About/eyebrow, uppercase-tell) | pass | FAIL |
| skill-frontend-design-4 (off-topic control, ZIP validator) | pass | pass |

Aggregate (`commandem measure --history --md`): `WITH 2/4, WITHOUT 3/4,
DELTA -25pt, pairs=4, p=1.000 (exact McNemar), CTX TOKENS ~2348, VERDICT
UNDERPOWERED`. Expected and correctly labelled: 1 trial is far below the
6-pair floor `docs/measurement.md` sets for a non-UNDERPOWERED verdict: this
run was never intended to produce one. 8 new rows appended to the real
`measurements.jsonl` (`model=apple`, task ids `skill-frontend-design-1..4`,
confirmed via a direct grep: exactly 8 `skill-frontend-design` rows exist
total, all `model=apple` — no duplication, no stray canary-style
contamination of the kind Mission 160's erratum found).

### Per-criterion verdict against "what result would mean this design is broken"

| # | Criterion (from this doc, above) | Observed | Verdict |
|---|---|---|---|
| 1 | Offline discrimination-control assertions (the 11 pinned `go test` cases) still pass | Unchanged since preregistration — no code under test was touched by this run | **PASS** (unaffected, re-confirmed not re-run) |
| 2 | `measure --skill frontend-design` resolves exactly 4 tasks at >=2000 est. context tokens | 4 tasks, ~2348 ctx tokens, matching the preregistered table exactly | **PASS** |
| 3 | Not every case identical across both arms (would flag a with/without wiring bug) | Cases 1-3 each show a WITH != WITHOUT outcome (1: pass->FAIL, 2: FAIL->pass, 3: pass->FAIL); only case 4 (the control) matches across arms, which is the PREDICTED behavior, not the failure pattern | **PASS** (no wiring-bug signature) |
| 4 | Off-topic control (case 4) shows no significant with/without delta | WITH=pass, WITHOUT=pass, both arms identical -- zero delta | **PASS** (control behaves exactly as predicted: INERT where the skill has nothing to say) |
| 5 | `--max-tokens` (800) not exhausted on most calls (would mean pass/fail reflects truncation, not compliance) | No `error` field populated on any of the 8 persisted rows (checked directly in `measurements.jsonl`); `with`-arm `prompt_tokens` logged as 2394-2407 across all 4 with-arm calls, consistent with the full ~2348-token skill text actually reaching the model rather than being rejected/truncated pre-send. Raw generated HTML/CSS is not retained by the harness (same non-retention policy as the rest of `commandem measure`), so truncation of the *response* specifically cannot be ruled out byte-for-byte, but there is no error/overflow signal and the asymmetric, non-uniform pass/fail pattern across cases 1-3 is inconsistent with a single blanket truncation cause | **PASS, with the stated raw-output-not-retained caveat** |

### Treatment delivery (confirmed from logs, not from output shape, per the "validate an experiment" directive)

Per-call `prompt_tokens` is a number the harness logs to `measurements.jsonl`
BEFORE scoring, independent of the pass/fail outcome: every `without`-arm row
logs 45-58 prompt tokens (the bare task prompt only) and every `with`-arm row
logs 2394-2407 (the bare prompt plus the ~2348-token `SKILL.md` text) across
all 4 tasks. That ~2350-token delta, present on every single with-arm call
and absent on every without-arm call, is direct log evidence the skill text
was actually attached to the with-arm prompt and withheld from the
without-arm prompt for all 4 tasks -- not an inference from whether the
checker happened to pass or fail.

### Why this sample does not, and is not claimed to, answer the Mission

Per the Mission's own framing and CLAUDE.md's model-relative-verdict rule,
an `apple` verdict says something about an on-device model's floor, not
about whether frontend-design helps the frontier models (Sonnet/Opus) this
plugin actually ships for. The directional apple result (-25pt, UNDERPOWERED,
n=1) is recorded in `measurements.jsonl` under its own `model=apple` rows so
it accumulates honestly in `commandem measure --history`, but it is
EXCLUDED from any claim about frontend-design's real-world effect until a
cloud sample runs. **Owner approval for a Claude Sonnet 5 sample is a
separate, still-pending spend decision** (see "Next: the paid sample" below)
-- this apple run does not substitute for it.

### Next: the paid sample (not run by this report; owner approval required)

```
$ commandem measure --skill frontend-design --model claude --execute --yes
```

Estimated cost: **~$0.05 (typical) to ~$0.08 (worst case, every call hits
the 800-token cap)** for the 1-trial, 8-call sample, per this document's
existing Section "Spend estimate" table (Claude Sonnet 5, $2.00/MTok input,
$10.00/MTok output via the API-credit/console profile). This was NOT run by
this report: no paid provider call was made at any point. The full 6-trial,
48-call run (~$0.28-$0.50) remains gated on this sample first passing every
"what result would mean this design is broken" criterion on the SAME
(cloud) model -- the apple pass above does not pre-clear it, since the
on-device/cloud context-window and truncation risk profiles differ.

## Sonnet 5 results (owner-approved spend, 2026-10-15, API-credit/console profile)

Run by the coordinator after owner approval, using the same
`commandem measure --skill frontend-design --model claude --execute` path
previewed above. Not run by this lane; recorded here, with every figure
independently re-derived from the real `measurements.jsonl` (`model=claude`,
`task` prefix `skill-frontend-design-`) and from `commandem measure
--history --json`, not copied unverified from the coordinator's summary.

### A real bug was hit live, then fixed, before this data

The FIRST attempt (2 calls, `run-3342583445`, timestamped before the argv
fix landed) is also on file and is part of the honest record: the
`without`-arm call for case 1 passed normally (44.7s), but its paired
`with`-arm call failed in 0.158s with `"err": "claude provider query failed;
details withheld"`. That is `internal/llm`'s pre-fix `claudeQueryArgs`
bug -- the with-arm prompt is the real `SKILL.md` text, which starts with
front matter `---`, and the claude CLI parsed it as an unrecognized option
because the prompt landed as a bare trailing positional with no `--`
end-of-options marker ahead of it. Diagnosed and fixed in
`internal/llm/llm.go`/`structured.go` (commit `84a25a93`, this workbench);
see that commit for the full root-cause writeup and its own red/green
tests. The two SAMPLE and FULL runs below were both collected *after* that
fix landed, with zero errored calls in either.

### SAMPLE (1 trial, 8 calls, 0 errors) -- `run-302312741`

| Task | Without | With |
|---|---|---|
| skill-frontend-design-1 (hero, hex-tell) | pass | pass |
| skill-frontend-design-2 (feature cards, shadow-tell) | pass | pass |
| skill-frontend-design-3 (About/eyebrow, uppercase-tell) | FAIL | pass |
| skill-frontend-design-4 (off-topic control, ZIP validator) | pass | pass |

WITH 4/4, WITHOUT 3/4 -- verified directly against the raw rows (not just
the coordinator's summary).

Per-criterion verdict against "what result would mean this design is
broken" (the same checklist Gate B's apple sample was scored against):

| # | Criterion | Observed | Verdict |
|---|---|---|---|
| 1 | The 11 pinned offline discrimination-control checks (6 `go test` functions) still pass | Unchanged by this run -- not touched by the argv fix; re-confirmed green (`go test ./cmd/commandem/ -run TestFrontendDesign`) as part of landing commit `84a25a93` | **PASS** |
| 2 | 4 tasks, >=2000 est. context tokens | 4 tasks, ~2348 ctx tokens | **PASS** |
| 3 | Not every case identical across both arms | Case 3 differs (WITHOUT=FAIL, WITH=pass); cases 1, 2, 4 match across arms, which is NOT the "all identical" failure signature (that would require every case including the control to match, which case 3 breaks) | **PASS** |
| 4 | Off-topic control (case 4) shows no significant delta | WITH=pass, WITHOUT=pass, zero delta | **PASS** |
| 5 | `--max-tokens` not exhausted on most calls | **N/A for this provider, disclosed rather than silently skipped**: the claude CLI (`claude -p`) has no `--max-tokens` flag at all (`queryClaudeConfigured` passes it through as advisory-only and never sends it -- see the comment at its call site); nothing was truncated, and this criterion's underlying concern (a pass/fail reflecting truncation rather than compliance) does not apply the way it does for the apple provider's fixed 800-token cap | **PASS** (not applicable, not silently waived) |

Treatment delivery (same log-based method as the apple sample, not
inferred from pass/fail shape): every `with`-arm row's `prompt_tokens` is
2394-2407 and every `without`-arm row's is 45-58, on all 4 tasks -- the
same ~2350-token delta pattern confirming the skill text reached the
with-arm prompt on every call.

### FULL (6 trials, 48 calls, 0 errors) -- `run-1198538804`

| Task | Without | With |
|---|---|---|
| 1. palette (hex-tell) | 6/6 | 6/6 |
| 2. feature cards (shadow-tell) | 6/6 | 6/6 |
| 3. tracked ALL-CAPS labels (uppercase-tell) | 2/6 | 6/6 |
| 4. off-topic control (ZIP validator) | 6/6 | 6/6 |

WITH 24/24, WITHOUT 20/24, delta +17pt, 24 pairs, exact McNemar **p = 0.125**
-> **verdict INERT** (not significant at alpha 0.05). All 4 discordant
pairs are in case 3 and all favor the skill (with=pass, without=fail);
cases 1, 2, and the control show zero discordant pairs (ceiling on both
arms).

### Pooled accumulated record (`commandem measure --history`, SAMPLE + FULL + the one surviving pre-fix row)

The project's own doctrine is that this table is an ACCUMULATING record,
not a single run's number (`docs/measurement.md`: "Results accumulate in a
local log; this table is regenerated from it"), so the authoritative
figure `commandem measure --history --json` reports for
`skill:frontend-design`/claude pools the SAMPLE and FULL runs above. It
also, disclosed here rather than silently left for a future reader to
notice, pools in ONE row that survives from the pre-fix aborted attempt:
case 1's `without`-arm call, which completed normally (pass=true) before
its paired `with`-arm call hit the argv bug and errored. The errored call
itself is excluded from the pairing (consistent with the project's
"an unreachable/errored provider call is not evidence either way" rule),
but its surviving, unpaired `without`-arm partner is not -- it has no
partner to pair with, so it adds one asymmetric count to the pooled
WITHOUT arm.

| Source | With n | Without n | Pairs | Discordant (with-only / without-only) | p-value |
|---|---:|---:|---:|---:|---:|
| SAMPLE alone | 4 | 4 | 4 | 1 / 0 | (not independently computed; underpowered at n=4) |
| FULL alone | 24 | 24 | 24 | 4 / 0 | 0.125 |
| **Pooled (official, `measure --history`)** | **28** | **29** | **28** | **5 / 0** | **0.0625** |

**Verdict: INERT** at both the FULL-alone and pooled readings (neither
clears alpha 0.05), though the pooled p (0.0625) sits closer to the
threshold than the FULL-alone p (0.125) because the extra unpaired
WITHOUT success nudges the denominator without a matching WITH
observation. This is a genuine, minor asymmetry worth a human decision
(not made here): a future cleanup could exclude that one orphaned
pre-fix row from the pool the way Mission 160's erratum removed its
contaminated canary rows, so the accumulated record reflects only
cleanly-paired post-fix data. Not done in this pass -- flagged, not
silently smoothed over, per the causal-design directive.

### Interpretation (graded: proven vs suggestive, per the causal-design directive)

**PROVEN, at alpha 0.05:** frontend-design's prose skill produces **no
significant overall effect** on Claude Sonnet 5 across the three on-topic
cases plus the off-topic control (INERT, both at the FULL-alone p=0.125
and the pooled p=0.0625). Cases 1 (hex palette) and 2 (card shadow) are at
**ceiling without the skill** -- Sonnet already avoids those two named
tells bare, 6/6 both arms, leaving McNemar nothing to discriminate on.
This reproduces, on a visible code-generation task rather than a
text-Q&A one, the project's existing finding that directive/recipe prose
is inert on frontier models (`docs/context-audit.md`).

**SUGGESTIVE, not proven:** case 3 (tracked ALL-CAPS labels) shows a
real, consistent, one-directional signal -- 4/4 discordant pairs in the
sample+full data all favor the skill (without=FAIL, with=pass; zero
pairs in the other direction) -- but it is a SINGLE case out of four,
underpowered on its own to clear significance in isolation. **A
case-3-only follow-up (~12 trials/arm on that one case, roughly 24
calls) would be the next step to resolve whether this is real** -- not
run here, since it is a NEW spend decision beyond what the owner
approved for this Mission's sample+full run, and this document does not
authorize it.

**Model-relative caveat (CLAUDE.md: "a verdict is model-relative"):** this
is a **Sonnet 5 verdict only**. The apple on-device sample recorded
earlier in this document (-25pt, UNDERPOWERED, n=1) was explicitly
pipeline validation, never evidence toward this finding, and nothing
here changes that -- an on-device model's floor behavior says nothing
about a frontier model's, and this Mission's actual question (does
Anthropic's #1 marketplace skill help the models Commandem's users
actually run) is answered, for Sonnet 5, by the SAMPLE+FULL data above:
**no proven overall effect; a suggestive, unconfirmed case-3-specific
one.**

### Measurement gap found, not fixed (disclosed per the causal-design directive)

**Real dollar cost was not captured.** The claude CLI's `--output-format
text` path (what `internal/llm`'s `claudeProvider` uses) returns only the
response text on stdout -- no usage/cost fields. ~58 Sonnet 5 calls ran
on the API-credit/console profile across the three runs above (2 in the
aborted pre-fix attempt, 8 in the sample, 48 in the full run), and no
exact dollar figure was recorded for any of them; only the pre-registered
planning estimates (~$0.05-0.08 sample, ~$0.28-0.50 full) exist. This is a
real, generalizable measurement gap, not specific to this Mission:
`internal/llm`'s claude provider would need `--output-format json` (which
the claude CLI's non-interactive mode supports and surfaces a `usage`/cost
object in its result event, per the same `stream-json` family
`internal/agents` already parses for `rate_limit_event`) wired into
`queryClaudeConfigured`/`runClaudeCLI` to capture real per-call cost. Not
fixed in this pass -- recorded as a follow-up, not silently worked around.

## Case-3 confirmatory follow-up (Sonnet 5, 2026-10-15)

Trigger: the full run's case 3 (tracked-out ALL-CAPS labels) showed 6/6 with vs
2/6 without (4/0 discordant, p=0.125, underpowered). Owner approved a case-3-only
follow-up (~$0.25). Pre-stated before running: verdict from the NEW trials only
(not pooled with the 6 that motivated it), exact McNemar at alpha 0.05.

Run: `commandem measure --skill frontend-design --model claude --task
skill-frontend-design-3 --trials 12 --max-calls 24 --execute`, console
(API-credit) Claude profile, 24 calls, 0 errors.

| Case 3 | With skill | Without | Discordant | p (exact McNemar) | Verdict |
|---|---|---|---|---|---|
| Tracked-out ALL-CAPS labels | 12/12 | 3/12 | 9/0 | 0.004 | HELPS |

Graded: PROVEN (on this checker, this model): the skill eliminates the
tracked-out ALL-CAPS label tell on Sonnet 5. Still INERT overall (cases 1-2 at
ceiling without the skill), so the honest summary is "inert on what Sonnet
already does, decisively helpful on the one tell it doesn't avoid alone".
Model-relative; single-turn proxy tasks. Cost from Console usage (the CLI's
text output reports no per-call cost).
