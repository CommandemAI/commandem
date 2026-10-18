---
mission_id: m-59b6972f
---

# Notification-budget eligibility: policy-alignment investigation

This bounded unit investigates task `t-37f3cd60`. It does not change notification
delivery, classification, timers, native UI, or the budget scorer. Production
changes require review of the actual RED and a minimal treatment proposal.

## Trigger, rubric and confidence

The current owner's-eye doctor and health collectors append every board message
and every inbox item to the notification-budget scorer. The original
`docs/owners-eye.md` rubric explicitly called for that input and reported the
historical board/killed volume. The collector therefore implements that older
rubric; this investigation must not retrospectively call that history fabricated
or claim the collector originally violated its documented specification.

Current authoritative policy is narrower. `internal/notifications` records the
owner's later decision that no board message notifies a human, regardless of
kind; board records remain available for audit and tracking. Killed runs are
also activity-only. `contract.InboxItem.Notify` is always emitted, including
false, and explicitly means notification versus activity-only. The budget's
purpose is notification volume, so treating an explicit activity-only event as
an actionable notification-budget alarm is a policy-alignment gap to test.

No actual owner state is inspected. All controls use private synthetic support,
home and board/inbox fixtures. Input dates are comfortably within the budget
window. Unique titles prevent deduplication from concealing the tested volume.
The distinction under test is eligibility, not whether an OS notification was
actually submitted, presented or acted on. No delivery proof follows from
`notify:true` or from these aggregate checks.

## Criteria frozen before the first run

| ID | Control and expected result | Broken or inconclusive instrument |
| --- | --- | --- |
| B1 | Actual stored board fixture retains all100 status messages, but the doctor budget collector contributes0 notification-eligible events and no budget failure | Missing fixture records, collector error or unrelated source failure is not an eligibility RED |
| B2 | Same100 board statuses do not fail the actual cheap health budget check | An error/timeout in another health data source is not a policy RED |
| I1 |100 distinct inbox rows carrying explicit `notify:false` and kind killed contribute0 eligible events and no budget failure | Missing rows or failed JSON delivery is not a policy RED |
| I2 |100 explicit `notify:false` rows with an unfamiliar kind likewise stay outside the notification budget | This does not certify the unfamiliar kind for notification delivery |
| A1 |11 distinct `notify:true` approvals remain11 input events and fail the existing10-per24h budget | Silently excluding all inbox events breaks the healthy discriminator |
| A2 |11 repeated eligible approval rows retain raw11 but collapse to1 episode and stay within budget | This unit must not weaken or replace the existing repeat-collapse scorer |
| U1 | Legacy row with omitted notify remains visible conservatively; a known approval is retained | Eligibility and delivery are UNKNOWN; omission is not authoritative false |
| U2 | Legacy row with omitted notify and an unrecognized kind remains visible and triggers the existing unmapped-kind failure | Silently dropping unknown legacy data cannot create a reassuring PASS |

U1/U2 preserve current compatibility visibility for this initial discriminator.
Whether and how the final report should disclose omitted legacy eligibility is
part of the treatment proposal; no claim that the flag was observed is allowed.
The initial tests must compile against current production functions and fail on
the behavioral assertions, not on a missing proposed API.

## Scope and next decision

Candidate production scope is only `doctor_ownereye.go`, `health_ownereye.go`,
focused tests and this causal record. Reuse current classification/Notify
evidence rather than invent another classifier. Do not alter the scorer's
budgets, deduplication, current notification policy or actual delivery. Preserve
the historical every-activity observations, while explicitly documenting any
new notification-eligible rubric. Broader task/Mission completion is not implied.

## Actual pre-treatment discrimination

`/private/var/tmp/cm-owner-eye-notification-budget-20261018/baseline-r1/`
retains raw Go JSON output, explicit launch/environment, full source-before/after
pins and the result. The command selected only
`TestOwnerEyeNotificationBudgetEligibility`, nice15, Go jobs2/GOMAXPROCS2,
private HOME/support/TMP, with no provider credentials forwarded.

Actual Go exit1 was natural after28.954s: **four healthy leaves PASS, four
intended leaves FAIL plus their aggregate parent, zero SKIP**. Both actual board
collectors counted the100 activity-only records and failed their budget. The
doctor counted100 explicit `notify:false` killed rows and100 explicit-false
unfamiliar-kind rows. Fixture retention/delivery assertions passed; this was not
a compiler failure, timeout or missing proposed API.

