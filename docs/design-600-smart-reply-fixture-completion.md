---
mission_id: m-e1b3c0b9
---

# Smart-reply fixture completion boundary

Trigger: the complete Mission742 Diff commit hook on 2026-10-11 finished
exit1, with 2926 tests, 32 skips and two assertions failing in
`testSmartReplyActualRequestReceivesMetadataAndRefusesStaleResult`.
The two fields were nil after the second request was cleared and the test
slept for 300ms. The first request's real fake-CLI argv/input, reply,
generation metadata and privacy assertions passed. The test, chat,
producer evidence and executor bytes match the already accepted source.

Mechanism hypothesis: clearing increments the smart-reply sequence, but
terminal superseded evidence is emitted only after subprocess capture
finishes and its task resumes. Flushing already queued journal writes
cannot await a future completion. A fixed sleep is therefore an
unqualified synchronization boundary. The failed run alone does not prove
that the child was still pending and does not convict production.

## Criteria written before the discriminating run

| ID | Required evidence | Rejecting result |
| --- | --- | --- |
| F1 | An isolated pinned fake CLI proves that the exact second request received its input and waits behind a fixture output barrier. | A timer or journal shape substitutes for delivery. |
| F2 | Holding that barrier beyond the old 300ms assertion reproduces missing terminal evidence in the real request path; releasing it permits completion. | Setup failure, real provider use, or an unrelated assertion is called the qualifying negative. |
| F3 | The replacement awaits the exact second impression's terminal generated event with a finite deadline, then asserts superseded, zero candidates, empty replies and exactly one terminal event. | Spinner state, an unrelated last row, a larger fixed sleep or an unbounded wait substitutes for completion. |
| F4 | The original first-request argv/input/generation/privacy assertions and all other test methods remain intact. Every barrier is released during teardown and fixtures remain temporary. | Weakened assertions, leaked child, retained canary or production API/behavior change. |
| F5 | Focused restored controls and the complete normal unfiltered Swift commit hook pass on final bytes, followed by actual normal DRYRUN land. | A private patch, filtered check or source review is reported as full acceptance. |

Scope: one existing test method, this causal ledger and a selected bounded
Mission600 task. Production remains unchanged unless a new control
actually convicts it. No provider calls, install, restart, push or owner
data are part of the fixture. Broader Mission600 objectives remain open.
All execution verdicts are pending; the next native slot belongs to the
coordinated Mission745 lane.


First launch attempt is INVALID orchestration evidence, not the timing
control: a named preflight reported another swift-test, but the root caller
failed to branch on its nonzero result and started the new owned compiler.
The root interrupted only that run, after verifying canonical package cwd
and inherited receipt file descriptors; outer130, zero executed tests.
Initial signal guards correctly refused noncanonical receipt paths; no
foreign signal occurred. A later census showed only the owned test, so
actual concurrent overlap and a caused failure are not established. The
failed preflight and interrupted build remain retained. Future launches
explicitly exit on any failed preflight before posting or compiling.

Whole accepted428cde08 adoption preserved the selected600 raw block and
all other missions from its accepted HEAD. The old whole-manifest hash
changed because a new accepted foreign roadmap record was included; a
strict whole-file preservation assertion stopped after successful restore.
That guard-setup failure is separately corrected by verifying the owned
block and exact accepted outside600 union. The test/design bytes remained
unchanged, and no primary dirty state was imported.


The genuine delayed-before control compiled and ran through the repository
Swift wrapper: outer1, one executed test, exactly two intended failures and
zero unexpected failures. Actual second argv/stdin delivery was observed;
while held beyond300ms, its exact terminal count was zero and release/output
markers absent. Releasing the same child produced exactly one generated event:
superseded, zero candidates, empty replies, released/emitted markers present.
Late-terminal and teardown assertions passed. F1/F2 therefore PASS for this
controlled timing boundary. This qualifies the negative against the fixed
sleep, while the original full-hook scheduling/draining cause stays UNKNOWN.
No production change is convicted or made. The candidate keeps original
assertions after an exact-request terminal wait; its restored nine-test suite
and the complete normal hook/land remain pending.


Restored candidate actual verdict: all9 existing SuggestionProducerEvidenceTests
PASS, zero failures/unexpected, outer0. The exact child delivery,300ms held
state and same-child late superseded event were observed again. F3 PASS at the
exact second impression/family and exactly-one terminal boundary. F4 PASS for
unchanged production pins, byte-identical other8 methods, retained original
assertions, temporary fixture and successful teardown assertions. No separate
PID-quiescence or original-failure scheduling claim is inferred. Candidate
SHA256eabb8e8f0cfc1dcc834bfaf1d76e4ccba163bb55e888949e517894355f33faee.
F5 remains PENDING until the complete normal unfiltered Swift hook, coherent
commit and actual normal DRYRUN land. The bounded compiler phase is closed;
the coordinated peer745 owns the next normal full hook slot.


Complete normal unfiltered Swift commit hook actual PASS, outer0, at source
9aa15599; applicable secret/roadmap/workbench hooks also PASS. The successful
pre-commit wrapper suppresses individual test stdout, so no exact full-suite
count is claimed. The running owned Swift/XCTest argv had no filter or skip
arguments. Candidate eabb and production pins remain exact; a backup retains
the first verified source commit. The selected bounded task is now done after
verification. Normal documentation-only closeout and actual immediate DRYRUN
land are the remaining integration steps; no broader600 objective is closed.
The actual normal land receipt is recorded on the scoped project board.
