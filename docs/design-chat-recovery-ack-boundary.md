---
mission_id: m-60289f3a
---

# Recovery needs a durable application ACK boundary

The next recovery work starts from a reproduced protocol mismatch, rather than
from enabling the existing transport preference. Both open tasks remain open:
`t-5158b9d9` (live-turn adoption across restart) and `t-cd0c1c50` (Swift
detach/adoption and real forced-recovery qualification). The feature remains
default off. The original instrument/design unit (`d1b423419`) changed no
product transport, preference or checkpoint wiring. Its follow-up adds an
explicit Go checkpoint-consumer prerequisite; see
[the versioned protocol](chat-transport-checkpoint-v1.md) for its contract,
actual controls, retained failures and remaining application requirements.

## Trigger and actual evidence

Current `ChatTransportAdoption.attachProcess` always requests offset zero.
`CommandemChat.start` does the same for its initial attach. The CLI bridge
forwards ordinary event payloads, then immediately calls `Client.Ack` and emits
its `ready`/`offset` control. The kernel removes events through that ACK. Swift
only decodes the control's generation; its comment promises full replay into
an empty chat and deliberately ignores the offset. These contracts disagree
once any positive offset has been acknowledged.

`TestChatRecoveryAttachCursorCompatibilitySample` exercises the real Cobra
attach bridge, real socket/kernel, existing host and a private fake Claude SDK.
It does not start the installed App or contact a provider service. Each of its
two independent arms first observes the original turn's `ACTIVE` event followed
by an actual positive offset control. That control is written only after the
real server ACK returns. It then kills and joins the exact owned first bridge.

| Criterion | Actual result |
|---|---|
| Current Swift zero-offset argv bound to actual source | Both Swift source hashes recorded; actual B argv requests generation 1, offset 0. |
| Positive ACK before owner loss | Offset 4 observed after the original ACTIVE event in both arms. |
| Target failure distinguishes the mismatch | B exits 1 with the sole exact `event_gap` diagnostic and no attached handshake. No timeout or launch error is accepted. |
| Opposite can recover with complete prior state | A private complete byte-prefix/offset checkpoint is file- and directory-synced, reopened and checked; B uses its offset 4, attaches generation 2 and receives the original completion without duplicating ACTIVE. |
| Original turn survives independently of adoption | Each arm retains the same fake provider PID/birth/instance/turn, one spawn and one input, with no resume. Known replacement/resend/resume cheaters are rejected. |
| Owned lifecycle closes | Three direct children join per arm and the old provider birth is absent. The Go wrapper exits naturally with status zero and its original group is absent. Explicit child SIGKILL/SIGTERM treatments are not signal-free exits. |

The first run stopped before compilation because offline checksum settings
rejected automatic Go toolchain verification. It is retained as INVALID, with
no runtime verdict. The unchanged sample then ran once with the already cached
Go 1.27.2 executable and `GOTOOLCHAIN=local`, nice 15, two Go jobs and explicit
bounds: 36.615 seconds, two opposed subtests plus their parent passed, no failed
or skipped test. Test PASS qualifies this instrument; the zero-offset arm is
semantic RED for current Swift adoption.

Evidence: `O/evidence/codex-chat-recovery-20261029/PREREGISTRATION.md` and
`go-cursor-sample-r2/VERDICT.json` (`8aa4cc20`), with actual per-arm argv,
identities, prefix, stdout/stderr and terminal receipts. The source-bound
sample used `ChatTransportAdoption.swift` bytes `50373648` and
`CommandemChat.swift` bytes `04967a0c`. It does not establish actual App
relaunch, reducer restoration or production filesystem durability. The private
prefix opposite is not a production checkpoint format or a scalar-offset fix.

## What a complete repair must preserve

Do not accept an arbitrary gap, disable kernel pruning, retry from the latest
offset or infer durable receipt from a successful pipe write. Those changes
would hide missing application state. Kernel generation/owner checks, exact
command digests, gap refusal, bounded journals and explicit Stop stay intact.

The existing `ChatReconnectCheckpointFence` and physical store are useful
prerequisites. They already impose commit-before-ACK, exact previous-receipt
CAS, file/directory synchronization, binding checks, private-retention refusal
and reload-required outcomes after uncertain storage. Their snapshot is opaque
`Data`; they cannot certify that it contains the application's complete state.

There is currently no complete reducer snapshot to connect to that port.
`ChatMessage` is not Codable. `ChatTranscriptCache` is memory-only, capped at
120 bounded display rows, and excludes live reducer state. `handle(_:)` also
mutates streaming/thinking buffers, tool correlation, pending approvals/plans,
queued/held sends and session state; replaying raw events through it can trigger
external sends. Neither a messages array nor side-effectful raw replay supplies
a complete restored reducer/outbox.

## Additive Go durable-consumer prerequisite

