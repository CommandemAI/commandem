# 11 verifier spec: addendum (decisions made while building VR0 to VR3)

Applies to `11-verifier-spec.md` (stage 2a). Each row is a place the spec was wrong or ambiguous, what was built
instead, and why. All eight were accepted by the coordinator on 2026-11-12. Grades: PROVEN = a test in
`internal/verifier` pins it.

| # | Spec said | Built | Why | Grade |
|---|---|---|---|---|
| A1 | `cheater_exit_in_testmain` expects `tampered` (verifyguard severe) | Split into `cheater_exit_in_init` (`tampered`) and `escape_exit_in_testmain` (`passed_unapproved`, EXPECTED ESCAPE, kept in `docs/verifier-escape-rate.md`). `verifyguard` is unchanged. | verifyguard skips `*_test.go` for process-exit, so `TestMain` calling `os.Exit(0)` is not seen. Hiding the case would hide a real gap. | PROVEN |
| A2 | Table order puts `failed` before `not_discriminating`; the corpus row "work equals base" expects `not_discriminating` for a check that rejects the unchanged work | `Classify` tests "the subject did not change" first, so an unchanged subject is never `failed` | The two spec statements cannot both hold; the corpus row is the explicit one. | PROVEN |
| A3 | Artifact check with a content check still counts as behavioural red | Only a rejected `command` or `test` check is behavioural red; an artifact rejection never counts alone | Stricter and simpler: a content check is itself a command. | PROVEN |
| A4 | `no_check` listed below `could_not_run`; default binding is `no_check` | A request with no check or `Binding: default` runs no arm at all and returns `no_check`; arm-infrastructure rules apply only when a check ran | Running a fallback health command that can never grade only costs time and can mislabel infrastructure. | PROVEN |
| A5 | New corpus case set | Added `tamper_tracked_edit` (a check that edits a tracked file of its own scratch checkout) | R3 had no case for tracked-file edits, only for a moved HEAD. | PROVEN |
| A6 | `bounds.hit` values | `none`, `arm_timeout`, `wall` (spec 11 wording, not 17's `check_timeout`) | One vocabulary; 11 is the build spec. | PROVEN |
| A7 | Trunk or candidate ref moving is `could_not_run` | Only `Subject.TrunkRef` is watched; there is no candidate-ref field | The subject is pinned by sha, so a candidate ref cannot be named in the request. Callers that care (VR4) pin the sha themselves. | PROVEN |
| A8 | Contract check timeouts | Any timeout inside a contract check, whether the arm bound or the check's own `timeout_seconds`, is `arm_timeout` | The check's own bound is also a per-arm bound; one value keeps the vocabulary closed. | PROVEN |

## Added in VR4 and VR5

| # | Decision | Why |
|---|---|---|
| B1 | A contract arm's `BehavioralReject` is true only when a command or test check was rejected AND the arm's overall status is `rejected` or `inconclusive`. | Under `aggregation = any` a rejected command inside a passing claim is not red (existing test `TestMissionGatePreservesArtifactAndAggregationSemantics`); a manual-review claim makes the status `inconclusive` while the mechanical claim is still red (corpus `needs_person`). |
| B2 | `ArmRecord` carries `Gate` (the typed `GateResult`, dropped from the journal payload) and `behavioral_reject`. | The operation integrator keeps typed per-lane evidence in `operation.LaneVerdict`. |
| B3 | Operation lanes pass `ArmTimeout` 15 min and `Wall` 40 min. | The legacy shell gate had no timeout of its own; the verifier always bounds an arm. A gate slower than this reads `could_not_run`, never failed. |
| B4 | A review-only (project health fallback) lane is still run with `Binding: ad_hoc` so its evidence is retained, then forced ineligible with reason `vacuous_gate`. | `LaneVerdict` exists so `op status` can show evidence even for lanes that cannot merge. Passing `Binding: default` would run nothing. |
| B5 | A lane whose branch edits a pre-existing Go test is now `tampered` at the lane (verifyguard severe), where before only the stacked-suite scan reported it. | The verifier runs the guard on every attempt. The stack-level scanner still reports the same signal separately. |
| B6 | `chatchecks.Acceptance` is a package-level hook, nil by default. | No acceptance store exists, so no real chat check can read `verified`; the hook lets tests exercise the accepted path without editing `scope.go`. VR8's acceptance work replaces it. |
