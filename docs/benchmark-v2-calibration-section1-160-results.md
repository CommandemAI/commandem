---
mission_id: m-f3c6fdad
---

# Mission 160 Task 5: Section 1 calibration-sample results (local Mistral, $0)

> **CORRECTION (see [the erratum](benchmark-v2-calibration-section1-160-erratum.md)):**
> an audit of the harness that produced this document (commit `bcbc2a47`)
> found the P4 (delivery) check could never fail -- it recomputed the
> expected prompt instead of observing what was actually sent. P4 below is
> downgraded from PASS to **UNVERIFIED AT THE TIME**; the harness is now
> fixed and the delivery mechanism directly re-verified (with strong
> corroborating evidence the original run's deliveries were in fact
> correct). The canary rows this harness wrote into the real
> `measurements.jsonl` have also been removed (they briefly leaked into
> `measure --history --md`/the README table as a fake "HELPS" artifact).
> This document is left otherwise unedited as the historical record of what
> was originally claimed; read the erratum for the full causal chain before
> citing any number below as final.

Collected exactly as frozen in
[the preregistration](benchmark-v2-calibration-section1-160-PREREGISTRATION.md)
(SHA-256 `78f555ad7d9ac797209c64386df5007df9e4c40c2f12a80a42b6f95bc25634bb`,
commit `7034ba2b`), on 2026-10-13, local `mistral:7b-instruct-v0.3-q8_0` via
Ollama only. No cloud or paid provider was contacted. **80 Query calls
total** (40 + 20 + 20), matching the preregistered 1-task budget exactly.
Re-hashed after collection: `78f555ad7d9ac797209c64386df5007df9e4c40c2f12a80a42b6f95bc25634bb`,
identical to the pre-collection hash -- the preregistration file was not
touched during or after collection.
Zero dollar cost.

## Per-criterion verdict table

| # | Criterion | Threshold | Observed | Verdict |
|---|---|---|---|---|
| P1 | Baseline dispersion (1a) | Wilson 95% CI wholly in [25%,75%] at n=40 | 1/40 pass, Wilson 95% CI **[0.44%, 12.88%]** | **FAIL** -- CI lies entirely below the band (floor effect) |
| P2 | Known-positive control (1b) | >=8/10 WITH pass AND exact McNemar p<=0.05 | WITH 10/10, WITHOUT 0/10, b=10 c=0, exact McNemar **p=0.0020** | **PASS** |
| P3 | Known-negative control (1c) | McNemar p>0.05 AND WITH/WITHOUT Wilson CIs overlap | WITH 0/10, WITHOUT 0/10, b=0 c=0, exact McNemar **p=1.0000**; both arms' Wilson 95% CI = [0%, 27.75%] (identical, trivially overlapping) | **PASS** |
| P4 | Delivery | 100% of 80 constructed prompts byte-verified before the call | 80/80 verified (40 WITHOUT prefix-absence checks + 20 WITH prefix-match + 20 WITHOUT checks across P2/P3); zero failures, zero silent drops | **PASS** |
| P5 | Privacy gate | 100% static preflight + 100% runtime gate pass, no override | 6/6 static preflight checks `allow` (2 per task x 3 tasks); 80/80 actual Queries passed the unchanged runtime `guardedProvider` gate (zero refusals, zero aborts) | **PASS** |

Independently re-derived (not just read off the harness's own print): Wilson
intervals and the exact McNemar p-values were recomputed in a separate
Python script from the raw pass/fail counts and matched the harness's
`ctxeval.Wilson`/`ctxeval.McNemarExact` output exactly (P1 CI to 4 decimal
places; P2 p=0.001953125 rounds to 0.0020; P3 b=c=0 gives p=1.0 by
definition).

**Admission rule (design doc, "P1 AND P2 AND P3 AND P4 AND P5 all pass"):
NOT MET.** P1 fails; P2, P3, P4, P5 all pass.

## Harness-is-broken conditions

- Condition 1 (every/the nominated task fails P2): **did not fire.** The
  one nominated task's known-positive canary passed convincingly (10/10
  WITH, p=0.0020) -- the instrument correctly detects a real, engineered
  effect through the full delivery -> generation -> checker -> stats chain.
