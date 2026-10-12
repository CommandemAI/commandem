---
status: draft
mission_id: m-b4e341f6
---

# Bounded external-agent stdio transport qualification

## Trigger, evidence and mechanism

Mission 753 requires shared transport qualification before new engines can
advertise support. Accepted main `6ca9268a` contains the exact-scope
`agentcapabilities` contract, but no shared subprocess client. Source inspection
found Gemini's newline JSON-RPC reader, request correlation and process cleanup
inside its provider adapter. Authentication, Google-only egress, workspace
sandbox, permission mapping and session/cancellation methods are all owned by
Gemini policy. Existing `internal/mcp` is an MCP server with method dispatch and
MCP protocol negotiation, rather than a subprocess client/correlation seam.
Neither is changed or imported by this new package.

The new `internal/agenttransport` package isolates only bounded UTF-8 newline
framing, envelope validation, request/response correlation and direct-child
resource ownership. Opaque methods and payloads remain the caller's. There is
no runtime integration, vendor discovery, state access, credential lookup,
capability declaration, policy grant, active steering or provider cancellation
mapping. The two independently implemented fake wire peers below qualify only
these mechanics. Tasks `t-fb73f1f3`, `t-79422491` and `t-7575f3e8` retain their
broader scope; this is a partial transport foundation, not a provider matrix.

## Criteria written before controls

All fixture inputs are synthetic. The fixture sources and executables, command
cwd/env, request/response logs and restored transport source must have SHA256
pins before an evidence claim. Private logs must contain actual peer-side
received/sent envelopes, never credentials or personal content. Test labels
identify the case and synthetic fixture revision.

| Criterion | Healthy treatment | Discriminating control |
| --- | --- | --- |
| T1 Framing | Both exact fake peers receive one newline-delimited UTF-8 envelope and send valid bounded envelopes | Invalid UTF-8 or unpaired Unicode escapes, malformed/duplicate envelope keys, empty/unterminated/oversized frames and ambiguous result/error refuse; compiled byte-UTF8 and escape-validation omissions must make the same refusal assertions RED |
| T2 Correlation | Concurrent requests receive their own out-of-order result; string and integer peer IDs round trip without float conversion | Unknown ID cannot complete a pending call; a compiled correlation-guard omission must make the same assertion RED; duplicate/late responses cannot complete a caller twice |
| T3 Bidirectional/error | Peer notification/request reaches the bounded Incoming queue; caller's exact result/error reply reaches the peer | Second reply attempt, duplicate active peer ID, invalid ID/payload and exhausted pending/incoming/write limits refuse; remote RPC error remains an error, not successful empty output |
| T4 Child ownership | Parent cancellation and explicit close unblock reads/writes, close pipes and reap the exact direct child, publishing terminal once | Exact fixture child exits nonzero before responding; a compiled child-failure omission must make the failure assertion RED; copying stderr writers and external Cmd.Cancel ownership refuse before launch; no descendant or sandbox claim is inferred |
| T5 Local cancellation | A canceled Call returns its own context error and removes its waiter; another call still completes | Peer log proves the canceled request was received and later response was sent; local waiter cancellation cannot claim the remote operation stopped |
| T6 Scope honesty | Two distinct pinned fixture implementations exercise the same kernel with actual request/response logs | No vendor executable, inherited vendor PATH, paid call, installed state, adapter/catalog change or capability promotion is used |

If an omission control fails to compile, misses its named assertion, or fails
for an unrelated reason, it is INVALID rather than qualifying RED. Restore the
source byte-exact before each next control. Stop on failed treatment criteria;
retain failed and invalid runs. This bounded local conformance suite is not a
research batch or paid live sample. No scale-up is part of this unit.

### Additional T4 cancellation-cause discriminator (before execution)

Independent source review identified a schedule hypothesis in `send`: after
parent cancellation publishes the terminal cause and closes the pipe, both the
write acknowledgment and stopping channel can be ready. Selecting the raw
write-error acknowledgment could hide the already-published cancellation cause.
This is not yet a reproduced defect. Run the unchanged
`TestTwoFixturesParentCancellationClosesBlockedWriter` up to 50 times, retaining
all failures. Its existing assertions must keep `context.Canceled` for both
blocked waiters and the terminal, and must close/reap each exact direct child.
A raw closed-pipe error is a qualifying counterexample, not a reason to weaken
the assertion. If reproduced, a minimal cause-preserving repair must restore
this same control and the full normal/race suite; no provider cancellation or
delivery guarantee follows from that local result.