The11 distinct eligible approvals still exceeded the existing budget; repeated
eligible approvals retained raw11/collapsed1; omitted legacy eligibility stayed
visible; the unfamiliar legacy kind retained its unmapped-kind failure. Those
four opposites passed. The direct outer process was waited; its original group
was observed absent; no owned signals or timeout occurred. Exact before/after
source pins matched for that phase. No all-descendant or global-write proof is
claimed. The outer evidence controller exited0 to retain the delivered RED;
that is not a Go-test PASS.

The source-level mechanism is now behaviorally discriminated under the amended
policy rubric: the doctor wire struct never decodes `notify`, both board loops
skip the current board classifier, and both inbox loops append unconditionally
(the health loop already receives the authoritative typed `Notify` field).

## Minimal treatment proposal, not yet applied

- Consult existing `notifications.ClassifyBoardMessage` before including board
  rows in each collector; do not modify the classifier or board persistence.
- Decode the doctor's wire `notify` as an optional Boolean. Explicit false is
  excluded; explicit true remains eligible. Keep omitted legacy rows visible
  conservatively rather than silently inventing an observed false value.
- Honor the existing typed `Notify` field on health's in-process inbox rows.
- Add a disclosed legacy-eligibility warning to the doctor report if absent
  wire flags contribute provisional events; any already-failing budget remains
  failed. The exact warning representation needs root review and its own focused
  controls before production. Neither this warning nor `notify:true` certifies
  actual OS submission, presentation or engagement.

At that initial RED closure, production treatment, matching/race/affected checks
and any roadmap/integration record remained pending root review. The initial
phase changed no production code and ran no full suite, native build, install,
provider or owner-tree scan.

## Approved instrument-seam amendment before warning treatment

Root approved extracting the actual command's existing budget-scoring call to
`ownerEyeNotificationBudget(events, surfaces, now)`. The event collection order,
clock argument, scorer call and returned check are unchanged. This is an
instrument seam, not the eligibility or warning treatment. The real command is
wired to the helper and the new tests call that same budget builder; no proposed
missing function may supply a compiler-error RED.

Additional criteria, written before this phase: an omitted-flag known approval
must produce a budget WARN plus a named `legacy_inbox_eligibility` warning with
count and explicit eligibility/delivery UNKNOWN. Eleven legacy approvals must
retain the over-budget FAIL while also disclosing uncertainty. An unmapped
legacy kind must retain its existing FAIL and uncertainty warning. A known
`notify:true` approval must remain PASS with no legacy warning. No warning
implementation or collector eligibility treatment has been applied yet.

The additional actual-builder warning phase then exited1 naturally after19.503s:
one known-flag healthy leaf PASS, three intended missing-warning leaves plus
their aggregate parent FAIL, zero SKIP. The over-budget and unmapped original
FAILs remained present; what was absent was the explicit uncertainty warning.
The real command was wired to the extracted builder during this phase. The
owned process was waited and its original group absent, no signals/timeouts,
exact source-before/after. `warning-baseline-r1/` preserves its original logs
and receipts separately from the original eligibility RED.

## Approved narrow treatment, matching pending

After both actual REDs, root approved consuming the existing board classifier,
the doctor's optional wire `notify`, and health's typed flag. Those collectors
now skip activity-only inputs. The budget builder still invokes the unchanged
pure scorer, then appends the fixed, content-free legacy warning when needed;
its aggregate status/message are updated without downgrading an existing FAIL.
Unknown legacy rows remain provisional inputs. No classifying/delivery policy,
timer, scorer budget, repeat logic or activity semantics changed. A dated policy
amendment is appended to `docs/owners-eye.md`; the original rubric/data remain.

Exact matching, focused/race affected tests and final review remain pending.
There is still no full suite, native build, install, provider, owner-data scan,
commit, roadmap edit or integration result for this unit.

## Regression amendment before commit: malformed notify cannot erase a batch

Initial matching actually passed all14 nodes, but root's independent review
identified a possible new regression: decoding a newly recognized `notify`
field as `*bool` can reject the entire inbox when one row contains a nonboolean
value. The older decoder ignored that field. The initial14-node pass (12leaves plus two parents) does not
qualify mixed malformed batches; it remains a source-specific historical result.

Before testing this concern, the amended criteria are:11 distinct known-true
approvals plus one string/object/null notify must retain all12 conservative
inputs and their existing budget FAIL. Current versus exact saved pre-treatment
doctor-source controls distinguish an introduced field-decoder regression from
an inherited whole-JSON parse problem. The old doctor source is reconstructed
with only the already-qualified actual-builder extraction and must match its
saved warning-baseline hash. Any temporary source swap is confined to that owned
file and restored exactly; it is not a clean-whole-main claim. Separately, the
new builder must disclose one UNKNOWN field, preserve FAIL and never echo the
submitted malformed value. Missing/invalid outer JSON semantics are not broadened.

