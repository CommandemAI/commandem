---
mission_id: m-60289f3a
source_commit: 3de427fc389338718b9c19cf4276a96a78690749
---

# Explicit checkpoint consumer protocol

`chat --transport=unix-v1 --transport-attach --transport-consumer=checkpoint-v1`
selects an additive Go bridge for a consumer that owns its complete durable
state and command outbox. The flag defaults to empty, preserving the legacy
attach bridge. Unknown versions, hosting/stdio use and legacy raw prompts in
this mode are refused; there is no downgrade or provider fallback. No Swift
caller or default-off recovery preference changes in this unit.

The trigger was the real cursor sample recorded in
[the recovery ACK design](design-chat-recovery-ack-boundary.md): legacy stdout
delivery immediately ACKed positive offsets, while current desktop adoption
always requested zero. A durable consumer needs an explicit commit boundary
before the kernel may prune events. A scalar saved offset cannot provide the
missing transcript, reducer and outbox state.

## Frames and identity

Each newline-terminated frame is one bounded UTF-8 JSON object with
`chat_transport_consumer: "checkpoint-v1"` and `kind`. Unknown/duplicate fields,
wrong types, invalid UTF-8, partial EOF and oversized frames refuse. Integer
counters are unsigned 64-bit values. Payloads are padded canonical base64:
decoding and exact re-encoding must agree. Input frames are at most 48 MiB.
There is at most one queued ingress frame; pipelining beyond it fails with
`ingress_capacity` and detaches instead of silently dropping requests or hiding
EOF behind a blocked writer. Consumers serialize requests against responses.

The first `open` requires exactly `scope`, `epoch`, `expected_generation` and
`offset`. Scope contains exactly the existing seven kernel fields: namespace,
project, tab, provider, account, home and privacy. Scope/epoch must match the
admitted descriptor; generation/offset must match argv before authenticated
Dial. The exact compared descriptor object is passed to Dial without rereading.
First-open admission and descriptor wait each have a five-second bound. A
mismatch before Dial has no own lease or remote Stop authority. Cancellation
racing a Dial already started can leave an attach request in flight; it closes
any returned client and does not claim that no attach request was sent.

Every later input requires the authenticated `epoch` and actual `generation`.
No credential travels over stdio. The mode stores no transcript or checkpoint.
The consumer must enforce its retention/privacy policy separately.

| Kind | Additional input fields | Result |
|---|---|---|
| `ack` | `batch_id`, `offset`, `checkpoint_digest` | Exact current batch endpoint and 64 lowercase hex digest of the consumer’s committed checkpoint. |
| `prepare` | `request_id`, `ordinal`, `payload_base64` | Pure actual-codec preparation; returns `prepared` with encoding, bytes, digest and `inner_frame_bytes`. Does not reserve an ordinal. |
| `submit` | `request_id`, `disposition`, `ordinal`, `encoding`, `payload_base64`, `digest` | Explicit persisted intent; validated before Client.Submit, then exact `receipt` with ordinal, digest and duplicate status. |
| `stop` | none | Bounded best-effort Stop; `stopped` only after an actual successful remote reply. |

`request_id` is nonempty printable ASCII, at most 128 bytes. Ordinals are
nonzero. `disposition` is `new` or `reconcile`; encoding is
`chattransport-submit-json-v1`. Errors use fixed machine codes without echoing
payload or credential. After authenticated attach an `error` frame is attempted;
if stdout is broken, the CLI’s stderr/nonzero result is the available outcome.

`attached` publishes scope, epoch/generation, requested offset, barrier,
event/command floors and high-water marks, and exact limits. It is not ready.
Limits include negotiated event/command/journal bounds, the 48 MiB outer frame
limit and one pending ingress frame. This mode requires enough negotiated
capacity for a valid JSON object and its actual Submit envelope. For example,
the legacy kernel can normalize CommandBytes=1, but this mode refuses that
budget with `limits`; it does not claim every kernel configuration is usable.

