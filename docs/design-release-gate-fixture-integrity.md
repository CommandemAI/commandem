---
mission_id: m-e0dd02d8
---

# Release gate fixture integrity and unresolved timing evidence

Trigger: Mission 640 public-build verification exposed negative gate results.
The initial native run executed 1,928 tests, skipped 32 and reported four
failures: Log throughput, two Matrix delivery cases, and a thinking case.
The Go suite failed two CapBroker decision test groups; its e2e suite passed.
Neither initial gate is described as green.

## Convicted fixture defects

Matrix's fake CLI opened `delivery.json` before `cat` completed, while tests
used file existence as permission to decode. Publish completed fixture JSON
by same-directory rename instead; apply the same rule to the request file
the test reads. This changes the fixture completion signal, not delivery,
privacy or chat lifecycle code. The original CancellationError attribution
does not prove its source: teardown cancels a swallowed sleeping fallback.

The thinking fixture sent literal `(provider)`, so it never proved its
claimed provider coverage. Interpolate the provider, assert the actual
thinking provider, wait for observed thinking with a bounded backstop rather
than a fixed 120 ms sleep, and stop each fixture. Provider-specific byte-exact
assertions remain intact. The revised combined focused gate passes 38 tests.

## Unknown causes remain unknown

The original Log run accumulated 3,323 lines rather than the asserted minimum
3,900. Its focused rerun passed without a Log source change. That does not
establish the original cause or certify throughput under load.

CapBroker's test acknowledgment budget is one second; the production decision
client allows 90 seconds. Five focused repetitions still reported timeouts.
Five standalone process-table commands took 310–630 ms; a single traced test
run passed in 827 ms, with observed handler process-table stages of 63–199 ms
and post-wait scheduling delay at most 0.093 ms. That successful trace cannot
explain a failed request. No authorization behavior or deadline is relaxed.

Preserve these observations. Before a production timing fix, capture a failed
request's accept/peer/snapshot/decode/ack durations, without request content,
process tables, nonces, tokens or account identifiers. Reader throughput needs
equivalent bounded progress evidence, not an assumption that load is causal.

Full native and Go gates, private fixtures and fresh public-build checks remain
separate evidence. No source publication, installed binary replacement,
provider use, research execution or model-account change follows from a pass.

## Subsequent result, without rewriting the negatives

The corrected 38-test native subset and both mandatory full native commit
gates pass. Integrated Go/e2e at `fd8f0422` also passes, including CapBroker
(10.781 s) and e2e (45.976 s). No CapBroker deadline, authorization or Log source
was changed. These passes certify those runs; they do not explain the earlier
timeouts or establish a throughput floor. Content-free failed-stage
instrumentation remains the next slice of this Mission.

## Opt-in progress instrument (2026-10-03)

The broker now offers `NewWithDiagnostics` and an in-memory
`RequestDiagnostics()` snapshot; normal `New` stays disabled. Admission is
recorded before scheduling the handler. At most the latest 32 records are
retained, with explicit eviction counts (including evicted active requests).
Stages are accepted, peer, snapshot, decode, action and nested write; fixed
numeric counters, monotonic durations and coarse IO classes are the entire
wire contract. No request, argv, PID, project/Profile/run identity, socket
path, process table, nonce, token, raw error or payload is stored or exported.
There is no diagnostic file or telemetry sink.

The active-stage duration is sampled even when a call is blocked, so a failed
one-second acknowledgment can name the current phase rather than missing it.
`schedule_us` includes initial socket-deadline setup; it is not pure scheduler
latency. Action duration includes nested writes. Write duration/call count are
separate, and the enclosing action is restored after each write, including a
failed write. `finished` means handler processing ended, not socket close or
child teardown. The observer forwards encoder bytes, counts and errors exactly;
no broker deadline, peer/snapshot/decode order or authorization is changed.

The Log reader separately offers default-disabled `LogReaderProgress` counters
for chunks/bytes/parsed/delivered lines, fixed stages, elapsed time and stop
state. Each start owns a distinct generation and collector, so late old-reader
activity cannot mutate the new collector. Counts use a small nonisolated lock;
delivery is counted inside the existing actor hop, with no added publishing,
actor hops or delivery queues. This does not fix existing reader lifecycle or
throughput behavior. The line-cap failure reports its content-free snapshot.

