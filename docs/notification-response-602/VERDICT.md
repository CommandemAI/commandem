# Native notification response verdict

Notification control verdict: **PASS**. The normal gate on the integrated
source passed and the fix landed as `e2c3ece3`. Only the bounded notification
task is complete; Mission 602's broad Task 4 remains open.

The original custom-dismiss callback recorded a dismissal, then opened the
approval and activated the app. The qualified six-control baseline exited 1:
three dismissal assertions failed, while the other five controls passed.
[The immutable RED receipt](baseline-receipt.json) binds that original source,
test and criteria snapshot. It does not describe the later seventh control.
The baseline was not repeated when ownership returned to this workbench.

The behavioral correction is `defer` completion plus an immediate return after
recording dismissal. The native delegate forwards exact identity, action and
metadata into the same handler that the controls exercise. Effects are injected;
the controls never request an OS notification or activate the owner app.

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| Instrument discriminates the original bug | PASS | Actual RED: one route and one activation on dismissal; three expected assertion failures. |
| Dismissal records once, completes once, never routes or activates | PASS | [Focused GREEN receipt](green-receipt.json): seven controls, exit 0, no failures. |
| Approval and non-approval clicks retain their behavior; legacy metadata completes | PASS | Three compatibility controls in the same GREEN run. |
| Standard journal separates dismiss/open and excludes content and route metadata | PASS | Actual private Swift journal, mode 0600; content and route canaries absent. |
| Strict and Incognito leave no persisted row | PASS | Two private-mode controls over both actions; valid in-memory rows, no journal file. |
| Compiled metrics separates dismiss/open and deduplicates exact repeats | PASS | [Six CLI cases](metrics-receipt.json) from the actual synthetic Swift journal. |
| Full normal Swift gate | PASS | [Actual normal hook receipt](normal-gate-receipt.json): unfiltered Swift process observed; exit 0 and hook `Passed`. |
| First repository commit gate | FAIL | [Retained negative](commit-negative-receipt.json): 2,725 tests, 32 skipped, one returning-transcript visibility failure. Notification controls passed. |
| Unchanged-source tab-switch isolation | PASS | [Two existing controls](tab-isolation-receipt.json) passed after fresh no-other-native-test metadata. Cause remains unknown. |
| Full normal commit retry | PASS | [Actual retry receipt](commit-retry-receipt.json): exit 0 and full normal Swift hook `Passed`; first negative retained. |
| Integrated-source gate and landing | PASS | [Integrated receipt](integration-receipt.json): full normal commit exit 0 on base `32fba59a`, immediate land exit 0, source commit `e2c3ece3`. Initial roadmap conflict preserved both lanes' tasks and comments. |
| Earlier manual-clear and producer changes survive integration | PASS | Seven protected source/test paths byte-match the tested base and primary; root464 is an ancestor and its manual-clear callback remains connected. Independent source review agrees. |

The journal export contains only synthetic Standard-mode rows. Each metrics
invocation reads its own private temporary `COMMANDEM_HOME`; it cannot read the
owner's journal. Response-only rows must report zero submitted/presented events,
so this check cannot fabricate delivery.

| CLI case | Unique rows | Opened | Acted / dismiss |
| --- | ---: | ---: | ---: |
| Dismiss only; duplicate dismiss | 1 | 0 | 1 |
| Open only; duplicate open | 1 | 1 | 0 |
| Both; duplicate both | 2 | 1 | 1 |

All six cases reported zero submitted/presented events, invalid rows and expired
rows. The Swift journal hash in both runtime receipts is identical, binding the
report check to the rows actually written by the tested callback pipeline.

The normal hook suppresses successful suite stdout, so its total and skip counts
are not available. None are invented. Its synthetic snapshot fixture exited,
and the owned Swift and XCTest processes closed after the gate passed.

The final integrated run began after the previous peer's Swift/XCTest processes
exited, two empty bounded inventories and an immediate empty launch preflight.
A peer matrix test started later; that overlap is retained in the receipt.
The normal hook still passed. This proves the tested gate result, not
whole-machine quiet or a cause for the earlier tab-render failure. All three
observed owned Swift, XCTest and snapshot processes closed before landing.

The later mandatory commit attempt failed only native transcript painting on a
return switch. Saved messages and conversation pins remained correct. Both tab
switch cases passed in isolation without any source changes. Overlapping suites
and fixed settling time are possible explanations, not proven causes. The
negative is retained rather than presented as an all-green verification history.

Limits: these controls qualify callback effects, privacy retention and report
compatibility. They do not qualify physical OS clicks, banner visibility,
expiry, acoustic behavior or the installed app. No install, restart, push,
provider call or demo recording is part of this unit. The normal suite's own
workbench-built snapshot fixture is part of the required UI regression gate;
it does not launch the owner's installed app. Mission 602's broad Task 4 remains
open for the separately owned suggestion, voice and responsiveness work.