## Commit before ACK

The bridge publishes one `batch` with `batch_id`, `from`, `to`, `initial`, and
`events: [{sequence, payload_base64}]`. Sequences must be contiguous. The initial
pull is bounded by negotiated JournalEvents and reaches the complete attach
barrier; later pulls use at most min(64, JournalEvents). Payload totals and
individual event sizes remain within negotiated limits. Exact event bytes mean
the authenticated Client.Events payload boundary, not the original provider’s
bytes before RPC serialization.

Even an empty initial barrier requires a consumer checkpoint attestation. The
consumer restores/applies without outbound effects, commits complete reducer
state plus outbox, and only then sends its exact ACK. Before that: zero Synced,
Ack or Submit. The bridge calls Synced(barrier), then Ack(to), then emits
`acked` and initial `ready`. A digest attests the consumer’s commit; Go cannot
verify fsync, DTO completeness or canonical directory binding.

Only one batch is outstanding. No further pull or pruning occurs while it
waits for ACK. An exact repeat of the most recent ACK returns cached `acked`;
if a newer batch is waiting, this does not release it, change its checkpoint,
or issue another RPC. Changed tuples refuse. Submit may be processed after
initial ready while a later event batch waits; the application must serialize
event/outbox checkpoint writes to avoid overwriting newer state.

Keep an ACK's original checkpoint digest with its exact batch tuple, separately
from the latest local checkpoint receipt. Intent or admission-receipt writes
can change durable bytes without advancing the event offset. In the observed
zero-offset sample, ACK0 attests the earlier empty bootstrap checkpoint; the
later loss-time checkpoint at offset0 also contains the prepared intent and
admission receipt and has a different digest. That local write neither updates
the cached ACK tuple nor implicitly acknowledges another batch.

Local prepare and invalid-identity handlers cause no Synced, Ack, Submit or
Stop. Autonomous idle Events polling and client keepalive are independent and
may continue when no batch is pending. An earlier proposal’s global-zero-RPC
wording was too broad; the idle controls explicitly observe normal polling.
Pending-batch controls still prove exact zero additional interface RPCs.

## Exact prepared outbox bytes

Existing RawMessage RPC encoding compacts JSON and escapes literal U+2028 and
U+2029. Outer base64 alone cannot preserve arbitrary command spelling through
that codec. The pure `chattransport.PrepareSubmission` helper shares actual
writeFrame/readFrame code, checks command and full inner-frame limits including
metadata and escaping, verifies a second-round fixed point, and returns exact
bytes, SHA-256 digest, encoding ID and inner frame size. It performs no RPC.

Prepare first, then durably persist the returned bytes, ordinal, encoding and
digest. Submit requires those exact bytes to remain an actual-codec fixed
point and the caller digest to match, before any Client.Submit. Restored
unstable bytes refuse; they are never silently reprepared or redigested.

`new` requires the bridge’s known admitted high-water + 1, without overflow.
`reconcile` requires an ordinal at or below its authenticated known admitted
high-water; it cannot turn an unadmitted old intent into new input. A valid
returned receipt must match ordinal/digest and expected duplicate status.
Conflicting or evicted receipts preserve kernel refusal. A mismatched receipt
is `receipt_unconfirmed` after possible admission, never a zero-Submit claim.
No automatic retry, renumbering or old-intent replay is added. Persist admission
receipts before retiring outbox items; admission is not completion.

## Lifecycle and remaining application work

