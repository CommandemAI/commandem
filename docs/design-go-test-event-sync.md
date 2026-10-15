---
mission_id: m-1203ac38
---

# Synchronize two Go tests with the behavior they assert

## Criteria, before treatment

The scope matrix must traverse the real protected Unix socket, credential and
attach frame, reject all seven well-formed mismatched scopes with `ErrScope`,
and leave callback count and generation zero. A matching scope must activate;
missing identity evidence must still refuse with `ErrAuth`. Keep separate real
kernel/process-identity tests. No authorization deadline or policy changes.

The scheduler repeat test must observe both initial and ticker-driven lister
calls before canceling, join the run, and retain its count, startup/shutdown and
nil-error assertions. Keep its real check and original finite join watchdog.
A suppressed repeat must fail. No deadline widening.

## Trigger and evidence

A full run on 8ac3fffc reported `TestWrongScopeDoesNotActivateSession/home`:
`protocol code "auth", want "scope"`, and
`TestSchedulerRun_TicksRepeatedlyUntilCancelled`: one lister call instead of
at least two. The coordinator reported load around 35 on 16 cores and passing
reruns. Load is context, not an independently identified cause. The nearby
`P: ok in 182ms` log uses the default logger, whereas the repeat test captures
its log; that line is not attributed to the target test.

Before changes, both exact tests passed 40 repetitions at GOMAXPROCS=1.
Private overlays then delivered two distinct semantic negatives:

- Real Scheduler.Run, virtual initial-lister delay 200ms versus the old 150ms
  cancellation: one call, assertion FAIL. The healthy zero-delay opposite
  passed. This fake-time calibration disables due checks to avoid real
  subprocesses inside synctest; it proves repeat-loop timing, not OS latency.
- Real socket Dial, client process-lookup callback entered with the expected
  PID and a finite context, then returned unknown after its actual deadline:
  `ErrAuth`, defeating the original `ErrScope` oracle. Entry and callback exit
  were witnessed. This recreates an admissible earlier failure layer, without
  proving which identity callback was late in the historical run.

## Mechanism and proposed repair

Scheduler.Run completes its initial tick before constructing the ticker. An
elapsed 150ms does not imply a repeat occurred. Cancel from the second actual
lister invocation instead. Production scheduling remains unchanged.

Dial authenticates the proxy before transmitting the attach frame. The scope
matrix conflates that prerequisite with scope rejection by repeatedly asking
real ps for process birth. Give only this matrix a modeled proxy birth and
use the existing client lookup seam, retaining actual kernel peer PID/UID,
protected socket/credential IO and the server scope comparison. Existing
fixture callers retain real process-birth lookup. Positive attachment and a
bounded uncertain-identity negative distinguish scope delivery from failure
before attach. Production identity behavior remains unchanged.

## Validation and confidence

The final scheduler test cancels on lister invocation two, retains its real
`true` subprocess, and keeps the original five-second acceptance watchdog.
A separate three-second teardown bound cancels and joins Run before temporary
directories are removed, including on an accepting-watchdog failure. That bound
does not grant a missing repeat extra time to pass.

Private current-source controls (all compiled; failures below are expected
assertion failures, not compiler errors):

| Control | Original observer | Final observer |
| --- | --- | --- |
| Virtual initial-lister delay 0ms | PASS | PASS |
| Virtual initial-lister delay 200ms | FAIL: one call | PASS: actual repeat before cancel |
| Default client identity reaches its finite deadline | FAIL: auth vs scope | All seven scope fields PASS via explicit lookup |
| Server scope comparison suppressed | Not needed | All seven scope fields FAIL |
| Repeated tick suppressed | Not needed | FAIL at unchanged five-second watchdog; teardown joins |
| Shutdown log suppressed | Not needed | FAIL: missing shutdown log |

An unavailable default process-birth dependency no longer affects the scope
matrix. The unchanged default-kernel fixture still refuses at its birth-setup
step under that artificial dependency failure; this is not a claim it reached
kernel peer verification. Without perturbation the real default-kernel test
passes. New scope-fixture controls also prove matching-scope activation/sync
with exactly one generation and typed `ErrAuth`/zero activation when a witnessed
client identity lookup returns unknown after its finite context ends. This is
not a measurement of enforcement of the specific one-second cap.

Final unmodified source: both named tests passed 100 repetitions at
GOMAXPROCS=1 (900 test nodes including parent/subtests). Both affected packages
passed three normal repetitions (426 nodes) and two race repetitions (284 nodes),
zero failures/skips; focused vet passed. Independent read-only source reviews
were CLEAR after the teardown correction. The private receipt set is named
`codex-go-test-event-sync-20261015`.

No production files, authentication deadlines, or scheduler cadence changed.
Integration/full-suite validation is coordinator-owned and pending. No provider,
desktop, paid, native-build or live-app action is part of this unit. Historical
failure stage is known; its exact OS scheduling cause remains unobserved.
