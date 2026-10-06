# Decision: Codex follow-up acceptance and active-turn steering

Mission `m-1755da93` (663). Research updated 2026-10-05 against source
`75db399b212ef77f9f9e1f6cd818f4d98a65a83c` and installed `codex-cli 0.160.0`.
No provider request, quota query, running-chat restart, or installation was
performed for this investigation.

## Trigger and decision

The owner asks why Codex responds less readily to new messages than Claude.
The original design attributed this to Codex having no live stdin or server
transport. Current source refutes that explanation for watched, gated chats.

**Commandem accepts a Codex follow-up locally while busy, but delivers it to
Codex only after the active turn completes.** Watched, gated Codex already
uses app-server with open stdin; Commandem does not connect generic follow-ups
to its active-turn `turn/steer` method. Upstream exposes that method today.
This is an integration gap rather than an established upstream absence.

This names a mechanism for delayed provider receipt. It does not establish
how much of the owner's perceived delay comes from queue wait, process
startup, thread loading, generation, approvals, or rendering. Comparative
real-session latency remains an open research task.

## Distinct observations

| Observation | Proves | Does not prove |
|---|---|---|
| Local queued acceptance | App/proxy retained the follow-up | Codex received it or the active turn changed |
| Request written | Bytes entered the provider transport | Provider acceptance or model uptake |
| Provider acceptance | Matching provider response accepted the request | The model acted on it |
| Active-turn uptake | Later behavior in the same identified turn reflects the correction | Earlier actions were undone or running tools cancelled |

The legacy `accepted_mid_turn` event name cannot prove model uptake on either
provider without a matching behavior trace.

## Actual routing and lifecycle

These source anchors identify current mechanisms, not proposed code.

