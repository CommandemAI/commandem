# Receipt-comprehension study

## Question

For realistic unattended-run outcomes, does a structured evidence receipt help
developers identify the correct outcome, the evidence boundary and the safe next
action more accurately than the agent's final message (arm A) or the current
receipt row (arm B)?

## Design

Nine sanitized scenarios, three arms rendered from the same run data, and a
balanced Latin-square assignment: 18 main participants plus a 3-person pilot,
each seeing every scenario once, three per arm. Primary endpoint: correct triage
(all three closed answers match the rubric), with a participant-cluster
bootstrap interval and a permutation test over the frozen assignments.
Thresholds for "ready for a first product slice" are fixed in the design:
`docs/design-526-receipt-comprehension-experiment.md` (status: preregistration
draft; pilot and collection pending).

## Files

- `docs/design-526-receipt-comprehension-experiment.md` (design and criteria)
- `docs/receipt-study/` (frozen instrument: `scenarios.json`, `assignment.json`,
  `runner.html`; synthetic fixture: `sample-responses*.json`,
  `aggregate_report.{json,md}`; its own README)
- `scripts/receipt_study/` (builders, scoring, analysis, tests)
- `internal/receiptstudy/` (Go side of the pipeline)

## Regenerate

```
scripts/receipt_study/run_all.sh
python3 -m unittest discover -s scripts/receipt_study/tests
```

## Results as recorded

None from people. No human data has been collected. The aggregate report in
`docs/receipt-study/aggregate_report.md` is computed from a seeded SYNTHETIC
fixture (162 responses, 161 included, one injected instrument-failure
exclusion) that exercises the pipeline end to end. Its numbers are not a study
result and must not be cited as one.

## Limitations

- The prototype is static; arm C's evidence links are inert, and clicks are not compared.
- The novel-confusion check is a heuristic flag, not a substitute for reading free text.
- This measures comprehension, not whether the underlying gate is effective.

## Provenance and license

Original, synthetic material: no third-party dataset, no personal data. Real
per-participant files must never be committed.
