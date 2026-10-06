---
mission_id: m-336ad850
---

# Mission 671: Swarm per-turn lease retirement

## Trigger and evidence

Watched turns may share a working directory, and concurrent web requests call
`ChatViaAgent` in the same server process. The original `AcquireAt` release
predicate removes every holder matching the current PID and directory, rather
than just the entry created by that acquisition. An original-source direct
control admitted two same-PID, same-directory, same-task holders, released only
A, and observed two entries become zero. The distinct-directory control and
explicit project/global cap controls passed. This is a measured primitive
defect, not a hypothesis about provider behavior.

The first actual-child control observed zero holders while watched B remained
pipe-held, but its unattended marker checks were invalid. `UnattendedTurn`
buffers text until completion; it does not fill the watched-only streaming
channel. Preserve this failed instrument run. Amendment I1 requires an actual
successful child-start hook and pending pipe for unattended C/D, then verifies
their returned marker and mode after owned drain. Watched A/B still require
streamed markers before the verdict. The corrected original-source repeat
then passed every instrument check and all five healthy opposite controls.
Only the direct sibling-retirement control and same-directory actual-child
control failed: after A finished, B remained pipe-held with zero ledger
entries, and an actual synthetic unattended C started instead of returning
project `ErrBusy`. C/B/D all drained with their expected markers and modes.
The failed first instrument run remains part of this chronology.

Mission 670's accepted watched/unattended classification remains unchanged.
This is a separate retirement problem. No provider, installed CLI, account,
web server or native UI is launched for these tests.

## Criteria written before source changes

The original private criteria preceded test authorship; I1 was written before
the corrected repeat. All data, support state, receipts, locks and child pipes
belong to synthetic fixtures. Preserve HOME and calibrate provider tripwires.

- Direct `AcquireAt`: witness original full A/B tuples on one exact directory
  and task. Release A, require exact B retained, repeat A release without a
  change, and prove a newer acquisition survives that old release. Explicitly
  drain every owned acquisition and retain the permanent lock sentinel.
- Actual turns: witness watched A/B children really started, streamed their
  markers and remain held. Finish only A and await its deferred release;
  require B still pending with its own pipe untouched and holder retained.
- Unattended C must return typed project `ErrBusy`, limit 1, with exact B
  metadata and no actual child-start hook. Unexpected C start is recorded
  nonfatally while B stays held, followed by complete C/B drain before failure
  reporting. After B drains, unattended D must actually start, finish with its
  marker/mode and drain its own holder.
- A same-provider/default-account case prevents matching only Task from
  appearing sufficient. Distinct-directory, actual tripwire and explicit cap
  opposites must pass. These do not certify named-account resolution.
- Missing identity/sentinel, missing starts, cancellation, timeouts, unknown
  markers, fallback locking or incomplete cleanup invalidate the instrument;
  they are not a retirement finding.

An additional criterion, written before its test authorship and production
changes, races multiple callers of only A's release behind a shared barrier.
After every caller returns, exact B and a newer acquisition must survive old
A calls; all owned entries must drain and the sentinel remain. Run the race
detector on original source before changing the unsynchronized release flag.
This adds a once-only control without altering the frozen direct/runtime
controls or their original-source findings.

The original-source race run also detected an actual read/write race in the
release flag, alongside deletion of B. After the bounded implementation,
the same frozen tests pass: focused normal controls in 35.870 seconds and
broader lock/admission race controls in 38.428 seconds, including the prior
Mission 670 boundaries. Source and three independent full-file reviews
support the mechanism; full-tree and platform acceptance remain separate
gates, recorded below only once completed.

Only after authentic original-source RED may production retirement change.
Repeat the same tests GREEN, independently review exact source/tests, then run
race controls, full Go/e2e, vet and platform builds. Use normal mandatory
commit gates and immediate workbench land with the installer dry-run only.
Record original negatives and the accepted source SHA separately from any
future deployment.

## Proposed bounded mechanism

Capture the admitted existing holder tuple in its release closure. Under the
existing serialized file lock, retire only the first complete matching entry:
PID, key, project, task, process-start identity and equal start instant.
Use `time.Equal` rather than representation-sensitive `time.Time ==` after
JSON transport. A once-only release must not retire siblings or replacement
acquisitions. Preserve every other holder's fields/order and the last-holder
unlink behavior; never remove the permanent `.lck` sentinel.

Do not add a nonce field: an older typed JSON writer would drop it. Preserve
the existing ledger schema, watched sharing, authored/global caps, exact
directory keys, PID/process-start/age pruning, oldest-holder Busy metadata and
caller APIs. An old cleanup test assumes collective retirement despite real
same-process web callers; change only its explanatory assertion/owned cleanup
after the defect is convicted. Do not change web routes, retries, agentproxy,
Task classification, account selection or provider lifecycle code.

## Source acceptance evidence

The production source freeze is `176d32a3`; original source was `2affd2ef`.
The three regression files remained byte-identical from their original-source
runs through corrected acceptance: direct `19e74bb4`, held-child `e4fead70`
and concurrent release `c850da43`. Original I1 runtime controls and the actual
race report remain retained privately; neither is replaced by a green run.

The uncached full Go suite passed all 133 tested packages, including end-to-end
tests in 65.989 seconds. Full-tree vet and build passed. The CLI also compiled
for Darwin arm64 and Linux amd64 with CGO disabled; Linux execution was not
tested. Three independent full-file source reviews found no blocker. Normal
commit gates and source landing are still required separately from these
checks. No native UI, installed runtime, real provider or HTTP integration
certification is claimed.

## Confidence and limits

Primitive holder loss and premature synthetic unattended admission are
proven by the corrected original-source controls and healthy opposites.
Source reach through web callers is not an HTTP integration test.

Existing tuples are not cryptographic lease IDs. Identical or tampered tuples
are indistinguishable; first-match removal avoids deleting all duplicates but
does not authenticate which duplicate was retired. No collision is observed
and no speculative timestamp redesign is in scope. An older running release
implementation still removes same-PID/directory siblings: schema preservation
does not certify mixed-runtime semantics. Drain/restart coordination is a
separate deployment decision. Existing best-effort persistence/flock fallback
and staleness pruning remain unchanged, not newly certified security limits.

The original same-key serialization test used default watched tasks while
claiming a cap of one. Its corrected setup explicitly authors that cap and
passed on original source before the production change. This is a test
instrument correction, not permission to restore the removed watched-chat
ceiling or evidence for an unattended turn that the fixture never launches.