Controlled negative tests hold decode and the actual decision ceremony past
a client timeout, prove zero authorization bypass, and inspect the active
stage. Writer failure, post-write action restoration, 32-entry eviction,
copied snapshots, concurrent reads and secret-bearing error exclusion are
tested. Eleven Log tests exercise real output, default-off behavior and
distinct completed restart generations. The initial review rejected the draft
because completed writes looked active and an EOF test could silently time
out; both defects were corrected with discriminating assertions before land.

These instruments identify future stalled phases, not the historical cause.
The Go and Swift snapshots belong to separate processes and are not correlated
by this slice. An actual recurring field failure must still be captured before
a production timing fix or a load/throughput claim. No local inference,
experiment mutation, runtime install or new persistent diagnostic transport
is authorized by these checks.

## Test-process failure-capture certification (2026-10-06)

Trigger: the remaining actual-failure task needs evidence retained by ordinary
Go release gates, not only an inspectable collector. Source review finds the
shared decision helper reports progress only for acknowledgement decoding;
dial/encode failures and later decision invariants omit it. Three other real
decision fixtures still construct a default-disabled collector.

An unchanged ten-repetition sample of the two original failing decision groups
passed on `d009af82` in 2.266 seconds with the one-second client deadline intact.
All selected cases executed, no skips or failures occurred, source pins matched,
and the owned process group exited naturally. This is failure not reproduced,
not an explanation for historical timeouts or completion of the actual-failure
task. Original negative logs remain separate.

The bounded change is test-only: enable the existing collector for the five
fixtures that use the shared decision helper. Emit a fixed-phase JSON progress
record immediately at dial, request-write or acknowledgement-read failure,
before closing the client, plus a supplemental failure-only fixture snapshot
for subsequent invariants. Healthy tests emit no failure record. Snapshots do
not claim socket/child cleanup, causal attribution, or admission absence when
diagnostics are disabled. Production construction, authorization, stages,
deadlines, requests and existing assertions are unchanged.

Criteria before certification: use the actual compiled test process and real
broker socket for controlled failed acknowledgement and healthy-opposite
cases. Require nonzero failed-child exit with one selected child case and
parseable enabled active-action evidence at the acknowledgement boundary;
healthy opposite exits zero and emits no failure record. Missing-socket dial,
a closed `net.Pipe` through the same test encoder, and a deliberately failed
post-decision invariant exercise their distinct capture paths. The closed-wire
case certifies encoding-failure reporting, not broker admission. Exported JSON
must exclude synthetic request/nonce/
token/path/error canaries and accept only a closed phase vocabulary. Bound and
join child work; a selector miss, timeout, wrong failure or missing evidence is
invalid, not a successful negative. Normal and race controls, independent
review, full Go/vet/build and normal hooks gate acceptance. Controlled failures
certify capture plumbing only. An actual recurring failure remains required
before any timing fix or broad Mission completion.

Acceptance: source `7d22ee0b` landed with normal hooks and immediate workbench
integration, preserving concurrent website and roadmap work. Final normal and
race selections each passed 28 cases with no failures or skips. Four genuinely
failed child processes retained their distinct evidence, while the healthy
child exited zero with no failure record. Independent review found that child
race failures could masquerade as the expected exit code; an explicit runtime
diagnostic rejection and discriminating parser controls closed that gap before
the final runs. Initial evidence was retained rather than overwritten.

Full uncached Go passed 6,564 cases and explicitly skipped 20; 133 packages
passed and six had no tests (160.903 seconds, e2e 60.906 seconds). Vet, build
and Linux-amd64 compilation passed. This is compile-only Linux evidence, not
Linux runtime or minimum-toolchain certification. Source commit and land
groups ended empty; the commit runner reaped a lingering owned background
child, so natural completion of that child is not claimed. A pre-commit
summary-parser mistake and dirty fast-forward refusal were retained; normal
commit then workbench rebase preserved all unrelated records without stash or
overwrite. Only bounded capture certification closes. No actual recurring
timeout was reproduced; the original failed-stage task and Mission stay open.
