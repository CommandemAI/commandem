---
mission_id: m-9a41596e
---
# Recover the archived Claude tier switch

## Trigger and source evidence

The coordinator requested current-main review of `claude-tierswap`, stable
task `t-653a6687`. Its two patches and separate dirty Swift diff were
reconstructed without changing the originals. Main `81d4eb30` has no
`chat_setmodel.go`, no negotiated `set_model` action and no Swift live-switch
waiters. `finishTierDecision` still compares model and optional effort as
exact strings, then restarts the provider. This is genuine missing work,
not an archive whose filename merely changed.

Retain the feature, adapted to current source. The archived `chat.go` cannot
be restored wholesale: newer code owns final authentication notifications,
reconnect retry/fallback and sender lifetime. Likewise, `CommandemChat.stop`
now invalidates lane-ledger bindings. The port preserves those paths and adds
only the switching hooks. Old roadmap patches are not replayed.

## Mechanism and change

A Claude-only capability permits a between-turn `set_model` control. The
proxy emits a provider control request, waits for its own correlated reply,
and reports `model_set` or `model_set_failed` with the client's identity.
Only a successful reply changes the model retained for reconnect. A running
turn, armed model-bound tier hook, reconnecting process, malformed model or
second outstanding switch refuses the request. Pending state is bounded to
one switch and the client identity to 128 bytes. Process termination and
write failure resolve outstanding requests as failures.

The desktop requires an explicit capability from a Claude proxy. Older
proxies and other providers retain restart behavior. It waits up to eight
seconds for confirmation before the existing restart fallback. Stops resolve
all waiters. Generation checks keep a replaced pane from sending to its old
session. A role binding without an effort does not erase the pane's effort;
actual effort or provider changes still restart. No live effort switching is
introduced.

## Receiving control and limits

The unchanged-source baseline uses the real `Chat` proxy with a finite owned
shell stand-in and event-stream witnesses. Existing `interrupt` capability is
the healthy opposite. It fails specifically because `hello` lacks
`set_model`; cleanup joins the proxy and reader. The matching control requires
the control request, exact acknowledgment identity, subsequent user input and
one process. Unit controls cover foreign/duplicate replies, rejection,
armed hooks, in-flight refusal, one pending switch, exit invalidation and a
late reply. The old polling/background fake was replaced by the bounded
receiving control, rather than reused as current qualification.

Focused Go race and native routing/capability checks are required before
READY. Their exact receipts and source manifests live in
`orchestration/evidence/codex-archive-recovery-20261020/`. Original failures are
retained. A new candidate is source-only until coordinator integration.

The archive describes an October 13 live probe against a historical Claude
CLI. This recovery does not re-run it, spend tokens, or certify today's
vendor implementation. Fake confirmation proves local protocol handling,
not vendor billing or model quality. Unsupported vendors/refusals/timeouts
retain restart fallback. Full native merge acceptance and distribution are
coordinator responsibilities; no install or restart accompanies READY.

## Qualification results

The real proxy baseline failed its intended missing-capability assertion
(natural exit 1, 6.776 seconds); matching receiving/unit checks passed.
Affected fake-only Go race checks passed all 82 test nodes, zero skips,
in 17.918 seconds. Scoped vet and CLI build passed. Initial native checks
passed 38 methods. A subsequent control found that the archived equivalence
collapsed different explicit versions: two intended assertions failed in
one of seven methods (natural exit 1, 31.800 seconds). Restricting equivalence
to exact IDs or a known family alias repaired the same control. Final native
selection passed 39 methods, zero failures or unexpected failures, in
72.329 seconds. All owned groups were absent, no signals were sent and
source pins stayed exact. Existing compiler/dependency warnings remain;
this is not a zero-warning or unfiltered native-suite claim.

Normal commit hooks and the exact READY head are recorded separately in the
same evidence root. No product integration or live provider acceptance is
implied by the source review task being complete.
