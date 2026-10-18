---
mission_id: m-59b6972f
---

# Doctor gather-warning roll-up: bounded causal investigation

## Trigger and source hypothesis

The real doctor scores render sentinels, appends gather warnings afterward, then
passes the check to BuildReport. BuildReport trusts the check's existing status.
A delivered warning may therefore coexist with a passing check and report. This
is a source-derived hypothesis before this unit's execution, not an observation
of the owner's live state or an established runtime defect.

## Criteria and instrument, written before the sample

The frozen private source criteria are
`/private/var/tmp/cm-owner-eye-gather-warning-prereg-20261018/CRITERIA_FROZEN.md`
and the subsequent `cmd-assembly-amendment/CRITERIA_AMENDMENT.md`. The amendment
narrows the seam to the actual command rather than changing a shared scorer API.
The command now routes the already-gathered surfaces/claims/errors to a pure
`ownerEyeRenderSentinels` helper. This initial instrument preserves the old
score-then-append order and returns the unchanged rolled-up status and message;
it is not the proposed fix. The actual command is wired to that same helper.
Compilation failure or missing helper is not a semantic RED.

| ID | Synthetic expectation |
| --- | --- |
| G0 | No gather errors returns the unchanged real scorer check and report PASS |
| G1 | One exact delivered gather warning produces check/report WARN and a one-warning summary |
| G2 | A real count-mismatch finding retains exact Fix/Evidence plus gather warning; check/report FAIL and mixed summary |
| G3 | Another failing check remains byte-for-value unchanged; sentinel WARN does not downgrade report FAIL |
| G4 | Two supplied warnings retain both messages and order, check/report WARN, count2 |
| G7 | One real passing surface retains its finding alongside warning, with passing1/warning1 summary |
| G5 | After matching, exact treatment omission must reproduce warning-roll-up RED, then exact restoration must pass |
| G6 | Actual cmd passes gathered errors exactly once; former loop removed; gathering/BuildReport/exit rules unchanged |

The existing roll-up's warn-only summary is `1 warning, 0 passing`; its failing
summary includes the failing count. Tests use those current conventions. No
blanket WARN override, lost warning, dropped original finding or downgraded FAIL
is acceptable. No-gather equality is the healthy opposite. Exact expected RED
from the initial instrument is one healthy leaf PASS and five semantic leaves
FAIL, plus their failing aggregate parent. The test code must actually compile.

## Scope, current state and limits

Only the doctor sentinel assembly hunk, its new focused tests and this record
are changed. The prior notification-budget decoder/classifiers, health, all
shared ownereye scorers and BuildReport remain untouched. Parent reviewed the
behavior-preserving seam before application. No production treatment has been
applied yet; the actual RED and its minimal treatment need root review first.

These are pure fixture controls over already-gathered bytes, claims and strings.
They cannot prove real gather delivery, owner audit output, notification delivery
or all-descendant/global-write absence. No real registry, provider or OS desktop
is invoked. No full suite, native build, install, roadmap edit, commit or land
has occurred for this unit. Broad Mission802 remains pending.


## Actual discrimination, reviewed treatment and exact omission

On committed base720b2846, the behavior-preserving instrument compiled and ran
all six leaves. Actual Go exit1 was natural after20.395s: one no-gather healthy
leaf PASS, five intended semantic leaves FAIL plus their parent, zero SKIP.
The raw output showed exact gather findings present while sentinel status and
report remained PASS, or while an existing FAIL's summary still counted zero
warnings. The independent other-check FAIL and original count evidence were
retained; those assertion failures concern the added sentinel warning status
or stale summary, not loss of their failing findings. Root and an independent
reviewer accepted this RED before treatment.

The reviewed narrow treatment leaves the real scorer unchanged and, when gather
errors exist, derives only this assembled check's status/message from all its
findings. FAIL outranks WARN; all existing findings/Evidence/order remain. With
no gather errors it returns the original scorer result exactly. No global
BuildReport change or new gather call is introduced.