| Path | Current mechanism and source |
|---|---|
| Desktop send while busy | `send()` adds a queued user bubble, then schedules a newline-delimited write to Commandem stdin. This is not a direct Codex write. [CommandemChat.swift:2794](../menubar/Sources/CommandemMenuBar/CommandemChat.swift#L2794) |
| Codex input owner | `ChatViaAgent` scans during the active turn and buffers generic input in a FIFO bounded at 64 messages or 16 MiB. It dequeues only with `cancelTurn == nil`. Stop and approval replies have separate active paths. [agentproxy.go:336](../internal/agents/agentproxy.go#L336), [agentproxy.go:373](../internal/agents/agentproxy.go#L373), [agentproxy.go:496](../internal/agents/agentproxy.go#L496) |
| Watched, gated Codex | `CodexApprovalEnabled` requires interactive approval, attended execution, a non-Plan mode, and the permitted full-access/autonomy combination. The desktop sets the opt-in environment; CLI chat supports `--approve`. [codexapproval.go:17](../internal/agents/codexapproval.go#L17), [CommandemChat.swift:1818](../menubar/Sources/CommandemMenuBar/CommandemChat.swift#L1818), [chat.go:250](../cmd/commandem/chat.go#L250) |
| Watched transport | `runAgentTurnPreflighted` calls `runCodexApprovalTurn`. Each turn creates `codex app-server --listen stdio://` with open RPC stdin, initializes, starts/resumes the exact thread, and sends one `turn/start`. Matching `turn/completed` returns; deferred cleanup closes/cancels the child. [agentproxy.go:596](../internal/agents/agentproxy.go#L596), [codexapproval.go:72](../internal/agents/codexapproval.go#L72), [codexapproval.go:167](../internal/agents/codexapproval.go#L167), [codexapproval.go:211](../internal/agents/codexapproval.go#L211), [codexapproval.go:616](../internal/agents/codexapproval.go#L616) |
| Missing active input connection | The RPC loop receives approval decisions, cancellation, timeout ticks and provider messages. It has no generic follow-up channel and issues no `turn/steer`. The outer proxy retains those follow-ups until completion. [codexapproval.go:319](../internal/agents/codexapproval.go#L319), [agentproxy.go:528](../internal/agents/agentproxy.go#L528) |
| Noninteractive Codex | Plan, unattended and other routes without the approval transport use `exec --json` / `exec resume --json`. The prompt is argv; Commandem creates no writable stdin pipe for this child. This proves the adapter lacks an active follow-up channel without asserting all upstream exec behavior was live-tested. [agentproxy.go:613](../internal/agents/agentproxy.go#L613), [agentproxy.go:903](../internal/agents/agentproxy.go#L903) |
| Claude comparison | The persistent stream-json writer forwards follow-ups before the current result. The historical July probe recorded next-turn auto-queue, expressly not incorporation into the current turn. `classifyInput` emits `accepted_mid_turn` before its ordered writer attempts the write; this event alone is not a provider receipt. [chat.go:2041](../internal/agents/chat.go#L2041), [chat.go:2318](../internal/agents/chat.go#L2318), [chat.go:2400](../internal/agents/chat.go#L2400) |
| `commandem steer` | Notes are staged and drained between autopilot turns, then placed in the next prompt. This is separate from interactive app-server steering. [steer.go:1](../internal/steer/steer.go#L1), [autopilot.go:491](../cmd/commandem/autopilot.go#L491) |

The app converts `accepted_mid_turn` into its `steering` bubble treatment.
Codex's proxy does not emit that event, so its follow-ups remain visually
queued. This can explain part of the perceived difference; the size of the
perceptual effect is unmeasured.
[CommandemChat.swift:4248](../menubar/Sources/CommandemMenuBar/CommandemChat.swift#L4248)

## Upstream capability verified without a model request

Official OpenAI documentation describes app-server's conversation lifecycle
and active-turn `turn/steer`. It requires `threadId`, user `input` and a
matching `expectedTurnId`; returns accepted `turnId`; fails without an active
turn; creates no new `turn/started`; and cannot change model, working directory
or sandbox overrides. This differs from starting or interrupting a turn.
[OpenAI App Server documentation](https://learn.chatgpt.com/docs/app-server#steer-an-active-turn)

The installed CLI independently confirmed its local contract:

```text
codex --version                         -> codex-cli 0.160.0
codex --help                            -> app-server, exec, queue, daemon-related commands
codex app-server --help                 -> stdio://, unix://, ws:// transports
codex exec --help                       -> initial prompt input; --json output
codex app-server generate-json-schema   -> exit 0, temporary export only
TurnSteerParams.required                -> expectedTurnId, input, threadId
TurnSteerResponse.required              -> turnId
```

Schema export used the default stable surface without `--experimental`.
`expectedTurnId` describes a required active-turn precondition. Its temporary
export directory was removed. No conversation, daemon attachment, login,
account RPC or turn was started. Help/schema establish an installed protocol,
not successful steering on the owner's particular account/model.

## Existing quantitative evidence and limits

A read-only scan at `2026-10-05T06:14:14Z` examined existing content-free
interaction journals: newest 20,000 rows / 8 MiB per source, 30-day retention,
exact `(event_id, stage, attempt)` deduplication. It read no provider transcript
text and wrote no telemetry.

| Source | Bytes / rows scanned | Retained chat rows | Invalid / expired |
|---|---:|---:|---:|
| `interaction_events.jsonl` | 976,134 / 1,723 | 731 | 0 / 0 |
| `interaction_go.jsonl` | 2,657,526 / 5,239 | 0 | 0 / 0 |
| `interaction_ios_import.jsonl` | Absent | 0 | N/A |

There were 397 retained chat lifecycle groups. For groups with the observed
provider label and a `queued` stage whose outcome is `busy`:

| Descriptive observation | Codex | Claude |
|---|---:|---:|
| Busy-queued lifecycle groups | 30 | 7 |
| Joined `first_output` elapsed samples | 16 | 0 |
| First-output min / median / max (ms) | 143,310 / 1,412,901.5 / 9,011,867 | Unknown |
| Joined `completed` elapsed samples | 21 | 0 |
| Completion min / median / max (ms) | 21,142 / 1,464,161 / 9,128,785 | Unknown |

These endpoints have different matched subsets; their medians are not
intervals from the same paired sample. They describe retained observations,
not a controlled comparison or a healthy-session performance baseline.

Timing originates at `markSubmitted`, before the async write to Commandem
stdin. `first_output` uses uptime from that origin after the oldest queued
bubble becomes active. Values can include prior-turn queue wait, scheduling,
transport and provider work. They do not isolate process startup or thread
loading. `provider_ready` is proxy readiness, not per-turn provider receipt.
The journals lack exact Codex RPC acceptance/uptake timestamps, a transport
mode field and matched Claude busy-queued endpoints. No comparative latency
ratio, startup penalty, active-steering latency or causal distribution is
claimable.
[CommandemChat.swift:794](../menubar/Sources/CommandemMenuBar/CommandemChat.swift#L794),
[CommandemChat.swift:2821](../menubar/Sources/CommandemMenuBar/CommandemChat.swift#L2821),
[Mission 602 hook map](design-602-interactive-product-evidence.md#agreed-macos-chat-hook-map-mission-571-owner-2026-09-27)

Source digests at the scan boundary, without interaction identifiers/content:

```text
interaction_events.jsonl SHA256 d1f9029c2b2bfced5b73db02ccb54234dc5e21f34d760a0bc53533b53a152f71
interaction_go.jsonl     SHA256 4a6a1ad297a91a85630fef27dfdfb9812e9042eb4860d0d6d24f8ebc921ec13a
```

## Follow-up implementation seam

Retain queued send as the defined fallback. A separate implementation mission
can connect an explicitly requested active-turn correction to the existing
watched Codex RPC owner, carrying exact thread/turn/message identity and
advertising steering only for that verified transport. The RPC owner must
serialize writes and match responses while preserving streamed notifications,
approval handling and Stop. Matching `turn/steer` success means provider
acceptance; behavioral uptake needs separate evidence. Completion races or
stale turn ids must retain the follow-up once for queued dispatch, never drop
it or dispatch it twice.

A persistent app-server across turns is a possible later optimization. It is
not required to reach the active child already held open during a watched
turn. Its latency benefit remains unknown. Plan/full-auto/unwatched paths need
an explicit product decision; silently changing their permission transport
would exceed this research.

## Small future discrimination protocol (not run)

Before any quota-consuming sample, create an isolated study root and write
these criteria, exact versions/routes, sample cap and stop conditions in
`PREREGISTRATION.md`. Obtain owner approval for the bounded live sample. Do
not attach to existing chats or change the research runtime.

1. **Instrument gate, without a provider:** pass fake queued and steering
   transports through the real dispatch path. A queue-only provider must fail
   the active-uptake oracle even if the UI says accepted. A matching steer
   response must pass the acceptance oracle. Stale/mismatched ids, no active
   turn, late completion, disconnect and duplicate response controls must
   each produce the specified failure or exactly-once fallback. If every
   input can look successful, the design is broken; stop before the live sample.
2. **Live treatment delivery:** use fresh isolated read-only threads with a
   known long-running read-only tool boundary. Record content-free monotonic
   timestamps for enqueue, proxy receipt, successful RPC write, matching
   acceptance, tool boundary, subsequent output and completion. Retain exact
   joined thread/turn/message ids locally. Bubble state or command exit alone
   does not prove treatment delivery.
3. **Uptake control:** preregister first-turn final marker `BASELINE` and a
   follow-up correction to `OVERRIDE`. Queue control must produce first-turn
   `BASELINE`, then later-turn `OVERRIDE`. Active-steer treatment must show
   matching active-turn acceptance and `OVERRIDE` within that same turn,
   without a new `turn/started`. A missed correction fails uptake; it cannot
   be counted successful from the acknowledgement. Already-running tools may
   finish; this is not a cancellation test.
4. **Timing separation:** report local-acceptance delay, queue wait, RPC
   acceptance delay and acceptance-to-observed-uptake separately. For queued
   dispatch, instrument child creation, initialization, exact resume and
   first output to distinguish startup/loading from remaining prior-turn time.
   Measure current Claude stream behavior as a comparator instead of
   extrapolating the historical July probe.
5. **Verdict and stop:** start with one queue and one steering case plus the
   negative controls, not a benchmark. Grade every criterion PASS, FAIL or
   UNKNOWN from events. Missing joins, wrong controls, undelivered treatment
   or misleading timing labels stop the design. This sample cannot establish
   p95 or provider ranking. Present its evidence and obtain further owner
   go-ahead before a larger quota/hour-consuming study.

## Verification and completion status

Source tracing and installed help/schema establish the local queue, watched
app-server transport, missing `turn/steer` connection and upstream protocol.
Existing fake-provider tests validate current sequencing, command shape,
approval boundaries, decisions, cancellation and disconnection. They do not
exercise real model uptake.

Focused local verification passed (`ok`, 0.900 s; seven named tests and their
subtests). Codex RPC tests use a wrapper that launches the test executable as
the provider, and the sequencing tests use a fake agent:

```sh
go test ./internal/agents -run '^(TestChatViaAgentLoop|TestChatViaAgentReadyUnblocksModelSwitch|TestCodexCommandShape|TestCodexApprovalModeBoundary|TestCodexApprovalAllowDenyFileAndStaleReply|TestCodexApprovalCancelAndDisconnect|TestCodexApprovalProxyDisconnectFailsClosed)$' -count=1
```

The decision and future protocol are complete. Comparative real-session
receipt/uptake measurements remain pending; Mission 663 stays `now` with that
task open. No implementation or installed acceptance is claimed.

## Addendum 2026-10-06: live re-verification and implementability sizing

Follow-up investigation under the same read-only posture. No provider request,
quota query, running-chat restart, daemon attachment, login, or installation
was performed. Purpose: confirm the 2026-10-05 trace has not gone stale (APIs
move), and answer concretely whether active-turn steering is implementable
against the installed CLI and at roughly what size.

### Re-verified against the installed CLI (CONFIRMED, local, read-only)

| Fact | Result | How |
|---|---|---|
| Installed version | `codex-cli 0.160.0` (unchanged since the prior trace) | `codex --version` |
| `turn/steer` present | Yes, in the DEFAULT exported surface (no `--experimental`) | `codex app-server generate-json-schema --out <dir>` |
| Schema files carrying it | `codex_app_server_protocol.schemas.json` and `codex_app_server_protocol.v2.schemas.json` | grep of the export |
| `TurnSteerParams` | required `expectedTurnId`, `input`, `threadId`; optional `clientUserMessageId` | schema export |
| `TurnSteerResponse` | required `turnId` | schema export |
| Sibling turn methods | `turn/start`, `turn/started`, `turn/steer`, `turn/interrupt`, `turn/completed`, `turn/moderationMetadata` | schema export |

No drift from the 2026-10-05 findings. The one new detail is the optional
`clientUserMessageId` parameter, which is directly useful for the exactly-once
correlation the follow-up seam requires. The schema export used a temporary
directory that was removed; help/schema establish an installed protocol, not
successful steering on the owner's account/model.

### Implementability verdict (CONFIRMED by source trace)

Active-turn steering IS implementable against the current CLI. The watched,
gated RPC owner already holds every ingredient inside one scope:

- the open app-server stdin (`enc` / the `rpc(method, params)` helper),
- the thread id (`sid`), suitable for `turn/steer`'s `threadId`,
- the active turn id (`turnID`), suitable for the required `expectedTurnId`,
- an event loop that already issues SYNCHRONOUS `rpc()` calls mid-turn
  (`setElicitationPaused` is the precedent, called from the same goroutine
  during approval resolution).

[codexapproval.go:76](../internal/agents/codexapproval.go#L76) (child + stdin),
[codexapproval.go:131](../internal/agents/codexapproval.go#L131) (the `rpc`
helper), [codexapproval.go:211](../internal/agents/codexapproval.go#L211)
(`turnID` captured), [codexapproval.go:261](../internal/agents/codexapproval.go#L261)
(the existing mid-turn `rpc` precedent),
[codexapproval.go:319](../internal/agents/codexapproval.go#L319) (the event
loop a steer channel joins).

So the raw "send a `turn/steer`" primitive is roughly a ten-line addition in
the event loop. That is NOT the whole feature.

### Why it is a structural rework, not one adapter method

Claude-parity UX (a follow-up delivered INTO the in-flight turn, not queued
after it) needs five coordinated pieces, because the follow-up text arrives in
a DIFFERENT goroutine and scope than the RPC owner:

1. **Per-turn steer channel on `ChatOpts`**, mirroring `approvalDecisions`,
   created and torn down per turn exactly where the approval bridge is
   ([agentproxy.go:400](../internal/agents/agentproxy.go#L400)).
2. **Outer-loop routing.** Today generic text is buffered in the `pending`
   FIFO and dequeued ONLY when `cancelTurn == nil`
   ([agentproxy.go:372](../internal/agents/agentproxy.go#L372),
   [agentproxy.go:518](../internal/agents/agentproxy.go#L518)). An explicit
   steer control line (e.g. `{"type":"steer", ...}`) must be added to the
   control `switch` ([agentproxy.go:495](../internal/agents/agentproxy.go#L495))
   and forwarded to the new channel instead of buffered. An explicit control is
   the safe design the prior seam called for; plain send stays the queued
   fallback.
3. **RPC owner consumes it.** The event loop adds the channel to its `select`
   and calls `rpc("turn/steer", {threadId: sid, expectedTurnId: turnID, input,
   clientUserMessageId})`, emitting `accepted_mid_turn` on a matching response.
4. **Exactly-once fallback across the completion race.** A failed steer (no
   active turn, stale `expectedTurnId`, disconnect, or a turn that completed
   between forward and RPC) must retain the follow-up ONCE for queued dispatch,
   never drop it and never deliver it twice. This is real concurrency logic
   spanning the turn-goroutine to outer-loop boundary, and it is the part most
   likely to be gotten subtly wrong.
5. **Transport gating + Swift trigger.** Steering is reachable ONLY on the
   watched, gated transport (`CodexApprovalEnabled`); the exec / exec-resume
   path has no live stdin at all (its prompt is argv, no stdin pipe), so it
   must keep the queued fallback and the UX must advertise steering only for
   the verified transport.

GOOD NEWS on the render side: the Swift `steering` bubble and the
`accepted_mid_turn` to "steering" treatment ALREADY EXIST
([CommandemChat.swift:1496](../menubar/Sources/CommandemMenuBar/CommandemChat.swift#L1496),
[ChatTranscriptViews.swift:805](../menubar/Sources/CommandemMenuBar/ChatTranscriptViews.swift#L805),
[ChatTranscriptDoc.swift:568](../menubar/Sources/CommandemMenuBar/ChatTranscriptDoc.swift#L568)).
Codex simply never emits that event. So no new rendering is required; the gap
is the Go steer primitive, the routing, an explicit composer trigger, and the
fallback.

**Tests.** The prior doc's discrimination protocol is the required bar: a
fake-provider matrix where a matching `turn/steer` response passes an
acceptance oracle, and stale/mismatched `expectedTurnId`, no-active-turn,
late-completion, disconnect, and duplicate-response controls each produce the
specified failure or exactly-once fallback. This mirrors the existing
`TestCodexApproval*` suite in size and shape.

### Sizing and recommendation

This is a focused but real implementation mission (on the order of a few
hundred lines across `internal/agents` Go, the composer Swift, and the test
matrix), not the "small, safe, trivially fixable" change this research session
was scoped to ship. NO implementation was performed. Recommendation: keep
`m-1755da93` open and either fold the implementation into it as a new task
alongside the open measurement task `t-ccb193e2`, or split a dedicated
implementation mission that carries the five pieces above and the fake-provider
test matrix.

### Claim grading

- CONFIRMED (local, read-only): version 0.160.0; `turn/steer` in the default
  schema with the exact param/response shape above; the proxy's current
  queue-not-steer routing (from source); the Swift steering render path already
  exists; the RPC owner already holds `sid`/`turnID`/open stdin and issues
  mid-turn `rpc` calls, so the primitive is feasible.
- NOT ESTABLISHED (unchanged from the prior doc): that `turn/steer` succeeds on
  the owner's particular account/model at runtime (no model request was made);
  the latency or perceptual magnitude of the queue-versus-steer difference; and
  behavioral uptake within the steered turn. Those remain the open measurement
  task.
