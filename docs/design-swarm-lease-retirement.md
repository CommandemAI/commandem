---
mission_id: m-336ad850
---

# Mission 671: Swarm per-turn lease retirement

## Trigger and evidence

Watched turns may share a working directory, and concurrent web requests call
`ChatViaAgent` in the same server process. The current `AcquireAt` release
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
streamed markers before the verdict. No complete runtime admission inference
is claimed until the corrected original-source repeat passes its instrument
and healthy controls.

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

## Confidence and limits

Primitive holder loss is proven by a discriminating original-source test.
Runtime overlap still requires the corrected held-child probe; source reach
through web callers is not an HTTP integration test.

Existing tuples are not cryptographic lease IDs. Identical or tampered tuples
are indistinguishable; first-match removal avoids deleting all duplicates but
does not authenticate which duplicate was retired. No collision is observed
and no speculative timestamp redesign is in scope. An older running release
implementation still removes same-PID/directory siblings: schema preservation
does not certify mixed-runtime semantics. Drain/restart coordination is a
separate deployment decision. Existing best-effort persistence/flock fallback
and staleness pruning remain unchanged, not newly certified security limits.

The old same-key serialization test uses default watched tasks while claiming
an authored cap of one. Its setup is not evidence for unattended admission;
if included as a cap control it must explicitly configure that cap. This is a
test-instrument distinction, not permission to restore the removed watched
chat ceiling.