### T4 cancellation-cause schedule control, preregistered before execution

Read-only review identified a schedule to discriminate, not a reproduced pipe
defect: `send` can select an acknowledged write error while a cancellation cause
and the stopping channel are already published. Before any execution,
`TestSendAcknowledgementPreservesPublishedCancellationCause` will construct 64
identical synthetic setups using the real `send` and its actual queued
`writeJob`. A caller-context barrier pauses select operand evaluation until the
test has published `context.Canceled`, closed stopping and queued `os.ErrClosed`
on that job's acknowledgement channel. Channels prove both arms ready before
release; there are no scheduling sleeps, child launches, pipes or provider calls.
One 10-second bound covers all attempts, with a bounded one-second send-goroutine
closure check on each setup.

Treatment passes only when all 64 completed, readiness-proven attempts retain
`context.Canceled`. Any returned synthetic `os.ErrClosed` is the intended RED
assertion. Compile failures, missing readiness, timeout, other errors or failure
to close a send goroutine are INVALID, not qualifying RED. Go randomizes the
two ready select arms: readiness is controlled, branch selection is not. An
unchanged baseline with zero acknowledgement overrides is INCONCLUSIVE rather
than evidence that the hypothesis is false. This control certifies only the
synthetic selector schedule, not actual pipe-error delivery, child closure or
remote cancellation. The separate existing real-child blocked-writer control
retains its own evidence and verdict; neither substitutes for the other.

Actual result: 64 readiness-proven schedules completed; the unchanged source
returned the synthetic closed acknowledgement in 32 cases (one intended RED
assertion, no timeout or other error). The minimal failed-ack cause lookup then
retained cancellation in all 64 schedules. Both unchanged and repaired
real-child blocked-writer controls passed 50 repetitions across both peers.
Thus the selector defect is reproduced, while an actual-pipe manifestation is
not. Independent repair review cleared the existing-mutex lookup; successful
acknowledgements and the unordered successful-ack/stopping race are unchanged.

## API and bounded subset

`DecodeFrame` and `EncodeFrame` accept individual JSON-RPC 2.0 objects with
opaque payloads. The envelope distinguishes absent fields from explicit null
results, rejects duplicate envelope keys and enforces structured request
params. IDs support strings, null and decimal integers without float64 loss;
fractional/exponent IDs and batches are outside this deliberately bounded
subset, not alleged violations of all JSON-RPC implementations. Null IDs can
be decoded/replied to but cannot correlate the kernel's generated requests.
Unknown envelope extensions are tolerated and not interpreted. Nested payload
semantics remain policy-owned.

Root review identified a hypothesis to discriminate: encoding/json repairs
escaped lone surrogates, potentially collapsing distinct malformed IDs into
the same replacement character. The strict subset will require well-formed
surrogate pairs before any envelope-field decoding. A compiled omission must
fail the exact malformed-ID/method/message controls; a valid pair remains
accepted. This is a new-contract control, not an asserted shipped defect.
Peer RPC errors expose Message/Data as private response fields, while their
Error string contains only the numeric code. A synthetic message canary must
remain absent from implicit error formatting.

`Start(ctx, cmd, limits)` requires an absolute `Cmd.Path`, absolute selected
`Cmd.Dir`, and an unstarted command without preattached stdin/stdout or an
external `Cmd.Cancel`. Stderr must be nil or a caller-owned `*os.File`.
caller chooses the command, arguments, env, stderr, auth, sandbox and state
roots. A nil `Cmd.Env` retains Go's ordinary inheritance semantics: provider
policy must supply its reviewed env. The kernel never searches PATH or builds
a provider command. Fixtures always supply explicit minimal env.

Launch errors retain ordinary wrapped Go execution errors, including private
caller-selected executable/cwd paths in `os.PathError`. They are private caller
diagnostics; the kernel does not guarantee content-free formatting for every
transport or launch error. The code-only formatting guarantee applies only to
`RPCError.Error`. Any caller publishing launch diagnostics owns its redaction
policy. No raw peer Message/Data is implicitly added to those errors.

Root review identified an ownership hole to gate before claiming bounded
closure: arbitrary stderr writers make exec.Cmd own a copying goroutine;
Wait can then outlive the direct child because of blocked writer code or an
inherited pipe. The kernel refuses that arrangement before Start. It also
refuses external Cmd.Cancel callbacks, retaining one cancellation owner. A
refusal test with an exact fixture command and blocking-writer candidate
checks that Process remains nil. Caller-owned stderr files remain caller-owned.

