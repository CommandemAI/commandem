---
mission_id: m-cbf4e861
---

# Explicit owner privacy overrides in the chat runtime

The owner approved runtime wiring after the inert settings reader, checked durable
audit and optional admission engine received host acceptance (`7ee2435c`,
`4925619c`, `ba090ff3`). This unit connects that engine to the cooperating local
stdio chat protocol. The native owner-start action, origin attribution and visible
per-use rendering are a separate host-tested unit. No preference writer, global
enable switch, settings UI, provider call, installation or automatic resend is
introduced here. The first-request/envelope design task remains on HOLD.

## Explicit start and frozen authority

Only `chat --authorize-project-privacy --privacy-override-client=chat-v1` captures
settings, once, after exact project/workbench and account resolution. Neither flag
has an enabling environment alternative. The contract is a cooperating client's
promise to render disclosures, not proof of pixels or authentication against
hostile same-UID software. Attach/unix hosts, HTTP/device entry, unattended and
agent/plugin-marked invocation cannot capture. Ordinary old clients receive nil
authority and retain baseline behavior. A configured renamed/moved tuple produces
an explicit stale-identity explanation instead of a generic reconnect suggestion.

The same process-local authorization follows the session. No retry, steering
request, reconnect or preference edit reconstructs it. Provider/Profile home,
Privacy mode, project identity and policy/evidence revision remain frozen with
sticky invalidation in the accepted engine. Ordinary sensitive review and
Confidential/Restricted classification posture are independent selections.
Credentials, unsatisfied Strict, explicit minimum posture and restricted-path or
unknown context remain ineligible even when another cause masks them.

New input fields are `privacy_origin` and `privacy_message_id`. Only `owner` plus
a bounded opaque message identity can use a captured grant for a turn. The startup
origin `owner_start` is set only by the explicit CLI entry; receiving that value
from the wire never grants authority. Steering retains its existing separate
`id`; it does not convert ordinary messages into corrections. Missing, automatic,
remote and old-client origins keep baseline refusal. Sidecars retain their fresh
unattended options and never inherit the main chat's grant.

## Actual boundaries and attempt evidence

The original decision is still computed and audited. Each selected exception
requires its checked durable record, then checked content-free stderr and NDJSON
disclosure, before provider I/O. The additive `notice.privacy_override` payload
contains only occurrence ID, closed route/classification/phase and opaque message
IDs. The original Refusal and categorical guidance survive failure. Failure or a
short write of either disclosure denies the send. An earlier failed/partial
stream write poisons the opted-in writer, so a later nominally successful write
cannot authorize through corrupted NDJSON.

An audit or disclosure describes an **authorized attempt**, never successful
provider delivery. The following write/start can fail. A failed provider write is
reported as delivery unknown, closes only that attempt's stdin and is never an
automatic resend instruction. Multiple startup/turn boundaries can produce
separate attempts: workspace/process admission is distinct from prompt delivery.
No successful-send count can be inferred from authorization records alone.

Resume-per-turn admission runs after its potentially delayed slot acquisition.
Codex `turn/start` and Gemini ACP `session/prompt` recheck after startup RPCs;
Codex steering derives origin from that exact correction before `turn/steer`.
Explicitly rejected capacity attempts retain the owner's exact prompt and obtain
fresh admission. Generated continuations are automatic and cannot borrow owner
provenance. When typed Codex admission already proves the original request was
accepted, a later automatic-continuation privacy failure carries the additive
`continuation` phase. Fixed copy distinguishes the accepted original from the
unsent continuation; the original never receives denied-context metadata or a
restore/resend instruction. Retry limits and prompts are unchanged. Old native
clients do not request the opt-in grant; their unknown-phase decoder alone does
not provide privacy queue suppression. The separate native unit must handle
continuation and unknown privacy phases without draft restoration or automatic
queue draining before it can enable capture. Claude's initial, resume-fallback and automatic reconnect launches
recheck immediately before process start; automatic reconnect uses automatic
origin and never recaptures. Its generated continuation is independently checked.

## Existing Claude queue, no new recovery store

The existing local queue envelope carries origin, correction/message identity and
existing context metadata. It is stripped before the actual combined provider
text is checked/written. Every member of an override-dependent combined batch
must be owner-originated. A mixed owner/automatic batch is refused together.

For captured grants only, seed consumption and existing context/refusal/tail/
roadmap effects move from classification to actual dispatch. The existing reseed
holder's `takeAfterCheck` consumes only after the checked write succeeds. Existing
roadmap/recorder/tail locks linearize the in-memory commit with an immediately
arriving provider result. One combined provider turn gets one result slot;
conflicting roadmap references remain unbound rather than attaching to a later
result. Corrections keep `steer_failed`/`steer` and exact identity on refusal.
Pending decrements are clamped if reconnect already reset the count.

