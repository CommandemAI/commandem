# Admiral panel coupling: amendment 1 (2026-12-02)

Mission: m-e1c2f028. Amends `PREREGISTRATION.md` (committed in ed4ab424a); that
file is unchanged and stays in force except where this file says otherwise.
Written and committed before any study run. No arm has been run.
Approval: the owner approves this amendment before any run.

## 1. What changed since the preregistration

- Instrument hooks now exist (580746a56, 638265fb7, afee632b9): the LiveSoak
  Admiral knobs, per-pane render counts, STALL lines that carry milliseconds,
  and a readback-gate test. The preregistration's "known limit" that counts are
  keyed by view name only is partly lifted: per-pane counts exist. The frozen
  `view-groups.json` is still required, and the per-pane counts are used only
  if a test shows they agree with the name-prefix grouping on a fixed Bridge
  run (within 5%); otherwise the name-prefix grouping stays the primary.
- DEBUG-only `RenderWatch.stopSamplerForTesting()` and
  `samplerRunningForTesting` were added (afee632b9). They exist for unit tests.
  The study MUST NOT call them: a study run keeps the real 1 s sampler.
- Make targets exist: `make soak-vm` and `make swift-test-batch-vm`.
- The Tart guest (`commandem-tahoe27-qa`) is 4 CPU and 4 GB.

## 2. Already observed before this amendment (disclosure)

- `make soak-vm` ran once on 2026-12-01, to a verdict, and read FAIL with
  `rl.dispatch` STALL lines (recorded in `docs/testing.md`). It is not
  calibrated: whether those stalls come from the 4 CPU guest or from the code
  is unknown. No Admiral arm has been run, so no coupling result has been seen.
- `testBridgeRedrawUsesItsHostWhileAdmiralHasFirstResponder` failed 2 of 3 full
  85-test filter runs on the hooks branch (0 of 4 on base) with "0 is not
  greater than 0" on recorder counts. Cause named in afee632b9: unstopped
  samplers started by two other test classes drained the shared counts. After
  the fix it passed 5 of 5 full-filter runs. That sample is small. The race is
  a timing race, so the test's history is a known flake source and its
  agreement with production counts is not independently shown.
- The sample the preregistration required (2-minute A1 and C) has not been run.

## 3. Calibration before any arm is graded

The VM's own stall behavior must be known before a stall difference between arms
means anything. Required, in this order:

1. Pick a known-good commit: the newest main commit whose most recent host
   `make soak` on a quiet machine read PASS, recorded by hash in the run log.
   If none can be named, calibrate on batch Y (`7cdc44a30`).
2. Run `make soak-vm` on it 5 times, back to back, fresh app process each, with
   `COMMANDEM_STALL_THRESHOLD_SECONDS=0.15`, default `SOAKSECS`.
3. Also run the existing control `SOAK_PLANT=nopass` once; it must exit 0
   (the planted run read red).

Pass threshold (fixed now):

- At least 4 of the 5 runs print `commandem-soak: PASS`, AND
- across all 5 runs, no `HANG` line, AND
- the median count of STALL lines of 150 ms or more per run is at most 1, with
  no run above 3, AND
- the nopass control exits 0.

Outcomes:

- Calibration passes: the study may proceed to the preregistered 2-minute
  sample (A1 and C), then the full schedule.
- Calibration fails: the VM at 4 CPU / 4 GB is too noisy to separate a stall
  effect. Stop. Do not grade any arm. Report the failure. Either the guest is
  resized (that is a new design, re-run calibration) or the stall metric (S,
  P2) is dropped and only the render-rate metric (R, P1) is graded, stated in
  RESULTS.md as a deviation. The owner chooses; the agent does not.
- Calibration may not be repeated until it passes. Every calibration run is
  listed in RESULTS.md, passing or not.

The preregistered K2 (planted control) is not a substitute for calibration: K2
shows a 200 ms stall is visible, calibration shows the baseline is quiet.

## 4. What stays the same

- The four arms A1 to A4, the control arm C, durations (5 minutes after a 30 s
  warm-up, two repeats, seeded shuffle, fresh process per arm), the
  secondary-screen runs, metrics R, S, G, and criteria K1, K2, P1 to P3.
- The planted control: a 200 ms synchronous main-thread block every 30 s,
  tagged to the screen under test. Threshold 0.15 s in every arm.
- Fake agents and synthetic streams only; no model calls.

## 5. Where the study runs, and load

- Venue: the Tart VM `commandem-tahoe27-qa` only. This is the owner's rule
  (no app launches on the owner's desktop), so a quiet host is NOT an
  alternative for arms that launch the app. A host run is allowed only if the
  owner approves, in writing and before the run, a no-activation harness; the
  agent may not choose it.
- Host load gate: the VM load gate (`vm-load-gate.sh`) must pass. Additionally
  the host 1-minute load average must be under 8 when an arm starts.
- Recording: for every arm, the log records host `sysctl vm.loadavg` and guest
  `uptime` at start, every 30 s, and at end; the guest CPU count and memory;
  the commit hash and `CommandemGitCommit`; the shuffle seed.
- An arm is VOID and re-run (not dropped) if the host 1-minute load exceeds 8
  at any sample, or exceeds 12 once. Voided arms stay listed in RESULTS.md.
- Load is a covariate only in the report; it is never used to exclude an arm
  after outcomes are seen.

## 6. Result that means the design is broken

Any of the preregistered conditions (K2 failure; A1 repeats differing by more
than 50% in R; reported panel state not matching the state set), plus:

- Calibration fails the section 3 threshold.
- Arm C logs fewer than 8 of ~10 planted stalls, or logs a stall under 150 ms
  or over 400 ms as the plant.
- A1 logs more than 1 Bridge-tagged stall in either repeat on the VM after
  calibration passed (calibration did not predict the study baseline).
- More than one arm in any single block is voided by load.
- Per-pane counts and name-prefix grouping disagree by more than 5% on the
  fixed Bridge run and no grouping can be frozen.

If any holds, no coupling verdict is reported; the design is fixed and
re-sampled.

## 7. Deviations

Listed in RESULTS.md with the reason, as in the preregistration.