No malformed-field correction has been applied before these controls.


The mixed-field current-source phase then exited1 naturally after29.531s:
string/object conservation and disclosure each failed (four leaves plus two
parents), while both null leaves passed. The exact pre-treatment doctor source
with its previously qualified builder extraction passed the conservation-only
control: three string/object/null leaves plus parent, exit0 after28.776s. This
old-source control did not require the newly desired warning. The temporary
file swap restored the exact candidate doctor bytes; the other four owned
paths and Git refs/index were not changed by the swap. These results convict
an introduced whole-batch rejection from recognizing the field as `*bool`.

After those controls, the wire field becomes `json.RawMessage`, interpreted
independently. Only exact JSON Boolean false excludes a row; true remains
eligible; missing, null and other types remain provisional with the fixed
missing-or-invalid Boolean warning. No submitted field value is echoed. The
outer JSON parser, scorer, classifier, activity handling and valid siblings
remain unchanged. Matching22nodes (18leaves/fourparents), affected race and
source review are next; no result for that correction is asserted here yet.


## Final bounded qualification, before normal commit/integration

This section supersedes the earlier historical matching/review-pending language;
the original failed phases and the introduced `*bool` regression remain retained.
All phases used nice15/jobs2, private fixture HOME/support/TMP, with no owner-data
scan or credentials forwarded. Test-node counts include parents; they are not
claims of that many independent criteria.

| Phase and saved receipt directory | Actual outcome | Qualification |
| --- | --- | --- |
| `baseline-r1` | Go1, natural28.954s; four healthy leaves PASS, four intended leaves plus parent FAIL | Current-policy eligibility mismatch convicted; historical every-activity rubric preserved |
| `warning-baseline-r1` | Go1, natural19.503s; one healthy leaf PASS, three intended leaves plus parent FAIL | Real-command builder lacked the additional explicit legacy-uncertainty warning |
| `matching-r1` | Go0, natural22.656s;14nodes/12leaves PASS, zero SKIP | Initial eligibility/warning sample only; did not cover malformed new fields |
| `malformed-current-red-r1` | Go1, natural29.531s; two null leaves PASS, four string/object leaves plus two parents FAIL | Newly introduced Boolean-field decoder rejected valid sibling rows and their over-budget FAIL |
| `malformed-original-conservation-r1` | Go0, natural28.776s; four nodes/three leaves PASS, zero SKIP | Exact saved original doctor plus qualified builder retained all12 rows and FAIL; no new-warning requirement imposed on old source |
| `tolerant-matching-r1` | Go0, natural20.653s;22nodes/18leaves PASS, zero SKIP | Original eligible/ineligible opposites plus missing/null/string/object compatibility, warning and failure conservation |
| `affected-cmd-race-r1` | Go0, natural30.404s;26nodes/21leaves PASS, zero SKIP | Same focused controls plus existing cross-surface count-claim controls under race detection |
| `affected-libraries-race-r1` | Go0, natural3.214s;24 tests PASS, zero SKIP | Complete `internal/ownereye` and `internal/notifications` tests under race detection |
| `affected-vet-r1` | Go0, natural4.486s; no diagnostics | Scoped vet of cmd, ownereye and notifications; not a full-suite result |

Each saved phase records exact invocation/environment, PID/PGID/birth, waited
terminal, raw logs and exact source-before/after. No timeout or owned signal
occurred; each original process group was absent after wait. The original-source
control additionally records exact restoration of the saved candidate doctor
bytes. Source conservation is the saved nonignored regular-file byte inventory,
HEAD and Git status for that phase; it does not prove unchanged timestamps,
filesystem-wide absence of writes or absence of all descendants. Private fixture
writes, cache activity and durable evidence writes occurred as expected.

Independent root and peer source reviews cleared the corrected RawMessage
version after withdrawing the earlier `*bool` review. Only an exact JSON Boolean
false is excluded; true is eligible; all other valid JSON values are retained
provisionally with a fixed count-only uncertainty warning. No submitted malformed
value appears in that warning. The existing scorer/classifiers, budget thresholds,
repeat collapsing, activity semantics, notification delivery and timers are unchanged.
Invalid outer JSON remains outside this bounded field-tolerance fix.

No full `go test ./...`, live owner audit, OS notification, native build, install,
provider call or live delivery validation was run for this unit. Normal commit,
roadmap bounded-task record and integration remain pending root ownership; broad
Mission802 and its broader notification-budget task are not declared done here.