EOF, malformed input, wrong identity and stdout failure detach without Stop.
Unix stdio must be exclusively owned/transferred pipes or sockets. The type
gate does not inspect SO_TYPE; the measured socket case covers AF_UNIX
SOCK_STREAM only, and other socket types remain unqualified.
Regular files, directories, terminals/devices and non-Unix file endpoints are
refused with `io` before workers start. The bridge creates CLOEXEC duplicates,
sets nonblocking mode before Go registers runtime polling, and checks actual
deadline support. Duplicates share open-file-description flags: O_NONBLOCK also
affects another descriptor for that same stream; this is not flag isolation.
Concurrent unrelated users of the transferred stream are unsupported. Both
operations use the new ports; cancellation closes ports and transferred
originals to interrupt blocked reads/writes. Owned decoder/watcher/state workers
must join. SIGINT/SIGTERM
before an authenticated lease imply no Stop. Once leased, healthy explicit
Stop or signal can report success only after actual remote Stop replies.
Cancelling an in-flight Client.call can close its connection, making a later
Stop attempt impossible: this exits nonzero `stop_unconfirmed`, with no
reattach, retry or inferred stop. A future application must retain unresolved
explicit-Stop intent and refuse automatic adoption/dispatch pending decision.

Both parent tasks `t-5158b9d9` and `t-cd0c1c50` remain open. Complete Swift
reducer/outbox DTOs, same-offset and offset-zero checkpoint CAS, private
restoration before attach, side-effect-free application and unresolved-intent
policy still require their own native review and actual App qualification.
The existing capped transcript cache and opaque checkpoint Data are not that
implementation. The desktop recovery preference remains off.

## Evidence and confidence

Controls live in `chat_transport_consumer_test.go`,
`chat_transport_consumer_process_test.go`, and the additive chattransport helper
and cancellation tests. External evidence is retained under
`O/evidence/codex-chat-recovery-consumer-20261029`.

The absent-flag baseline failed on the actual Cobra leaf while three legacy
companions passed; that proves missing capability only. Actual codec samples
refuted the arbitrary-bytes and Compact-only proposals. The first ingress
queued-EOF RED exposed the intended stall but had an unconditional cleanup
fact; its independent refusal is retained. The repaired identical instrument
against untreated/candidate producer bytes yields named stall RED / matching
GREEN with explicit finish success and all worker channels joined. A deliberate
external premature-ACK overlay is rejected for `[events synced ack]` before a
consumer commit.

The first real CLI attempt failed before continuity: a wrong-scope child
returned `worker_unconfirmed`, because closing inherited blocking os.Stdin did
not interrupt its active read. No fake SDK spawned. An owned Unix-pipe opposed
control witnessed the syscall still blocked after Close; only a deliberate
writer byte released it. Its runtime-pollable opposite joined on Close without
a byte. The first port treatment then passed read/blocked-write interruption,
CLOEXEC and closure controls but accepted a regular file on Darwin: deadline
support alone was insufficient. The explicit FIFO/socket type check addresses
that actual counterexample. Both failed runs remain retained.

Matching controls prove actual blocked read and 4 MiB write interruption,
original/duplicate closure, idempotent close, regular/closed-file refusal, and a
small bidirectional socket healthy case. The socket case proves one byte in
each direction, not blocked socket writes. Whole-frame stdout failures before
ACK and after successful ACK interface replies propagate with zero Submit,
Stop or retry and explicit worker joins.

