---
mission_id: m-f3c6fdad
---

# Mission 160 Task 5: Section 1 erratum (audit findings 4 and 5 on bcbc2a47)

This document corrects
[the Section 1 results](benchmark-v2-calibration-section1-160-results.md)
and is the record of the causal chain the "every change explains itself"
directive requires: trigger, evidence, mechanism, change, effect, confidence.
The original results doc is left intact (never smooth over a prior claim)
with a correction notice at its top pointing here.

## Trigger

An Opus audit (dispatched by the coordinator against commit `bcbc2a47`, the
cal160 harness's original landing) reported two CONFIRMED defects, both in
`scripts/capstone/cal160gate/main.go`. Full audit text:
`/tmp/cm-audit/out-4.json`, findings 4 and 5 (the audit's other findings
concern unrelated commits and are out of scope here).

## Evidence and mechanism

### Finding 4: the delivery ("treatment was delivered") check could never fail

The original P4 check did not observe what was actually sent to the
provider:

- **P1** called `deliveryCheck(ctxeval.ArmWithout, realTask.Context,
  realTask.Prompt)` -- checking the static `Task.Prompt` field against the
  static `Task.Context` field of the SAME struct. Those two fields can never
  contain one another by construction; the check was tautologically true
  before any call was made.
- **P2/P3** rebuilt the expected prompt inside `OnResult` with
  `canary.Context + "\n\n---\n\n" + canary.Prompt` -- the EXACT SAME formula
  `ctxeval.runConversation` uses internally to build the real prompt. The
  check was comparing the formula to itself, not to what `ctxeval` actually
  constructed and handed to the provider. `query` was never wrapped to
  capture its argument, so no code path in the original harness ever
  observed the real bytes.

This violates the "validate an experiment on a sample" directive's
"treatment was delivered" requirement directly: *"Confirm the agent or
system actually received what the design depends on ... from logs, not from
the shape of the output."* The original logs recorded a check that could
only ever say "delivered," regardless of whether `ctxeval` had a bug, a
changed separator, or silently stopped prepending the context.

### Finding 5: canary rows leaked into the shipped measurement history

`ctxeval.Summarize` (`internal/ctxeval/ctxeval.go:1173`, the "history rows
for artifacts not in this battery" branch) folds in ANY artifact name found
in the results, whether or not it is part of the battery passed to
`Summarize`. The original harness wrote the P2/P3 canary rows into the REAL,
shared `measurements.jsonl` with `Kind: ctxeval.KindDirective`. The commit
message claimed the canaries were "kept out of the shipped directives
battery" -- true for `ctxeval.Battery()` itself, but the claim did not
account for `measureHistory`/`Summarize`, which reads `measurements.jsonl`
directly and is not scoped to the current battery. The result: after the P2
run, `commandem measure --history --md` (the command that regenerates the
README's evidence table) and the MCP history payload both showed
`CALIBRATION CANARY (Mission 160 S1b known-positive, ...) ... HELPS` as if
it were a measured production artifact.

## Change

Both fixed in `scripts/capstone/cal160gate/main.go` (this workbench,
commit to follow):

1. **Delivery check now runs on captured, ground-truth bytes.** The `query`
   closure passed to `provider.Query` (and to `ctxeval.RunWithOptions` as
   the `Querier`) is wrapped to append every prompt it is actually called
   with to `sentPrompts`. Every delivery check -- P1's post-call check and
   P2/P3's `OnResult` check -- now runs `deliveryCheck` against the most
   recently captured entry, never a recomputation. Since
   `ctxeval.RunWithOptions` calls `query()` then immediately `OnResult()`
   for that exact outcome before advancing (single-turn tasks here, so one
   `query()` call per outcome), the most recent capture is always the
   correct one.
2. **A `selftest` phase proves the check can discriminate**, run
   automatically before any real call (defense in depth) and available
   standalone. It feeds `deliveryCheck` deliberately wrong "sent" values --
   context missing, wrong separator, context truncated by one byte, context
   leaked into a WITHOUT cell -- and asserts the check reports failure for
   each. All four RED cases correctly return `false`; the two correct cases
   correctly return `true`. This is the literal "include at least one
   control whose correct result differs from the expected-looking one"
   requirement, applied to the validation instrument itself.
3. **A `smoketest` phase makes 2 small, separately-bounded LIVE local calls**
   (outside the Section 1 call budget, never persisted) to confirm the fixed
   capture mechanism works end to end against the real provider, not only in
   the pure selftest.
4. **Canary rows now append to a separate `calibrationLedgerPath()` file**
   (`calibration-canaries.jsonl`), never the production `measurements.jsonl`.
   Only the real task's P1 rows go to the shared history, where they belong
   (they are genuine baseline-validation evidence for a real candidate task).
5. **A `cleanup` phase removed the 40 canary rows already written** to the
   real `measurements.jsonl` by the pre-fix binary. It backs the file up
   first (`measurements.jsonl.bak-m160cleanup-<unix-ts>`, 260991 bytes,
   matching the original file's size exactly), touches only lines whose
   `task` field is one of the two canary ids, and never guesses at a line it
   cannot parse as JSON.

Full logs for all three verification steps (selftest, smoketest, cleanup) are
committed at
[benchmark-v2-calibration-section1-160-erratum-verification.txt](benchmark-v2-calibration-section1-160-erratum-verification.txt).

## Effect (measured)

- `selftest`: 6/6 cases correct (2 positive, 4 RED), logged in
  `/tmp/cal160fix-run/selftest.log`.
- `smoketest`: 2 live local calls, both delivery-verified `true`. **Their
  captured prompt SHA-256 hashes are byte-identical to the hashes the
  original (unverified) run logged for the same cells**:
  WITHOUT = `9de93a8a9...` (both runs), WITH/positive-canary =
  `e4d79432...` (both runs) -- and the three task-definition digests
  (`real=2b30e719a5...`, `positive_canary=a16ad090fa...`,
  `negative_canary=6e42169dd6...`) are also identical across both runs,
  confirming the task objects never changed. Logged in
  `/tmp/cal160fix-run/smoketest.log`.
- `cleanup`: removed exactly 40 rows (20 P2 + 20 P3) from the real
  `measurements.jsonl` (1014 -> 974 lines); backup verified to still contain
  all 40 for recovery. `commandem measure --history --md` and
  `--history --json` were re-run after cleanup and confirmed to contain zero
  `CANARY` artifacts. The real task's own history row now reads
  `local/mistral:7b-instruct-v0.3-q8_0 secrets module (ladder rung 3/3:
  hard): with_n=0 without_n=40 verdict=NO-DATA` -- accurate (no WITH-arm
  data exists for it in the shared history) and not misleading.

## Confidence: what this does and does not prove, stated precisely

- **The delivery-check INSTRUMENT is now proven to discriminate** (selftest)
  and proven to work against the real provider (smoketest). This part is
  directly verified, not inferred.
- **Whether the ORIGINAL 80-call Section 1 run's deliveries were actually
  correct cannot be directly re-verified** -- the original harness never
  captured the bytes it sent, and that evidence does not exist to go back
  and check. **P4 for the original run is downgraded from PASS to
  UNVERIFIED-AT-THE-TIME.** The original "80/80 verified" claim in the
  results doc was false in the sense that mattered: the check that produced
  it could not have reported anything else.
- **Three lines of evidence make it likely (not formally proven) that the
  original run's deliveries were nonetheless correct**, stated with their
  actual evidentiary weight and no more:
  1. The smoketest's hash match (above) shows that, for these exact task
     objects run through the exact unmodified `ctxeval` construction code,
     the real transmitted bytes are identical to what the original run
     logged -- this is the single strongest piece, because it is a direct
     observation on the SAME code path and SAME inputs, not an inference.
  2. `ctxeval.runConversation`'s prepend logic
     (`first = t.Context + "\n\n---\n\n" + t.Prompt`) was never modified in
     this fix and is simple enough that a code read gives it reasonably high
     prior confidence.
  3. The original P2 behavioral result (WITH 10/10 vs WITHOUT 0/10, exact
     McNemar p=0.0020) is hard to explain if the WITH arm had silently been
     sent the bare prompt -- a delivery failure of that kind would most
     plausibly make the WITH arm behave like the WITHOUT arm, not diverge
     from it this sharply. This is the weakest of the three (a different,
     unlucky delivery bug could in principle still produce a divergent
     result), so it is offered only as corroboration, not proof.
- **None of this changes the P1/P2/P3 PASS/FAIL numbers themselves.** Those
  came from `realTask.Check(out)` applied to real model output text, which
  required the calls to have actually happened -- the delivery-check bug was
  about whether we had LOGGED PROOF of what was sent, not about whether the
  calls themselves ran or were scored. The overall Section 1 verdict
  (candidate task NO-GO on P1's floor effect; instrument validated by P2/P3)
  is unchanged in substance. What changes is the HONEST STATUS of the P4
  criterion specifically: not "100% verified" but "not directly verified at
  the time, with strong but indirect corroboration, now fixed going
  forward."

## Restated per-criterion verdict table

| # | Criterion | Original claim | Corrected status |
|---|---|---|---|
| P1 | Baseline dispersion | FAIL (unaffected by this erratum) | FAIL (unchanged) |
| P2 | Known-positive control | PASS (unaffected) | PASS (unchanged) |
| P3 | Known-negative control | PASS (unaffected) | PASS (unchanged) |
| P4 | Delivery | PASS, "80/80 verified" | **UNVERIFIED AT THE TIME** for the original 80-call run (the check could not fail); the delivery MECHANISM is now directly verified going forward (selftest + smoketest), with strong corroborating evidence (hash match, code read, behavioral pattern) that the original run's deliveries were in fact correct |
| P5 | Privacy gate | PASS (unaffected) | PASS (unchanged) |

Overall: still **NOT VALIDATED for `directive-secrets-ladder-3`** (P1 alone
is sufficient for NO-GO) and the harness-is-broken conditions still did not
fire. The instrument-validation claim ("the calibration instrument is
validated") is now on firmer, directly-observed footing for P4 specifically
than the original results doc could honestly claim.

## Secondary fix: measurement-history hygiene

Separate from P4, finding 5 was a real contamination of the SHARED,
product-facing `measure --history` surface -- not specific to this one
Section 1 sample, but a reusable lesson for any future calibration-style
harness: synthetic validation artifacts must never share a code path with
production evidence aggregation unless they are explicitly tagged and
excluded. The fix (separate ledger file) is the simplest form of that;
`internal/ctxeval.Summarize` itself was not modified, since changing shared
production aggregation logic for a one-off study carries more risk than
keeping the synthetic data out of its input entirely.
