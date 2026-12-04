# Experiment: calibrate the VM soak (does it separate clean from planted?)

**Pre-registered 2026-12-03, before any soak run for this question.** Mission
m-e0a9666c ("Test harness: no false greens"). Owner-side approval: coordinator
confirmation 2026-12-03. No real-provider spend: the soak runs the debug app
against a throwaway support directory and a seeded fixture registry.

## Trigger and question

`docs/testing.md` says the first VM soak (2026-12-01) read FAIL on the 4-CPU guest
with `rl.dispatch` STALLs and that the cause is unknown, yet CLAUDE.md requires a
soak for UI-perf changes. A gate that fails on unchanged code, or cannot be seen
failing on broken code, proves nothing.

**Question.** On unchanged main, in the 4-CPU Tart guest, does `make soak-vm`
(a) pass, and (b) fail when a main-thread block is planted? If clean and planted do
not separate, is it the guest's CPU count or the metric?

## Design

- **Arms.** CLEAN: unchanged main, no plant. PLANTED: the same build with
  `SOAK_PLANT=mainsleep`, which blocks the main thread for 2.5 s three times
  (at 10 s, 25 s and 40 s into the 90 s soak). The plant code is inert unless the
  env var is set and is committed before the first run.
- **Reps.** 5 per arm, interleaved C, P, C, P, ... (never batched by arm, so load
  drift cannot map onto the arm boundary). One VM lease per batch, same guest
  (`commandem-tahoe27-qa`, 4 CPU), `SOAKSECS=90`, defaults otherwise.
- **Recorded per rep.** Verdict (PASS line, or FAIL), guest exit, count of STALL,
  HANG and STORM lines, the plant's own log lines, host 1-minute load at start.
- **Load rule (amended 2026-12-03 before any run, on coordinator instruction).**
  The soak's own gate stays at its default of 14: host load leaks into the guest's
  timing, so a looser gate would confound clean versus planted (a clean rep failing
  from host load would look like an uncalibrated soak). Each rep starts only with
  host 1-minute load under 14 and the lease is taken only then; if load is not under
  14 at the next rep, the lease is released and the run waits. If load never gets
  under 14 by 07:00 EST on 2026-12-04, stop and report; the bar is not lowered. The
  host load at the start of every rep is reported beside its verdict. (An earlier
  draft of this file said 60; that was a build-slot limit, not the soak's.)

## Criteria (fixed now)

- **C1 Planted fails.** Planted verdict is FAIL in 5 of 5 valid planted reps.
- **C2 Clean passes.** Clean verdict is PASS in at least 4 of 5 valid clean reps.
- **C3 Separation.** clean pass rate minus planted pass rate is at least 0.8.
  C1 and C2 together imply it; it is the headline number.
- **C4 Treatment delivered, from logs.** Every planted rep's log shows all three
  plant lines ("soak plant: mainsleep ... blocked main 2.5s") and at least one
  STALL or HANG line after the first plant line. A planted FAIL with no plant line,
  or whose only red is something else, is not a discriminating result and does
  not count toward C1.
- **C5 Attribution on clean.** If any clean rep fails, the failing lines are
  quoted and classified: `rl.dispatch` STALL under load (environment) versus
  anything else.
- **Invalid reps.** Guest exit 2 or 3, "no projects loaded", boot or ssh failure,
  or a lease failure: invalid, excluded from the denominators, rerun (at most 3
  reruns per arm, then stop and report).

## What would mean the design is broken

- Any planted rep reads PASS with all plant lines present: the soak cannot see a
  main-thread block, and the gate is worthless as written.
- Clean fails in 3 or more of 5: the gate is not calibrated for this guest; a FAIL
  there is not evidence of a regression.
- Clean fails and planted fails alike (no separation): same conclusion.

## If clean and planted do not separate (fallback ladder, in order)

1. More guest CPUs (8) for both arms, 3 reps each, interleaved, same criteria
   (this needs the VM stopped; `tart set --cpu 8` is reverted afterward to the
   original value, which is recorded before the change).
2. A main-thread-busy-sample metric: add a count of main-thread busy samples over
   a threshold to the verdict, and compare arms on that number, with the same
   interleaving.
3. Report, with the table, that the VM soak is not calibrated; change nothing
   about the gate's claims beyond what the table supports.

## Reporting

A table of every rep (arm, verdict, STALL/HANG/STORM counts, plant lines, host
load), a verdict per criterion C1 to C5, and the lease log. `docs/testing.md`
changes only as the result supports (no "calibrated" claim unless C1 to C3 hold).
Any deviation from this plan is listed, not smoothed over.

## Data already observed

The 2026-12-01 first VM soak read FAIL with `rl.dispatch` STALLs (recorded in
`docs/testing.md`). No clean or planted rep of this design has been run.