`Call`, `Notify`, `Incoming` and `Respond` carry opaque method/payload data.
`Respond` uses an unforgeable-in-package request token and the original copied
peer ID, so caller mutation or an old request with a reused wire ID cannot
reply to a newer request. Response attempts are once-only. A failed response
send ends the connection; provider decisions and method names remain outside.

Frame bytes, pending outbound/inbound requests, incoming events and queued
writes have explicit caps and hard ceilings. Client request IDs are monotonic
strings. Their sequence bounds stale-response classification without an
ever-growing tombstone map: a completed/canceled generated ID cannot dispatch
a second result, while an unissued/foreign ID fails the connection. Issued IDs
include locally canceled/failed sends; their delivery is not inferred. Queues refuse
overflow rather than block the reader. Callers must drain Incoming.

Canceling a Call context removes only its local waiter. A send can race that
cancellation, and a peer may still execute it. There is no generic wire cancel
notification. Canceling the Start context or calling Close closes the owned
pipes and kills/reaps the direct child. `Done` closes after the read/write/wait
workers exit; `Err` is stable then. When the first terminal cause is stdout EOF
(`ErrDisconnected`), it combines that cause with an observed unsuccessful
child wait. Other first causes, including malformed frames and correlation
refusal, retain only that cause even if the child independently exits nonzero.
This unit does not certify multi-cause attribution for that race. Successful
RPC completion does not prove that the
child subsequently exits successfully. No descendant/process-tree, kernel
sandbox, remote operation cessation or active-steering guarantee is claimed.

## Official primary sources