Actual matching: Go0 after19.289s, six leaves plus parent PASS. Then exact
instrument restoration deliberately omitted the treatment: Go1 after4.249s,
identical one healthy PASS/five semantic FAILs plus parent. Restoring exact
treatment bytes yielded Go0 after3.649s, six leaves plus parent PASS again.
Every phase had zero SKIP, exact complete terminal IDs, no duplicate terminals,
no timeout/signals, waited direct process, original group absent and exact
phase source conservation. Controller0 for an expected RED is not Go PASS.

Raw receipts live under
`/private/var/tmp/cm-owner-eye-gather-warning-prereg-20261018/cmd-assembly-amendment/launcher/runs/`
in separate `red-r1`, `matching-r1`, `omission-r1`, `restored-r1` directories.
The original negative outputs were not overwritten or relabeled green.

After restored matching, only the new test's first two comment lines were
updated from private-proposal language to the actual fixture qualification;
the full test body remains byte-exact. The before/after hashes and comment-only
diff are saved as `launcher/TEST_COMMENT_FINALIZATION.json`. Final affected
checks run on that repinned test text. This is a disclosure of comment cleanup,
not an unrecorded source/test predicate change. Their results are pending here.


## Final focused qualification before root commit/integration

This final section supersedes the earlier historical treatment/check-pending
language. No negative or interrupted attempt has been dropped: this unit had
two intentional semantic Go1 phases (initial and omission), no interrupted run,
and two exact matching Go0 phases. The earlier notification-eligibility unit's
introduced malformed-field regression remains separately documented in
`design-802-notification-budget-eligibility.md`; this unit does not rewrite it.

| Phase | Actual result |
| --- | --- |
| Initial actual-command assembly RED | Go1/natural20.395s, one healthy leaf PASS, five intended leaves plus parent FAIL, zero SKIP |
| Matching after reviewed helper-only treatment | Go0/natural19.289s, seven nodes/six leaves PASS, zero SKIP |
| Exact instrument omission | Go1/natural4.249s, same one healthy leaf PASS/five intended leaves plus parent FAIL, zero SKIP |
| Exact treatment restoration | Go0/natural3.649s, seven nodes/six leaves PASS, zero SKIP |
| Affected command race | Go0/natural27.010s,33nodes/27leaves across six parents PASS, zero SKIP; includes prior eligibility and count-claim controls |
| Complete ownereye library race | Go0/natural4.256s,16 tests PASS, zero SKIP |
| Scoped cmd/ownereye vet | Go0/natural3.626s, no diagnostics |
| Existing numbered design Mission-ID guard | Go0/natural12.175s, one test PASS, zero SKIP |
| Explicit private-output cmd build | Go0/natural3.965s, no diagnostics; binary was not installed or invoked |

G0/G1/G2/G3/G4/G7 passed both matching phases. G5 is qualified by the exact
omission/restoration, and G6 is source inspection of actual command wiring,
not runtime E2E gather delivery. Independent source/RED review confirmed the
same production assembly seam and expected assertion failures; tests do not
implement their own substitute roll-up. Final header cleanup changed comments
only, and the affected race checks ran on that repinned test source.

Every saved phase records explicit private environment, nice15/jobs2 launch,
raw stdout/stderr, waited direct child, original process-group observation and
exact nonignored regular-file bytes/HEAD/status before and after. No timeout or
owned signal occurred. This is not a proof of unchanged timestamps, filesystem-
wide no writes, all-descendant absence or actual desktop/notification behavior.
Fixture/temp/cache/evidence writes are expected. Older M802 non-doctor paths
remain exact; no classifier, notification budget, legacy-field decoder, health,
shared scorer or global BuildReport behavior is changed here.

After this documentation-only qualification record, one final private-output
build verifies the final three owned byte pins before and after. Its original
receipt is retained separately as `launcher/final-freeze-build-r1`; no previous
build is overwritten or counted as a test. A failure there would block READY.
The private READY packet pins this final record and all raw qualification files.

There was no full suite, live doctor/owner audit, provider call, OS notification,
native build, install, roadmap change, commit, rebase or land by this author.
Normal coherent commit, selected bounded-task record and integration remain
root-owned and pending; broad Mission802 completion is not claimed.
