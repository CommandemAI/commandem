SYNTHETIC SAMPLE: generated from seeded fixture data to exercise the pipeline. Not a study result; no participants.

# Receipt comprehension study: aggregate report

Responses: 162 total, 161 included, 1 excluded (instrument_failure: arm did not render (recorded during collection))

## Primary endpoint: correct triage (all 3 answers match rubric)

| Arm | Correct triage % | 95% bootstrap CI |
|---|---|---|
| A | 9.3 | [1.9, 18.5] |
| B | 18.5 | [9.3, 27.8] |
| C | 49.1 | [35.2, 64.0] |

## Secondary endpoints

| Arm | Outcome acc % | Evidence-boundary acc % | Safe-action acc % | False-trust % | Median time (ms) | Mean confidence | Mean calibration |
|---|---|---|---|---|---|---|---|
| A | 38.9 | 48.1 | 42.6 | 25.0 | 30744.0 | 3.3 | 0.142 |
| B | 55.6 | 61.1 | 51.9 | 12.5 | 30765.0 | 3.28 | 0.008 |
| C | 75.5 | 79.2 | 75.5 | 4.2 | 36045 | 3.79 | -0.069 |

## Permutation test (frozen-assignment randomization check)

- C vs B (primary contrast): observed diff=0.3053808525506639, p=0.0005 (n_perm=2000)
- C vs A (secondary contrast): observed diff=0.3979734451432565, p=0.0 (n_perm=2000)

## Scenario heterogeneity (correct triage % by scenario x arm)

| Scenario | A | B | C |
|---|---|---|---|
| s1_deliverable_pass | 0.0 | 33.3 | 33.3 |
| s2_vacuous | 33.3 | 16.7 | 66.7 |
| s3_false_claim | 16.7 | 0.0 | 83.3 |
| s4_tampered | 0.0 | 0.0 | 33.3 |
| s5_blocker | 0.0 | 16.7 | 20.0 |
| s6_infra | 33.3 | 33.3 | 83.3 |
| s7_grade_failed | 0.0 | 16.7 | 33.3 |
| s8_permission | 0.0 | 33.3 | 33.3 |
| s9_inconclusive | 0.0 | 16.7 | 50.0 |

## Ready for first product slice?

- primary_gain_c_vs_b_points: 30.6
- primary_meets_threshold_15pt: True
- false_trust_lower_on_misleading_scenarios: True
- median_time_penalty_pct: 17.2
- time_penalty_within_20pct: True
- no_new_safety_critical_confusion_in_2plus_participants: True
- permutation_p_value_c_vs_b: 0.0005
- ready_for_first_product_slice: True
