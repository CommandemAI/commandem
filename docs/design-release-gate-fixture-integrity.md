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