Reviewed on 2026-10-12: [ACP v1 transports](https://agentclientprotocol.com/protocol/v1/transports)
specifies UTF-8 individual JSON-RPC envelopes, newline stdio framing and a
subprocess with separate stderr. [JSON-RPC 2.0](https://www.jsonrpc.org/specification)
defines identity correlation, structured params, result/error exclusivity and
notifications without response. These sources establish wire assumptions
only. No ACP initialization, permissions, session lifecycle or provider
policy is implemented or advertised by this kernel.

## Qualification status

Local protocol qualification completed on the source pins below: 112 checks
(17 top-level tests and 95 nested cases), zero failures/skips in both complete
normal and race runs. Actual elapsed times were 7.235 and 13.508 seconds. Two
independent pinned peer executables received the synthetic treatments and
retained private wire transcripts; owned gate groups were empty after terminal.
The four compiled guard omissions produced only the intended refusal failures:
UTF-8 2, surrogate escapes 8, foreign response identity 2 and EOF child-status
joining 2. Each guard was restored, with final byte-exact source pins verified.

The first execution preflight refused before compilation because foreign Swift
phases were active. Repeated new unrelated Swift phases then prevented a global
empty census. Before any micro-control launch the policy was narrowed to serial
offline Go checks with GOMAXPROCS=1, -p1 and nice19, refusing concurrent Go and
retaining all observed foreign Swift holders. No whole-machine quiet, causal
load effect, native UI action or provider call is claimed. The first UTF-8 and
surrogate runs retained intended failures but lacked per-run source maps in the
runner receipt; the clean pinned repetitions are the acceptance evidence.

All eight final Go inputs are pinned before/after the complete normal/race runs.
Full uncached CLI (388.283 seconds), complete e2e (243.707), repository vet
(132.326) and build (25.247) then passed serially on the same eight frozen Go
inputs. The first real CLI's Go test runtime was 229.474 seconds, while the
runner includes compilation/startup; e2e test runtime was 235.691. Every gate
was natural exit 0, with no timeout, source drift or remaining owned group.
These gates used one worker/lowest priority and recorded overlapping foreign
Swift phases; this is not whole-machine quiet certification. Normal commit
hooks and actual land are mandatory shipping gates, with their post-source
receipts retained in the private evidence root and project board. Broad Mission 753 is not
complete: no evidence-indexed vendor-version matrix, provider methods/policy
qualification or capability-to-operation admission integration is claimed.

Root owns the pending bounded acceptance task `t-7a551b4f` and its roadmap
changes. The original broader transport/provider tasks remain open. Root
read-only review cleared the present API and ownership boundary; that is not
runtime, fixture, race or shipping acceptance.

Independent complete-packet source review identified two limits that are
recorded rather than promoted to runtime-convicted bugs: wrapped launch errors
retain caller-selected paths, and the terminal child-error join is EOF-only.
The exact exit-42 criterion exercises that EOF path. A malformed-frame plus
independent natural-exit combination and content-free launch diagnostics need
their own criteria/controls before stronger claims. No code behavior changed
in response to these two source-only observations.

| Criterion | Actual verdict | Evidence and limits |
| --- | --- | --- |
| T1 | PASS | Compiled UTF-8 2/surrogate 8 RED; actual malformed peers and restored normal/race checks |
| T2 | PASS | Compiled foreign-ID 2 RED; received requests, reversed/duplicate results and restored correlation checks |
| T3 | PASS | Actual bidirectional IDs/replies/error transcripts; bounded queue/count refusals |
| T4 | PASS, direct child only | Compiled EOF join 2 RED; exact exit42, reaping and pipe/worker closure; synthetic cancellation32/64 RED then64/64 GREEN, actual blocked-child repetitions pass before and after |
| T5 | PASS, local waiter only | Peer receive and later-send after Call cancellation; waiter removed, subsequent request completes; no remote-stop claim |
| T6 | PASS, fake mechanics only | Two different source/executable pins, private exact cwd/minimal env/transcript receipts; no vendor/policy/runtime promotion |

The fixture journal distinguishes `send_attempt` (durably logged before a
write) from `send` (logged after a completed stdout write). Transport refusal
can terminate a malformed peer before its post-write log completes. An
attempt record alone is never delivery proof: the same test must also record
the peer's received treatment request and the actual transport refusal or
decoded response. Healthy tests await the peer's completed-send receipt.

## Initial source-only packet (retained before cancellation repair)

These hashes pin source and test inputs, not compiled executables or a run.
Each future fixture run must record its actual executable and transcript
digests. A changed input requires refreshed pins and review before acceptance.

| File | SHA256 |
| --- | --- |
| `internal/agenttransport/conn.go` | `086434fec5455703155bfc9cd7b950056dcefe57dc7ddf756d199d4a57b8d961` |
| `internal/agenttransport/frame.go` | `688ca2fb0c9ff99e4cac246c02a9b4b41126391bc0e8096cfefff924becca2d9` |
| `internal/agenttransport/conn_test.go` | `b109d55c721751eb6dcc48520f58a2312a8712819d348d27898a4890e49e1f25` |
| `internal/agenttransport/frame_test.go` | `6c141e7978331a4d5ac20cc5615a07f9ef05fe93be04217f619ee9366e510b2b` |
| `internal/agenttransport/fixture_test.go` | `d27f01a2c2f5098c79a18150ef32b0c93615409893c651fe9b475c2da2c984d4` |
| `internal/agenttransport/testdata/alpha/main.go` | `f44730045f82aaea3cb3bfb395fdc9543c046de7a60ff6ea846dcf54aca7fdea` |
| `internal/agenttransport/testdata/beta/main.go` | `c8583ae69155920075b9ac42963b0500bbdce9cc6c6ff5df48795d1829447775` |

## Final locally qualified packet

The six unchanged Go files retain the initial hashes above. Final `conn.go` is
`88be46f10579f9bcafcc57c69caddd4400e177f6d6c5bfb169f2b60baba46e65`;
new `cancellation_test.go` is
`78f2d3961c9cfb6213e9500cda64965cce654358484a15824e8aa387d9699931`.
Actual fake executable hashes for the qualified runs were alpha
`4be650d96c378212e935994bda090a9534205f8af6ed78e902534fb29d073fd3`
and beta `bb8d79414761e86dd68e5499501e640506c6f7c6ed93473e602a0ab3c4d2b4a7`.
Private raw logs, per-run source maps/exit/elapsed/group-closure receipts and
actual wire journals are retained under `commandem-753-execution.ZVhPQ9` in the
private temporary evidence root; these are local receipts, not published data.

The reviewer initially authored a three-argument `send` call instead of a
`Frame`; root caught and corrected it before any compiler invocation. No failed
run or qualifying RED is attributed to that source-preparation mistake.

### Retained orchestration correction

A first full-CLI preflight refused before launch on a concurrent Go process.
Root nevertheless posted a START note after the failed dependency; that note
was immediately corrected on the project board. No full-CLI child, test result
or acceptance arose from that refusal. The slash-only display census had
missed a process whose command was bare `go`; actual admission already used
basename matching and refused it. The caller now branches on the real terminal
and only reports START after the runner emits an actual owned PID. The eventual
first real full-CLI child was 59382; this process correction is separate from
the valid protocol controls above and does not authorize native work.