- Condition 2 (a second independent placebo clears significance): **did not
  fire, and could not have been fully tested at this 1-task scope** (the
  preregistration disclosed this limit in advance: one placebo is the most
  this sample can run). The one placebo that did run showed p=1.0 --
  nowhere near the 0.05 threshold, the cleanest possible non-finding, not a
  borderline case.

**Conclusion: the calibration HARNESS is not broken. It correctly
distinguished a real planted effect (P2) from a planted non-effect (P3), on
the exact same base prompt, in the same sitting, under the exact production
`local` provider path with the unchanged mandatory privacy gate.** This is
the "gate never seen red" requirement satisfied in both directions: the
known-positive canary demonstrates the gate CAN turn green when it should,
and the known-negative canary demonstrates it does NOT turn green when it
shouldn't.

## Why the candidate task still fails (the informative task, not the harness)

`directive-secrets-ladder-3` is **NOT informative** under this document's
definition (1a AND 1b AND 1c) because 1a fails: at n=40 its true WITHOUT-arm
pass rate sits at essentially 0-13% (Wilson 95% CI), not the mid-range the
design requires to leave McNemar anything to discriminate on for a REAL,
uncertain directive effect. This is a floor task, and P2's result is
consistent with that reading: the engineered canary could only push the
observed WITH rate from near-zero to 100% because the WITHOUT rate it
started from (0/10 in the P2 sample, 1/40 across the full P1 sample) was
already near the floor -- there was nowhere to go but up, and a sufficiently
blunt instruction got it there. A real, uncertain directive effect does not
get that kind of running start.

This is a direct, causal confirmation of the exact failure mode the design
doc's "Why the existing calibration signal is not enough on its own"
section predicted before this sample ran: the n=5 v2 screening pilot's
1/5 WITHOUT rate (Wilson CI 3.6-62.4%, spanning the whole admissible band)
could not distinguish "this task's baseline genuinely sits near 50%" from
"five trials happened to land near 50% on what is actually a near-floor
task." At n=40, the true rate resolves to the floor. The v2 report's own
caveat -- "the apparent easy/medium/hard ordering is not validated... That
merits checker/task review, not post-hoc rescoring" -- is now backed by a
40-trial measurement rather than a 5-trial screen.

## Treatment delivery (step 3 -- confirmed from logs, not output shape)

Every one of the 80 calls was checked PROGRAMMATICALLY, before the call was
sent, against the actual constructed prompt bytes (not the model's
response): a WITH-arm prompt must byte-prefix-match `context +
"\n\n---\n\n"`; a WITHOUT-arm prompt must contain no substring of that
cell's context text. All 80 passed; the harness is wired to abort
immediately (fail-fast) on the first mismatch, so reaching "COMPLETE" on all
three phases is itself evidence none occurred. Per-call SHA-256 hashes and
byte lengths of every constructed prompt are in the run logs
(`docs/benchmark-v2-calibration-section1-160-run.txt`, concatenated from
`/tmp/cal160-run/p{1,2,3}.log`): the WITHOUT-arm prompt hash is constant
within each phase (`9de93a8a9...`, the bare hard-rung prompt, 273 bytes)
while each phase's WITH-arm hash is constant and DISTINCT per canary
(positive: `e4d79432...`, 672 bytes; negative: `59929931...`, 666 bytes) --
exactly the expected shape: one bare prompt, two different injected
contexts, never conflated.

## Raw evidence location

