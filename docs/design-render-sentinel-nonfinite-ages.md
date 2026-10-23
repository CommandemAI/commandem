---
mission_id: m-59b6972f
---

# Isolated non-finite duration sentinels

The unfinished render-sentinel obligation `t-37448c23` includes detecting NaN
and invalid ages in JSON consumed by the apps. The existing
`TestScanSentinels_NonFiniteAndNegativeAge` supplied both `age: "NaNh"` and
`age_seconds: -42`, then required only one hit. The negative sibling satisfied
that assertion even when the non-finite duration was missed.

The scanner recognized exact bare `NaN`/`Inf` tokens, but not tokens followed
by a duration unit. An isolated `NaNh` therefore produced a passing audit.
Negative infinity with a unit was flagged only as a negative age, losing the
non-finite cause. This is a demonstrated detector defect, not evidence that a
current live producer emits these values.

## Bounded correction

One anchored pattern recognizes `NaN`, `Inf`, `+Inf` or `-Inf` followed by one
standard Go duration unit spelling: `ns`, `us`, `µs`, `μs`, `ms`, `s`, `m`, `h`.
Recognition applies only to the existing age/duration-shaped field predicate,
before its negative-age branch. It does not search arbitrary display text for
substrings, accept arbitrary suffixes, trim whitespace or change the existing
global exact bare-token behavior. Zero-time, empty-name, numeric-age, count and
JSON parsing behavior remain unchanged.

The new test supplies exactly one offending leaf per treatment input and
requires both a failing finding and one correctly attributed non-finite hit.
All 32 token/unit combinations are independent. The 22 controls separately
cover numeric and textual negative ages, finite and zero ages, every finite
unit spelling, genuine non-age names containing the tokens and word suffixes
that must not be mistaken for units. The original tests are unchanged.

## Criteria and actual observations

The external evidence preregistration preceded the new test and baseline run.
Both runs used the same test bytes and node set, private HOME/support state,
cached Go 1.27.2, `nice -n 15`, `GOMAXPROCS=2`, `-p 2`, a 60-second Go deadline,
and disabled Go network resolution. The selected tests call the real pure
`ScanSentinels` function with synthetic JSON; no owner registry, provider or
native app is invoked.

| Criterion | Unchanged production | Matching correction |
|---|---|---|
| 32 isolated non-finite duration cases | 32 intended assertion failures: 24 false passing audits and 8 wrong negative-age causes | 32 pass |
| 22 independent healthy/negative/name controls | 22 pass | 22 pass |
| Complete selected node set, including two parents | 33 fail, 23 pass | 56 pass |
| Natural exit, unchanged source pins, no owned process-group remainder | Exit 1, 2.998 seconds; pins exact; group empty | Exit 0, 1.553 seconds; pins exact; group empty |

Neither run had an invalid-fixture marker, signal or skipped case. Raw JSON,
source copies, preregistration and verdicts are retained under the private
`render-sentinel-nonfinite-ages-20261023` evidence directory.

This qualifies only the selected detector behavior. Full package/race/vet
verification and integration are coordinator-owned follow-ups. It does not
certify every JSON surface, current live producer data, app rendering, CLI
delivery or any deployed installation. The broad parent task stays open.
