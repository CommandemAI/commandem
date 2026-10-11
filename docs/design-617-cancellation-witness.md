---
title: Complete fake-child cancellation witness
description: Wait for delivery content rather than existence of a file being written.
mission_id: m-8feb9153
---

# Complete fake-child cancellation witness

Trigger: the capability Trace full Go gate failed in the unchanged read-executor
parent-cancel test: `child treatment missing: got="" err=<nil>`.
An isolated 20-case repeat reproduced that same failure. Production executor
bytes were unchanged. The child uses `os.WriteFile`, which creates the file
before writing `wait\n`; the parent cancels on `os.Stat` existence. Cancellation
can therefore arrive before the promised startup witness is published.

Criteria, before the correction: the real cancellation watcher must stay active
while the witness is empty, then cancel after exact `wait\n` contents arrive.
The existence-only watcher must be RED on that staged-write control. The complete
adapter suite and a repeated parent-cancel sample must be GREEN after correction.
No production executor, provider, quota, scheduling or output-bound changes.

Verdict: PASS. The extracted existence-only watcher cancelled on an empty
file in the new staged-write control (authentic RED). The corrected watcher
ignored empty and foreign contents, then cancelled on exact `wait\n`.
Complete adapter race suite passed (11.184s); 50 isolated parent-cancel
cases passed (0.549s). Only test instrumentation changed. Normal hooks and
landing are recorded on the scoped board. The two authentic empty-witness failures remain in private
capability receipts. This is an instrument correction, not a production timeout
or cancellation defect claim.

Integration correction: the next full capability gate caught this ledger's
missing stable Mission ID in `TestNumberedDesignDocsCarryStableMissionID`.
Add the actual Mission 617 ID, retaining the failure. This is a documentation
format regression in the fixture unit, not a runtime failure.