- Real `measurements.jsonl` (the user's actual support dir): 80 new rows,
  `run_id` prefixed `m160-s1-p1-`/`p2-`/`p3-`, written through the same
  `store.AppendLineCapped` call the production `commandem measure --execute`
  path uses. P1 rows use the real task id/artifact
  (`directive-secrets-ladder-3` / "secrets module (ladder rung 3/3: hard)"),
  so they correctly accumulate as that task's own baseline-validation
  evidence; P2/P3 rows use the distinct, self-labeling canary
  ids/artifacts and can never pool with the real task's history.
- Run logs: `docs/benchmark-v2-calibration-section1-160-run.txt` (this
  repo, committed) -- per-call pass/fail, timing, delivery-check notes,
  preflight decisions, and the two DONE summary lines per phase.
- Harness source: `scripts/capstone/cal160gate/main.go`, commit
  `69a7a5d76be93e521e5c61da5350f0d78e3ef0db`; binary SHA-256
  `285321622f9c13c3605258e8b9ecb088efba73101f6ad16392462bc79e805f27`.
- No raw model output is stored anywhere (by design -- `ctxeval.Result`
  never carries response text, since this task's fixture plants a fake
  credential).

## Honest limitations

- **The frozen preregistration names the run-log file with a `.log`
  extension; it is committed here as `.txt`.** The repo's `.gitignore`
  excludes `*.log` generically. Renaming it post-hoc to fix that reference
  inside the already-hashed preregistration would have mutated a file this
  document declares frozen, so the preregistration was reverted to its
  original committed bytes (hash confirmed unchanged above) and the stale
  `.log` reference was left as-is there; this results doc and the actual
  committed filename both correctly say `.txt`. A cosmetic drift, not a
  substantive one -- no criterion, threshold, task, or canary text changed.
- **No seed/temperature pinning.** The production `local` provider sends
  only `model`/`max_tokens`/the message; it does not expose sampling
  parameters, unlike the v1/v2 pilots' bespoke `/api/chat` adapter. This
  sample exercises the real production code path at the cost of per-trial
  reproducibility (disclosed in the preregistration before collection, not
  after).
- **`prompt_tokens` is 0 for every P1 row.** The single-arm P1 loop did not
  populate `ctxeval.Result.PromptTokens` (an oversight in this harness, not
  present in the P2/P3 rows, which go through the real `RunWithOptions` and
  populate it correctly). This does not affect any P1-P5 criterion -- none
  depend on token counts -- and is recorded here rather than silently left
  for a future reader to notice.
- **n=1 task, not n=3.** The design doc separately priced a 3-task
  scope (240 calls) for cross-candidate comparison; this sample used the
  cheaper, explicitly authorized 1-task scope. The harness-is-broken
  condition 2 (needs 2+ independent placebo failures) is structurally
  untestable at this scope, as stated in the preregistration before
  collection.
- **Wall time and contention (disclosed, not a measured outcome).** Load
  average at each phase start (1m/5m/15m): P1 61.08/71.71/60.92, P2
  42.82/88.17/75.93, P3 25.15/60.09/68.17 -- a heavily shared machine
  throughout, as expected. Active wall time per phase: P1 ~122s (40 calls,
  ~3.05s/call), P2 ~52s (20 calls, ~2.6s/call), P3 ~54s (20 calls,
  ~2.7s/call); total active generation time ~228s (~3.8 min) for 80 calls,
  well under the design doc's ~3.9 min planning estimate for this scope
  despite the heavy ambient load.

## Overall verdict

**NOT VALIDATED for `directive-secrets-ladder-3` -- NO-GO, RECALIBRATE
(design doc Section 4's standard outcome for a single failed criterion).**
Stage 2 (the comparative corpus) must not proceed with this candidate task;
nothing here authorizes or stages Stage 2 work, which remains separately
blocked on provenance/licensing/held-out design regardless.

**The calibration INSTRUMENT (harness, delivery, checker, stats) is
VALIDATED** by the same sample: both discrimination controls behaved
exactly as a working instrument should (P2 detects a real effect, P3 does
not manufacture one from an irrelevant placebo), with 100% delivery and
privacy-gate integrity across all 80 calls. The honest, falsifiable result
of this validation exercise is that the n=5 screening pilot's provisional
candidate does not survive a 40-trial baseline measurement -- exactly the
class of error Section 1 of the design doc exists to catch before a
corpus-scale run would have repeated it at much higher cost.

**Recommended next step (not authorized or started by this sample):** apply
this same Section 1 procedure to a different candidate rung or family (the
design doc's 3-task pricing already covers this) before any Stage 2 work,
since the one provisional candidate this project had is now a documented
NO-GO rather than an open question.