The follow-up implements `checkpoint-v1` under `t-5158b9d9`, with its narrow
qualification tracked separately as `t-e9e061b6`. The original proposed scope
below explains the dependency; the linked protocol records the current source
and confidence. The explicit versioned mode leaves legacy attach and ordinary
stdio unchanged. A new consumer must positively negotiate this mode,
scope/epoch and limits. Older binaries or unknown versions fail visibly rather
than interpreting an ACK frame as a user prompt or silently downgrading.

In that mode each event carries its authenticated sequence and exact payload,
with an unambiguous bounded batch boundary. Sending the payload to stdout is
not ACK. The consumer applies the contiguous batch, commits complete state,
then explicitly acknowledges its committed offset through the same lease.
The bridge validates monotonicity and delivered bounds. At initial catch-up,
the application commit through the attach barrier precedes Synced/ACK and
admission of new commands. A slow consumer produces bounded backpressure.
Malformed, future, stale-generation or cross-epoch ACKs fail closed.

Commands also need an application-owned durable ordinal and exact payload
bytes. A persisted outbox intent precedes Submit; a returned admission receipt
is itself checkpointed. The bridge must not silently allocate a new ordinal
when recovering an uncertain command. Existing same-ordinal/same-digest
duplicate receipts can establish an already-admitted command without another
provider input; an evicted/conflicting receipt remains unknown and held.
An old-owner intent that was never admitted must not be dispatched automatically
on recovery. Automatic-intent recovery remains a separate owner decision.

Required Go scope: `chat_transport_attach.go`, its flag registration in
`chat_transport.go`, their unit tests and the real-process cursor fixture.
The consumer flag accompanies a scoped CLI reference entry, generated flag
row, actual man-JSON equality check, full chat-help golden and capability
controls required by `CLAUDE.md`.
No kernel weakening or provider-adapter change is included. Go-only controls
can prove legacy parity, no ACK before explicit commit receipt, batch/sequence
validation, backpressure, exact durable-ACK ingress, duplicate/conflict command
receipts, killed consumer before/after ACK, and original fake-provider identity.
They cannot prove Swift reducer completeness or App adoption.

## Later dependency: complete Swift reducer and outbox integration

This remains explicit work under `t-cd0c1c50`, requiring its own reviewed
implementation and native FIFO window. Introduce a versioned, bounded value
snapshot with a field-by-field ownership audit. It must include stable message
IDs and full retained transcript semantics; live streaming/thinking and tool
correlation; pending approvals/plans and their identities; session/provider/
account/privacy/tab binding; queued/held command dispositions; last applied
event sequence; and the exact command outbox ordinals, bytes and receipts.
Display caches, process handles, closures and timers are not recovery state.

Capture and restore that value on the main actor at a defined reducer boundary.
Rebuilding views must not replay side effects or manufacture prompts. Old
automatic scheduling remains paused; uncertain or unadmitted old commands stay
held for an explicit decision. Version/size/privacy mismatch refuses adoption
with an honest interrupted notice, never silent truncation or ACK.

Route transport-mode writes through a single durable outbox boundary while
keeping ordinary stdio semantics unchanged. An outbox-only update can occur
without a new inbound event, so the existing fence needs a separately tested
same-offset state transaction, including offset-zero bootstrap, with exact CAS
and no invented event advancement. Serialize event and outbox commits; never
persist a stale main-actor capture over a newer receipt.

The complete receive order is: authenticate identity and lease; restore a
validated full snapshot; attach at its durable offset; receive contiguous
events; reduce without outbound effects; capture state plus outbox; commit and
confirm the canonical directory binding; only then send ACK. A failed ACK after
a successful commit retries that same receipt without reapplying events. Any
uncertain commit requires reload and sends zero ACK. Restore must happen before
launch reservation reports success or orphan reconciliation consumes the entry.

Likely Swift scope: new snapshot/coordinator value types, `CommandemChat`'s
receive/restore and transport-only write boundary, `ChatTransportAdoption`,
`ChatProcessLedger`/lane metadata, the existing checkpoint fence/store ports and
the launch ordering in `CommandemApp` if needed. No composer, pane, quick-action,
mailbox, project-news or settings/roadmap UI change is proposed. No `canSend`
change is proposed; a future need to change it must be coordinated first.

Native acceptance must cover complete snapshot round trips (including pending
approval and uncertain outbox), commit/ACK order mutation RED/restored GREEN,
store failure/rebinding/CAS and same-offset transactions, privacy/default-off
parity, restore-before-attach ordering, and private process original-turn
continuity through controlled consumer loss. A real isolated App recovery
sample is a later separately reviewed stage; it cannot use the owner's running
App or a live provider. All native runs require coordinated canonical FIFO,
nice 15, two jobs and explicit bounds. Existing failures remain preserved;
the standing full-Swift WindowReuse exception is not converted into a pass.

The complete repair is therefore a dependency sequence, not a one-line cursor
substitution. Neither the original instrument/design unit nor the additive Go prerequisite
completes either open parent task. The preference stays off, with no delivered
App-recovery claim.
