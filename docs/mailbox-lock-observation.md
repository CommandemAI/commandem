# Mailbox lock timing: instrument before contention changes

Mission: `m-9ed06925`, task `t-f346ba34`.

## Trigger and evidence

Repeated named-mailbox busy reports persisted after bounded acquisition retries.
The responsible holder and actual wait/hold distribution have not been measured.
Source inspection shows that deferred release retains its lock while consulting
usage state and taking nested named-mailbox locks. This is a measurement target,
not proof that it caused a reported failure.

An unchanged-source private-storage sample successfully bound a synthetic name,
staged a note, and read back its exact payload in both arms. Trace disabled passed;
trace enabled failed specifically with `MAILBOX_LOCK_OBSERVATION_MISSING`.
Compilation, child storage, and process-group closure were valid. Evidence lives
under orchestration `evidence/codex-mailbox-lock-timing-20261029/baseline-r1`.

## Proposed observation contract

The CLI diagnostic is explicitly opt-in through
`COMMANDEM_TRACE_MAILBOX_LOCKS=1`. Other values leave the existing lock path
unobserved. It produces content-free JSON lines prefixed
`commandem-mailbox-lock: ` on stderr, capped at 256 attempted records per process.
No note, recipient name, project, session, account, path, or raw error is emitted.
The PID identifies only the observing process; a contender cannot identify a
foreign holder from its own wait measurement.

Schema 1 records the producer, self PID, closed store and operation categories,
acquisition attempts, wait and hold nanoseconds, closed acquisition/release
outcomes, and UTC observation/acquisition/release timestamps. An unacquired hold
and its acquisition/release timestamps are absent. CLI budget exhaustion is
`timed_out`; the proposed native single-attempt observer reports `busy`.

Wait begins immediately before the first flock attempt. Hold starts after a
successful flock return and ends after successful unlock return. A failed unlock
reports only a lower bound ending immediately before that attempt; close is still
attempted, and a successful close must not be confused with proven unlock timing.
These observations describe lock acquisition and release, not successful note
publication or provider execution.

Known internal nested helpers share one bounded per-operation collector.
Encoding and stderr output follow their release defers. On saturation the buffer
retains the latest completion, and flushes reverse completion order so the outer
lock measurement is considered before inner measurements. Earlier observations
may be omitted; the process cap may already be exhausted. A supplied reader that
reenters an unrelated public operation is outside this internal collector scope.
The deployed usage reader is read-only; arbitrary callback reentrancy is not a
claimed guarantee.

Opt-in output is synchronous and best-effort: it can delay the caller after the
operation releases its locks. Output failures do not change the operation result.
This is a diagnostic, not an exhaustive journal or automatic contention repair.


## Private scope-attribution sample

A two-arm sample used the actual deferred-release body and real flock in a
private synthetic store. In the sequential opposite, the second release took
one attempt with 2,375 ns of wait. In the contended arm, the holder's fake usage
reader remained blocked until the contender witnessed an actual failed flock;
only then did a 150 ms timer begin. The holder measurement was 182,399,375 ns
and contender wait was 226,355,875 ns across seven attempts (six failed probes).
Both operations joined, staged exactly one named note, cleared the deferred
body, and a repeat release left persisted record bytes unchanged.

This validates that a deliberately delayed usage reader within this lock scope
can be distinguished from acquisition wait. It neither identifies the owner
incident's holder nor establishes a production latency distribution. The sample
uses the landed jitter policy without changing its budget. Evidence is in
orchestration `evidence/codex-mailbox-lock-timing-20261029/private-contention-run-r1`.

## Qualification and limits

The original Go candidate at `27e344755` passed 14 focused checks: both baseline arms, opposed timing
controls, timeout, failed-unlock lower bound, real descriptor release, sink
failure, schema/privacy, emission cap, actual nested release, sink-time exclusion,
and saturated outer-observation retention. The complete announce package passed
126 test IDs in both normal and race runs before rebasing, with identical outcomes and one
expected subprocess-helper skip. Package vet passed. Independent review checked
source, raw results and unchanged pins. These validate the Go instrument, not
the cause of real contention.

At the initial Go-only checkpoint, an equivalent native draft remained unapplied
and uncompiled. The dated checkpoint below supersedes only that status. No owner
mailbox was sampled. Main subsequently landed `64a0ece1b` with a five-second default/env-configured
budget, forty-millisecond jitter base, richer busy errors and explicit-key
idempotency. This instrument preserves those decisions. A mechanically merged
trace loop was first seen RED: it slept forty milliseconds twice while the
ordinary engine received seven and thirteen milliseconds, with both making
three attempts. Tracing now consumes the same `namedPollForLock` engine and
jitter supplier; endpoint capture adds no polling clock reads. Post-rebase normal and race validation passed the same 137 test IDs with one
expected subprocess-helper skip, and vet passed. This is separate from the
original 126-test result. Native one-shot policy,
lock order, receipts and delivery rules are not changed by this instrument. No reliability improvement is claimed without actual
contention measurements and a separately convicted fix.

### Real stderr failure boundary

A separate same-binary control used a private store and a pipe whose reader was
closed before child startup. Trace disabled returned normally after persisting
the exact binding. Trace enabled persisted that same binding but terminated
with SIGPIPE13 before returning from SetName. Ignoring generic writer errors
had not covered `os.File.Write`'s special fd2 EPIPE handling; this negative result
is retained under `broken-stderr-baseline-r1`.

On Darwin and Linux the optional production sink uses one raw descriptor write,
without changing process-global signal handling. Write errors remain
best-effort diagnostic loss after all locks release. Other platforms drop these
diagnostic lines; named stores there already lack the required nofollow and
owner checks. The unchanged Darwin closed-pipe control now returns normally in both trace
arms with exact persisted bindings, and enabled/disabled healthy-output controls
pass. Final announce normal/race maps match at 143 PASS with two subprocess-helper
skips; vet and Linux cross-compilation pass. No Linux runtime test was run.

### Current component checkpoint (2026-10-30)

Combined source `fd90e5bb` includes the qualified native instrument and the
separately delivered stale-fixture repair. Its unfiltered run completed 5,367
methods: 5,231 PASS, 134 explicit SKIP and two failed methods. All 65 required
methods passed, including all nine repaired tests. A separate genuine
Swift-building discriminator passed once. The full run remains failed.

The coordinator accepted only this mailbox component with two exact residuals.
The coordinator-convicted DocMemo product regression removed the memoized
Campaigns document in `2cb`; its four-site expectation must not be lowered to
mask that removal. The injected-canary-exposure failure is also retained.
Neither residual is fixed or waived. Current Release evidence is recorded in the
[native checkpoint](mailbox-native-lock-observation.md#current-component-checkpoint-2026-10-30).
No owner mailbox was sampled, historical-holder attribution remains unknown,
and no reliability improvement or installed delivery is claimed here.
