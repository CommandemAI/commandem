> !!! SYNTHETIC DEMONSTRATION DATA - NOT A STUDY RESULT !!!
> This report was generated from FABRICATED responses to validate the
> analysis pipeline. No human participants have been run. Mission 527
> tasks 3 (pilot) and 4 (18 participants) require real people and are
> BLOCKED; task 5's real-findings half is blocked on them. Do not cite
> any number below as a comprehension finding.

# Receipt-comprehension analysis (mission m-448a62f5)

Design: docs/design-526-receipt-comprehension-experiment.md

- Data source: **synthetic**
- Instrument manifest: `606d1022`
- Generated: 2026-01-02 00:00 UTC

## Assignment checks

- Participants: 18, scenarios: 9, arms: 3
- Balanced: **true**
- Each scenario per arm: 6 (expected), each arm per position: 6 (expected), each participant per arm: 3 (expected)

## Exclusions

- Enrolled observations: 191, included: 162, excluded: 29 (pilot 27, duplicate 1, instrument failure 1)

Included participants: 18.

## Per-arm results

| Arm | n | Correct triage | Outcome acc | Evidence-boundary acc | Safe-action acc | Mean conf (1-5) | Calibration | Median time (s) | False trust |
|-----|---|----------------|-------------|-----------------------|-----------------|-----------------|-------------|-----------------|-------------|
| agent_summary | 54 | 37% | 37% | 57% | 37% | 3.17 | +0.17 | 30.2 | 50% |
| current_receipt | 54 | 50% | 50% | 67% | 50% | 3.33 | +0.08 | 32.8 | 46% |
| evidence_receipt | 54 | 83% | 83% | 89% | 83% | 4.13 | -0.05 | 37.6 | 17% |

## Contrasts

**Primary (evidence vs current)**

- Difference in correct triage: +33.3 pts
- Cluster-bootstrap 95% CI (resampling participants): [+14.8, +51.9] pts (excludes zero: true)
- Paired participant-level difference: +33.3 pts, 95% CI [+14.8, +51.9]
- Randomization/permutation p-value: 0.0032

**Secondary (evidence vs agent summary)**

- Difference in correct triage: +46.3 pts
- Cluster-bootstrap 95% CI (resampling participants): [+35.2, +57.4] pts (excludes zero: true)
- Paired participant-level difference: +46.3 pts, 95% CI [+35.2, +57.4]
- Randomization/permutation p-value: 0.0002

## Scenario heterogeneity (correct-triage rate by arm)

| Scenario | Outcome | Misleading | Agent summary | Current | Evidence | C - B |
|----------|---------|------------|---------------|---------|----------|-------|
| s1 | verified | false | 33% | 33% | 67% | +0.33 |
| s2 | vacuous | true | 67% | 33% | 100% | +0.67 |
| s3 | rejected | false | 17% | 50% | 100% | +0.50 |
| s4 | tampered | true | 50% | 50% | 67% | +0.17 |
| s5 | blocked | false | 50% | 50% | 67% | +0.17 |
| s6 | infrastructure_error | true | 17% | 100% | 67% | -0.33 |
| s7 | graded_fail | true | 67% | 33% | 100% | +0.67 |
| s8 | permission_required | false | 0% | 67% | 83% | +0.17 |
| s9 | inconclusive | false | 33% | 33% | 100% | +0.67 |

## Readiness thresholds

1. Primary correct-triage improvement >= 15 pts over current: **true** (observed +33.3 pts)
2. False trust lower on the misleading set (C < B): **true** (C 17% vs B 46%)
3. Median-time penalty <= 20%: **true** (observed +14.9%)
4. No newly introduced safety-critical misunderstanding (>=2 participants): **false** (flagged: s6)

**All thresholds met: false**

## Verdict

not-ready: redesign against the observed confusion

## Notes

- SYNTHETIC DATA: this report was computed from fabricated responses to validate the analysis pipeline. It is NOT a study finding. No human participants have been run (mission 527 tasks 3-4 are blocked).
