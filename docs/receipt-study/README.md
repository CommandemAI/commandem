# Phase 527: receipt-comprehension study instrument

This directory + `scripts/receipt_study/` hold the FROZEN INSTRUMENT for the
study designed in `docs/design-526-receipt-comprehension-experiment.md`
(mission 527, "Test whether evidence receipts improve operator
comprehension"). Nothing here recruits, contacts, or collects from people --
it builds the scenarios, the three arms, the balanced assignment schedule,
the offline runner page, and the deterministic scoring/analysis pipeline, and
proves the pipeline works end to end on a synthetic response set.

## What's in this directory

- `scenarios.json` -- the nine sanitized scenarios (`design-526`, "Scenario
  set and ground truth"). Each entry carries `run_data` (the single
  underlying sanitized run evidence every arm renders from), `ground_truth`
  (outcome class, established/not-established claims, safest action,
  acceptable wording), `artifact_files` (small synthetic diff/log/verifier
  snippets -- no personal data, secrets, real account names, or recognizable
  private code), `source_sha256` (the sha256 over the scenario's bundled
  artifact files -- an alias of `source_hashes.artifact_sha256`, named to
  match the literal field name the phase-527 task spec uses), `source_hashes`
  (`artifact_sha256` over the diff/log artifacts, `verifier_sha256` over the
  verifier/grade output, and `receipt_sha256` over the rendered arm-C
  evidence receipt -- design.md's "source artifact, receipt, and verifier
  hashes"), and `rendered_arms` (the
  three static A/B/C HTML renderings, built from `run_data` alone so no arm
  shows information invented for it).
- `assignment.json` -- the balanced Latin-square schedule: 18 main
  participants (`P01`..`P18`) plus a 3-person pilot (`PILOT1`..`PILOT3`).
  Every participant sees all nine scenarios exactly once, three per arm.
  Across the 18 main participants, every (scenario, arm) pair occurs exactly
  6 times and every (position, arm) pair occurs exactly 6 times -- see
  `scripts/receipt_study/assignment.py` for the closed-form construction and
  its balance proof.
- `runner.html` -- a single **offline, static** page (no network, no server,
  no analytics) that looks up a participant ID's schedule, walks all nine
  scenarios with a 90-second timer and the three closed questions (outcome
  class / established claims / safe next action) plus optional free text,
  then a confidence rating, then two qualitative questions and a quote-consent
  checkbox, and downloads a `responses_<pid>.json` file via the browser's
  Blob API. All scenario/arm/assignment data is inlined as one JSON blob in
  the page, so it works from a bare `file://` URL with no build step at
  collection time.
- `sample-responses.json` / `sample-responses.scored.json` /
  `aggregate_report.{json,md}` -- a **synthetic** fixture (seeded, clearly
  labelled `"note": "SYNTHETIC fixture..."`) that exercises the scoring and
  analysis pipeline end to end, including one injected exclusion (a recorded
  instrument failure). This is NOT real participant data and must never be
  treated as a study result.

## The three arms

Arm A (agent summary), arm B (current receipt), and arm C (evidence receipt)
are all rendered from the SAME `run_data` bundle per scenario
(`scripts/receipt_study/render.py`): A and B are strict field subsets of what
C shows in full. The prototype is static -- arm C's evidence links render as
inert text, and clicks are not compared, per `design-526`'s caveat for a
non-interactive prototype.

## Regenerating everything

```
scripts/receipt_study/run_all.sh
```

Runs the unit tests, rebuilds `scenarios.json` -> `assignment.json` (+
validation) -> `runner.html`, regenerates the synthetic response fixture, and
re-scores/re-analyzes it. This is the single command design.md requires for
"assignment checks, exclusions, arm/scenario counts, primary/secondary
tables, intervals, and figures."

Individual steps (also useful when only one input changed):

```
scripts/receipt_study/build_scenarios.py        # scenario_data.py -> scenarios.json
scripts/receipt_study/build_assignment.py       # scenarios.json -> assignment.json
scripts/receipt_study/validate_assignment.py    # proves the balance properties
scripts/receipt_study/build_runner.py           # scenarios.json + assignment.json -> runner.html
scripts/receipt_study/generate_synthetic_responses.py  # pipeline fixture only
scripts/receipt_study/score.py <responses.json>         # deterministic scoring
scripts/receipt_study/analyze.py <scored.json>           # endpoints + thresholds
```

## Running the pilot, then the main study

1. Regenerate the instrument (`run_all.sh`) and open `runner.html` directly
   in a browser (`file://.../runner.html`) -- no server needed.
2. **Pilot first.** Give the three pilot participants IDs `PILOT1`, `PILOT2`,
   `PILOT3`. Confirm every question, timer, and the qualitative/export step
   works. Any wording, timing, or interaction fix after the pilot creates a
   new frozen study version (rebuild `scenarios.json`/`assignment.json`/
   `runner.html` and note the change).
3. **Main study.** Recruit 18 participants (used a coding agent for software
   work in the last three months); assign IDs `P01`..`P18` from
   `assignment.json`. Each participant opens `runner.html`, enters their ID,
   and completes all nine scenarios.
4. Each participant's browser download (`responses_<pid>.json`) is the raw
   response file. Hand it to `scripts/receipt_study/collect_responses.py` to
   store it under the private commandem support directory at mode 0600, keyed
   by a random id (design.md, "Data and reproducibility"):

   ```
   scripts/receipt_study/collect_responses.py responses_P07.json
   ```

   **Real per-participant response files must never be committed to this
   repository.** Only the frozen instrument, deidentified aggregate output,
   consent-safe quotes, the analysis code, and the synthetic fixture belong
   here.
5. Once all real responses are collected, merge them into one file shaped
   like `sample-responses.json` (`{"responses": [...]}`, one entry per
   scenario per participant) and run `score.py` then `analyze.py` on it. Pilot
   observations are excluded automatically (`score.py` marks any
   `PILOT*` participant `excluded: pilot_participant`).

## Scoring and analysis, in brief

`score.py` is pure rule-matching against the frozen `ground_truth` -- no LLM
judges an answer. A response's `correct_triage` requires all three closed
answers to match: exact outcome class, exact established-claims set
(including the fixed "insufficient evidence" option, established only for
`s9_inconclusive`), and the exact safest action. `false_trust` is scored only
on the four misleading-success scenarios design.md names
(`s2_vacuous`, `s4_tampered`, `s7_grade_failed`, `s6_infra`): true when the
participant picked `verified_success` or `merge_and_close` on one of those.

`analyze.py` reports:

- the primary endpoint (correct-triage % per arm) with a cluster bootstrap CI
  that resamples **participants**, not rows;
- the secondary endpoints design.md lists (outcome/evidence-boundary/
  safe-action accuracy, false-trust rate, decision time, confidence,
  calibration = confidence minus correctness);
- a permutation/randomization test (`permutation_test_diff`) that shuffles
  each participant's own arm labels among their nine observed outcomes,
  preserving the 3-per-arm design, and reports a two-sided p-value against the
  observed C-vs-B and C-vs-A differences -- the "randomization/permutation
  analysis over the frozen balanced assignments" design.md calls for;
- per-scenario heterogeneity (a design that only helps the easy verified case
  should show it here);
- a coded proxy for "a newly introduced safety-critical misunderstanding that
  appears in two or more participants" (a wrong outcome choice picked by 2+
  arm-C participants on a scenario where no arm-B participant ever picked it)
  -- this is a heuristic flag for follow-up, not a substitute for a human
  qualitative read of the free-text answers; and
- the four "ready for first product slice" threshold checks from design.md
  (>=15pt primary gain over B, lower false trust on misleading scenarios,
  <=20% median-time penalty, no novel-confusion flag), plus a combined
  `ready_for_first_product_slice` boolean.

Exclusions are always visible, never silently dropped: `n_total_responses`,
`n_included`, `n_excluded`, and `exclusion_reasons` are reported alongside
every table. Only a recorded instrument failure, a duplicate
(participant, scenario) submission, or a pilot participant is excluded --
matching design.md's "Exclude only the preregistered pilot, duplicate
participant IDs, or a recorded instrument failure."

## Tests

```
python3 -m unittest discover -s scripts/receipt_study/tests
```

Covers the Latin-square balance proof (`test_assignment.py`), the scoring
rules including exclusions and false-trust logic (`test_score.py`), the
analysis pipeline's behavior on identical arms (must not manufacture a
spurious win), a clear win, exclusion visibility, and scenario heterogeneity
(`test_analyze.py`), and the private-support-dir collection helper
(`test_collect_responses.py`).
