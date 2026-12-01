# Admiral panel coupling: preregistration

Mission: m-e1c2f028 ("Admiral panel coupling: measure, then decouple Bridge
from Admiral status"). Squadron sq-0b11c6d5. Tier: Local (engineering study,
no public claim). Written and committed before any run.

## Question

Does the Admiral panel (closed, open idle, open streaming) measurably increase
render work or main-thread stalls in the screen beneath it (Bridge, Plan, a
project chat), beyond run-to-run variation?

## Hypothesis

H1: With the panel open, Bridge redraws more often or stalls more than with it
closed, because `AdmiralPanelHost` wraps every main screen
(`CommandemWindow.swift`, `admiralDetail`) and the three Admiral pollers
(status 60 s, wakes 20 s, steps 20 s) publish state the host observes.

H0: Panel state does not change Bridge render rate or stall counts beyond the
spread of repeated closed-panel runs.

## Build under test

Installed batch Y (`CommandemGitCommit 7cdc44a30`) or later main with the same
RenderWatch export. Debug app, run inside the Tart QA VM
(`commandem-tahoe27-qa`) via `scripts/vm-run.sh`. Never on the host desktop.
Fake agents and synthetic streams only; no model calls.

## Instrument (must exist before the sample)

The study drives the real app through the LiveSoak harness with these knobs.
None of the Admiral knobs exist at commit time of this file; they are a
precondition, built and reviewed separately:

- `COMMANDEM_SOAK_ADMIRAL=closed|idle|stream|stress`: sets the Admiral panel
  state for the window (panel open/closed, default Strip size, right side).
  `stream` appends a long synthetic answer to the Admiral transcript at the
  soak token rate (50 tokens/s) for the whole arm. `stress` is `stream` plus
  the three Admiral pollers forced to 1 s.
- `COMMANDEM_SOAK_SCREEN=bridge|plan|chat`: the main screen under the panel,
  held fixed (no project rotation, no typing) so only panel state varies.
- `COMMANDEM_SOAK_PLANT_STALL_MS=200`: the planted control, a 200 ms
  synchronous main-thread block every 30 s, entered from a view on the screen
  under test, so the stall line must carry that screen's pane/window tag.
- Every arm runs with `COMMANDEM_STALL_THRESHOLD_SECONDS=0.15` (the default
  1 s would hide a 200 ms plant), a private `COMMANDEM_SUPPORT_DIR`, and the
  throwaway defaults suite.

Known limit of the instrument: `renderwatch-counts.json` is keyed by view
name only (`countsByView` sums across hosting contexts). Per-pane render rate
is therefore computed by assigning views to screens by name prefix, with the
assignment table frozen in `view-groups.json` before the sample. Per-pane
tags exist only on STORM/STALL/HANG lines.

## Arms and schedule

| Arm | Panel | Stream | Pollers |
|---|---|---|---|
| A1 | closed | none | default |
| A2 | open, idle | none | default |
| A3 | open | long fake answer | default |
| A4 | open | long fake answer | forced 1 s |
| C  | A1 + planted 200 ms stall every 30 s | | |

- Primary screen: Bridge. Each arm 5 minutes after a 30 s warm-up (discarded),
  two repeats, order randomized per block by a seeded shuffle (seed recorded
  in the run log). Fresh app process per arm.
- Secondary screens: Plan and a project chat, A1 and A3 only, 2 minutes each,
  one repeat. Secondary results are descriptive, not confirmatory.

## Metrics

- R: render rate of the screen-under-test view group, (counts at end minus
  counts at warm-up end) / seconds, from `renderwatch-counts.json`.
- S: STALL and HANG lines in `render_storms.log` tagged to the screen under
  test, and their total duration.
- G: total render rate of all views (context).
- Project-switch timing: not measured (screen held fixed); out of scope.

## Criteria (verdict per criterion)

- K1, instrument live: in every arm the counts file updates at least every
  10 s and R > 0. Fail means the run is void.
- K2, control discriminates: arm C logs at least 8 of its ~10 planted stalls
  at 150-400 ms, each tagged to the screen under test, and arm A1 logs at most
  1 stall. If C fails, the design is broken: stop, fix, re-sample.
- P1, render coupling: coupling is REAL for arm k (A2-A4) if both repeats of
  Bridge R exceed the larger A1 repeat by more than max(20%, 2 x the A1
  repeat spread). NULL if both repeats fall within A1's range plus 20%.
  Otherwise INCONCLUSIVE.
- P2, stall coupling: coupling is REAL for arm k if its repeats together log
  at least 3 more Bridge-tagged stalls than the A1 repeats together, or any
  HANG. NULL if the difference is 0 or 1. Otherwise INCONCLUSIVE.
- P3, poller attribution (descriptive): if A4 is REAL and A3 is NULL, the
  pollers are the named mechanism; if A3 is REAL, the stream is.

## Result that means the design is broken

- The planted stall is missing, mistimed, or tagged to the wrong pane (K2).
- A1's two repeats differ by more than 50% in R (the noise floor swamps any
  plausible effect; lengthen arms before concluding anything).
- The panel state the harness reports does not match the state set (read
  back from the panel model in the run log).

## Sample before the full run

Sample: one 2-minute A1 and one 2-minute C on Bridge in the VM. Pass needs
K1 and K2. Only then the full schedule above.

## Deviations

Any change to arms, durations, thresholds or groups after this commit is
listed in RESULTS.md with the reason.