Holding those existing locks across an unbounded pipe write creates a two-pipe
backpressure deadlock. The opted-in local stdin therefore must support a checked
five-second `SetWriteDeadline`; unsupported channels fail closed. This bounds the
local pipe operation, not model generation. On a timeout the peer may have read a
prefix, so delivery remains unknown. Nil-grant stdin behavior is unchanged.
Observational filesystem context capture happens outside these locks; its existing
project-file reads are not a bounded-I/O or durable-authorization claim. For the
opted-in resume-per-turn path, successful context is captured after completion;
original privacy-denied attempts get denied metadata, not a falsely delivered manifest.
An admitted original with a refused automatic continuation gets neither a false
original-denied record nor a speculative completed manifest.
Failed/uncertain provider attempts retain authoritative override attempt records
but do not gain a speculative delivered context manifest.

## Qualification and limits

The unchanged runtime, with the shipped engine and a reflection-only test adapter,
failed three missing-feature controls: owner turn, ordinary startup and classified
startup. Legacy refusal, healthy startup and non-owner origin opposites passed.
No missing-symbol run is counted as RED. Candidate-only omissions separately
convicted mixed/changed-policy dispatch, seed/correction/poisoned-stream controls
and late Codex/Gemini RPC rechecks. These are not recast as unchanged-main defects.

Review found and corrected premature queue effects, correction phase loss,
non-sticky output failures and an accidental automatic origin on the initial
owner spawn. Invalid compile/fixture-selection attempts and the temporarily
incompatible test payload decoder are retained. The actual CLI control exercises
capture and pinned fake provider startup, including stale and duplicate settings.
Fake RPC peers witness requests and policy changes, without vendor access.

The backpressure fixture waits for the actual writer signal, emits an assistant
frame plus more than pipe capacity on stdout, and never reads stdin. The
unbounded candidate reached `output_started` and required its twenty-second
fixture deadline. The matched bounded writer lets the reader and owned peer
finish naturally, with no sent marker or owner result slot. A later broad run
retained a timing failure: natural completion exceeded the unchanged ten-second
fixture criterion. The original peer produced two million empty scanner frames;
the amended instrument handshakes readiness and supplies the same two MiB pipe
pressure in one valid frame. Both bounded matching and a deadline-omitted
candidate-only opposite are graded separately in the evidence packet. This qualifies that
specific lock/pipe mechanism, not arbitrary filesystem or output-consumer hangs.

Exact final normal/race identities, scoped vet/build, schema/client/golden drift,
source pins, failed runs and normal hooks are recorded in support
`orchestration/evidence/codex-privacy-override-runtime-20261022/READY.json` after
completion. The per-turn origin is a cooperating client assertion. Native visual
acceptance, first-request redesign, live owner settings, provider quota, full Go
and Swift suites, installs, restarts and pushes are outside this unit.

## CLI reference catch-up

The generated Markdown reference adds the two new chat flags and also catches up
four unchanged, already-on-main roadmap pin/unpin flag rows. Those four rows do
not represent new roadmap behavior. `reference-cli.json` retains its existing
verb-only chat shape; the supported golden-output update changed no artifacts.

## Separate native continuation safety packet

The Go runtime commit is independent of the native source packet. The latter adds
a strict four-phase Swift WireVocab mirror and two presentation cases: recognized
continuation, and a non-wire unknown sentinel. A valid known privacy kind with an
unknown string phase uses a generic inline privacy issue rather than generic
transport-error recovery. Neither case guesses an unsent original or restores it
into the composer. Existing privacy suppression prevents queued/ready automatic
sends. For `steer_failed` with an unknown phase, the existing original turn stays
running and the correction remains manual; raw diagnostics are not displayed.
Malformed payloads, unknown kinds and unrelated events retain their prior handling.

Four receiving controls use only existing APIs and were saved as a tests-only
patch before treatment. They are preregistered semantic RED candidates for host
execution, **not locally executed failures**. Host must run them before/after,
then the existing privacy and WireVocab controls plus appropriate smoke and dark
snapshot cases. No native build, visual acceptance or native commit gate is
claimed from source review. This packet does not enable owner capture or provide
the full per-use override disclosure UI; those remain separate before app opt-in.

Source review also found the inherited persisted-unsent ready path was outside
the earlier in-memory suppression. The native packet wraps only that existing
restore call with the same generation guard. Its fourth control seeds real
isolated saved state and checks privacy leaves it untouched, while healthy ready
consumes it. That bare fixture has no stdin/process: record consumption is its
healthy witness, not a delivered-send claim. Host semantic RED/GREEN is pending.