`TestConsumerActualCLICommittedBoundarySurvivesOwnerLoss` then passes two real
Cobra-child/socket/kernel/adapter arms with only the explicit private fake-SDK
substitution. A private complete prefix plus one prepared outbox item is synced
and reopened before ACK/Submit; this instrument is not a production reducer
DTO or same-offset CAS store. Both arms witness an empty initial batch and
ACK0. In the first recorded sample, the uncommitted-ACTIVE arm restores
offset2 and replays ACTIVE; the committed-ACTIVE arm restores offset4 and does
not replay it. The unchanged post-rebase sample on `6d3aebf0` instead restores
0/4: the before arm commits the empty bootstrap and then its intent/receipt at
offset0, while the ACTIVE-containing batch spans 0..4 and remains unACKed.
Replacement B replays that batch; the after arm has committed/ACKed through4
and does not replay ACTIVE. The contract is the exact durable prefix and the
opposed ACTIVE replay result, not a fixed incidental batching offset. The
repeat preparation's additional literal 2/4 expectation was not met and remains
recorded as failed; no rerun or offset forcing replaced that observation.
B uses the reopened ordinal1/bytes/digest, acquires generation2 after generation1, and gets
the exact duplicate receipt. The original fake provider PID/birth/instance/turn
survives with one input, one spawn and no resume. Replacement/resend/resume
cheaters are rejected. The wrong-scope control plus generation1 witness proves
zero acquired lease; it is not a packet count of zero Attach RPCs. Raw argv is
the actual Cobra child’s SetArgs receipt, not an installed standalone CLI’s OS
argv. Children receive explicit owned SIGKILL/TERM treatments and join; the old
provider birth is absent. B receives the original completion/result and commits
the private final checkpoint through6 before sending its ACK. In both samples,
no final `acked` frame is observed before EOF, so the final kernel ACK reply and
pruning remain unknown. These negatives remain evidence rather than being
replaced with later successes. None of these controls establishes production consumer
filesystem durability, full reducer completeness, paid provider continuity or
App recovery.


The frozen current-source matching run records 242 passing test/subtest rows:
161 CLI rows (including legacy attach/process controls, all Consumer controls
and help goldens), 80 rows for the entire touched chattransport package, and
one actual CLI man-JSON reference contract. Go vet succeeds; there are no
failed or skipped Go tests in that Darwin selection. Static handbook quality
separately exits 1 for the unchanged `reference.html` roles summary. The
aggregate check receipt remains false rather than hiding that failure.

A single closed-network Linux arm64 run on the same frozen Go bytes compiles
all selected command test sources, runs vet, and records 64 passing rows
(17 top-level tests). Two new authenticated-kernel controls skip under the
pre-existing Darwin-only identity fixture:
`TestCancelledRPCDoesNotConfirmRemoteStop` and
`TestPrepareSubmissionSharesActualCodecAndSocketDigest`. Actual Linux pipe,
blocked-write, regular-file and socket controls pass. The owned container is
independently absent after completion; the Docker client also joins with its
original process group absent. All 2,785 Go/module input hashes, modes and
Git HEAD/status/diff/index observations match before/after. These are focused
checks, not a full Linux suite or Linux authenticated-session qualification.

The released-main `c22` reference baseline also retains four coordinator-owned
errors: the roles summary above, coverage source/date mismatch, and missing
inventory for the Default roadmap tab picker and `roadmapDefaultTabRaw`.
This consumer unit does not regenerate unrelated pages or claim full-reference
or full-Swift success. The normal source commit and integration checks remain
separate from these measured source controls.

Current receipts: `current-focused-r1/VERDICT.json` (`4d1de42c`, independent
`9ad21ac5`), `linux-focused-r1/VERDICT.json` (`74d7a6f3`, independent
`676407f0`), and `actual-process-r2/VERDICT.json` (`b8e5ae3f`, independent
`1cb47630`). The post-rebase Mac repeat retains `current-focused-r2/VERDICT.json`
(`0bb7d4ad`, independent `eb3918a8`) and the unchanged repeat preregistration
(`ca68df01`) plus prospective scope addendum (`3942cb29`). It again records the
same 242 named Go passes and successful vet, with 2,795 unchanged Go/module
inputs and clean source `6d3aebf0`; static roles quality still exits1 and the
additional literal 2/4 criterion remains unmet. Earlier per-case receipts,
source proposals and independent refusals remain alongside them.

The separate unchanged post-rebase Linux repeat on `6d3aebf0` also records
64 identical named passes, successful vet and the same two authenticated-test
skips under the existing Darwin-only fixture. All 2,795 Go/module inputs and
Git observations remain exact. Container absence and client process closure
are separately verified. Receipt: `linux-focused-r2/VERDICT.json` (`754bfa7c`,
independent `add02802`). It does not regrade the Mac fixed-offset criterion or
qualify a full Linux suite, Linux authenticated sessions or App recovery.
