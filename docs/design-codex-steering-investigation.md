# Decision: Codex follow-up acceptance and active-turn steering

## Implementation preregistration (2026-10-10)

Trigger: the owner explicitly requests working Codex steering. Current source
still buffers busy inputs until completion, despite the installed 0.160.0
app-server and official protocol exposing `turn/steer`. The earlier research,
failed measurements and implementation-sizing notes below remain historical
evidence, not implementation acceptance.

Scope: an additive `steer` capability on the existing watched Codex transport;
the desktop sends an explicit, message-identified steering request for a manual
plain-text busy send only when that capability is advertised. Ordinary queued
input, images, slash commands, rewritten/automatic sends and roadmap-associated
turns retain their existing semantics. No permission-mode changes, persistent
server redesign, provider calls or comparative latency claim.

Criteria written before controls and treatment:

1. A pinned local app-server fixture must observe exact thread/active-turn/
   message identity and correction text on `turn/steer` before completion.
   Its first-turn answer must change from BASELINE to OVERRIDE without a second
   `turn/start`; a queue-only baseline MUST fail this same oracle.
2. Only a matching successful RPC acknowledgement may emit
   `accepted_mid_turn`, identified to the exact bubble. Foreign, malformed,
   duplicate and absent acknowledgements must never create false acceptance.
3. An explicit provider rejection or a request not written before completion
   must become one queued turn, never disappear, retry steering indefinitely,
   or be delivered twice. Multiple corrections retain input order.
4. Disconnect, timeout, mismatched acknowledgement or Stop after a write have
   unknown delivery. They must hold the identified message for an explicit
   human decision, NOT replay it automatically. An RPC error response is a
   rejection; a lost response is not proof of rejection.
5. Each payload passes the existing privacy gate immediately before RPC
   delivery. Approvals, streamed output, Stop and queue limits remain usable;
   denied data is not sent and its failure does not finish the active turn.
6. Capabilities and client request construction discriminate watched Codex
   from exec/plan/full-auto/unattended/other-provider/old-proxy paths. Existing
   positional Claude acknowledgements remain compatible; identified Codex
   acknowledgements do not mark unrelated queued bubbles.
7. Real CLI wiring, race tests, complete CLI/e2e suites, normal Go/Swift hooks
   and normal immediate land must pass. Fake-provider uptake proves the
   integration, not actual model uptake or speed. Real account/model uptake
   and comparative measurement task t-ccb193e2 remain open unless separately
   measured. No running-owner-chat restart is part of verification.

Mechanism: a per-turn request/reply channel connects the input-owning proxy to
the sole RPC writer. The proxy retains the queue head until the request's
disposition is known and reconciles that disposition BEFORE publishing the
turn terminal. Message IDs are additive wire fields. Known rejection preserves
queued fallback; uncertain delivery is deliberately held to prevent duplicate
side effects. Official contract:
https://learn.chatgpt.com/docs/app-server#steer-an-active-turn.

### Implementation control results (2026-10-10)

The queue-only control used unchanged production source in the isolated
`codex-663-steering-baseline` workbench. Its compiled oracle failed with
accepted=0, override=0, terminals=1 and no `turn/steer` request. The treatment
passes the same oracle: one exact correction accepted, OVERRIDE in the first
turn, one `turn/start` and one `turn/steer`. Both run a pinned local executable,
not a vendor/model process. The trace is captured at the receiving fixture;
the reply shape alone is not the treatment witness.

| Criterion | Actual evidence and verdict |
|---|---|
| 1. Active-turn delivery discrimination | PASS: compiled queue-only RED, restored transport GREEN, exact thread/turn/message/text checked by receiving process; no second start. |
| 2. Identified acceptance | PASS at the Go boundary: matching acknowledgement only; wrong/malformed/duplicate responses discriminate. Desktop exact-bubble and legacy compatibility checks await the mandatory Swift gate below. |
| 3. Queue fallback/order | PASS: explicit rejection becomes exactly one second turn; completion-before-steer allows no write or one rejected write, then exactly one queued turn; two corrections accepted in one active turn; ordinary sends remain queued. |
| 4. Uncertain delivery | PASS: disconnect, wrong/malformed acknowledgement, actual production 20-second RPC timeout, and Stop after the receiving trace proves the write each produce one identified held failure with no false acceptance or automatic replay. |
| 5. Privacy/active controls | PASS: sensitive correction is blocked before RPC, absent from receiver trace, and does not finish the active turn; approval-clock messages and deny reply complete normally; Stop cancels the pending RPC. Existing queue bounds remain unchanged, plus per-turn steering is capped at 64 requests/16 MiB. |
| 6. Compatibility | PASS at the Go boundary: watched capability positive; old client, Plan, full-auto, unattended and agent-marker negatives; text/ID/image/command/roadmap eligibility controls. Desktop payload and exact/foreign/duplicate acknowledgement controls await Swift. |
| 7. Integration/transaction | Real CLI pinned-fixture case PASS with matching acknowledgement and natural CLI exit; race suite PASS including production timeout (22.942 seconds). Full uncached Go: 9,016 PASS/20 named SKIP/0 FAIL, 135 packages PASS; full CLI 46.114 seconds, agents 76.603 seconds, e2e 67.566 seconds. Vet/build PASS. Mandatory full Swift hook, normal commit/land and installed identity remain PENDING in this pre-transaction record. |

Retained instrument negatives: the first baseline fixture omitted Codex's
approval-clock RPCs and hung; its owned test process was stopped and that run
is INVALID, not the qualifying RED. The first Stop fixture waited for a
notification that the RPC reader backlogs while awaiting acknowledgement;
it did not deliver Stop. The completed-turn fixture initially accepted an
impossible late steer. Those controls were corrected before counting their
verdicts. The first CLI fixture recursively entered TestMain's CLI build under
an empty home and timed out; the explicit pinned-provider child now bypasses
that build, while normal suite setup is unchanged. These were fixture defects,
not evidence of product defects or successful real steering.

Saved race/full-Go/vet/build logs are in the local private
`commandem-663-steering.IXZsqG` evidence directory; the qualifying early RED and
fixture corrections also remain in tool outputs and the baseline workbench.
The full-Go JSONL contains every package terminal; its external tool session
receipt was unavailable after the user status follow-up, so no separate outer
exit receipt is claimed for that invocation. All package verdicts are PASS or
the existing no-test skips, with no failed test/package event.

Effect qualified so far: Commandem's integration can deliver and acknowledge
an identified correction in the same active turn, and can distinguish queued
fallback from unknown delivery. Actual model uptake, comparative latency,
already-running owner chats, and installed acceptance are NOT claimed here.
Existing permission modes and positional Claude behavior are not broadened.

### Source acceptance checkpoint

The full, unfiltered normal Swift pre-commit hook PASSED, as did every
applicable normal Go/format/privacy/roadmap/workbench hook. Source commit
`945da09131c25b3de820256b1d2cc89d0a516661` was landed normally onto the whole
current main; primary and workbench were clean/equal. Every owned code/test
file and this design's pre-acceptance body remained byte-exact through land.
The incoming handbook/doc unit was preserved, not cherry-picked around.

A post-gate check on the same compiled source executed all five
`CodexSteeringTests`: five PASS/zero FAIL, natural exit zero. That closes the
desktop portions of criteria 2 and 6: exact/foreign/duplicate acknowledgement,
advertised plain manual busy-send eligibility, old/other-provider exclusion,
and unknown delivery staying outside the automatic retry queue. Existing
legacy desktop behavior was also covered by the full mandatory Swift suite.
Criteria 1-7 now PASS at the bounded source/integration level. The normal hook
success log, actual commit/land exits, exact source pins and focused desktop
log are retained in the same private evidence directory.

Bounded implementation task `t-05fd9efb` is complete; comparative real-account
measurement `t-ccb193e2` and the whole Mission remain open. Normal source-bound
installation is started separately, with the kill opt-in explicitly removed
and the running owner's app left alone. This checkpoint certifies source
acceptance, not installed runtime uptake. An already-running old app/proxy
does not gain the feature in place. Plan/full-auto/unattended exec transports
retain queued behavior; permission settings are not silently changed.

### Installed checkpoint

The normal source-bound installer completed for source `945da091` as desktop
build **3505**; the installed universal Go CLI reports
`v1.1.0-3505-g945da0913`. The bundle's `CommandemGitCommit` and the worker's
last-installed stamp both match the full source commit. Strict deep signature
verification passed, the app is ARM64, and the CLI has ARM64/x86_64 slices.
The installed app's existing PID and birth were identical before/after the
no-kill replacement. No restart or provider call was used for acceptance.

Concurrent shared-gesture packaging was explicitly reconciled: its older
prepared Commandem artifacts were not substituted for this source; that lane
confirmed preservation of the newer CLI and adoption of this app delivery.
The release build log is retained as `installed-build.log` in the same private
evidence root, alongside the before/after process observations. No own compiler
or test process remains. Relaunching and starting a fresh Codex chat process
activates the update; a running old app/proxy remains unchanged. Actual model
uptake and comparative measurement still remain unmeasured/open.

## Historical research record (pre-implementation)

The source anchors and absence claims below describe the dated research
baseline, not the implementation above. Preserve them as the causal history.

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

## Addendum 2026-10-07: bounded real comparative trials (task `t-ccb193e2`)

Mission 663 task "Measure comparative real-session receipt, startup and
active-turn uptake with owner-approved bounded quota". This session ran a
small (single-digit), real, quota-consuming sample, not a fix, per that
task's own scope. Six real turns total: three Claude, three Codex. `commandem
pressure` ran before every trial; every load figure below is reported
alongside its number, per instruction.

### Methodology and an incidental finding it surfaced

The first attempt targeted this very workbench's own registered project
(`Commandem-claude-663measure`) and failed closed with a busy-lock error: this
autopilot run already holds that project's per-project agent lock under task
`autopilot`, and `chat` vs. `autopilot` is a mixed (not all-chat) case, which
`internal/agents/lock.go`'s policy correctly refuses rather than letting an
unattended write race a live chat probe. Reading `agents.lock` directly during
triage surfaced an unrelated, out-of-scope bug worth flagging for a future fix
mission: the lock holder's `task` field for several concurrent autopilot runs
(this one included) held the ENTIRE goal/system-prompt text verbatim
(14,000-14,700+ characters each), not a short label like `autopilot`. That
blob is what rendered inside the `ErrBusy` message. Not fixed here (task 1 is
measurement-only); noted for whoever next touches `lock.go`'s task-label
plumbing.

To avoid colliding with concurrent sibling sessions' live locks on real dev
projects, trials ran against a freshly scaffolded, otherwise-idle `blank`
workspace project (`m663-scratch` at `/tmp/m663-scratch`, created via
`commandem new m663-scratch --template blank`), registered only for this
session and unregistered afterward (see Cleanup). Each trial sent one fresh
(`--resume` unset) turn with the identical trivial prompt `"Reply with exactly
the single word: OK. Do not use any tools."`, chosen to avoid any tool-call /
approval branch so a single real turn could not hang waiting on an approval
decision nobody could supply.

A second structural fact, confirmed by source and by this process's own
environment before spending any trial: the WATCHED, GATED Codex transport
(`internal/agents/codexapproval.go`'s `runCodexApprovalTurn`, the one transport
with any notion of an active, steerable turn) is categorically unreachable
from this measurement session. `CodexApprovalEnabled` requires
`os.Getenv("COMMANDEM_AGENT_RUN") != "1"`, and this autopilot run's own
environment carries `COMMANDEM_AGENT_RUN=1` (confirmed via `env`) -- the same
marker the agent runtime doctrine says is set on every unattended child by
design, so that an approval gate is never armed with no human present to
answer it. Passing `--approve` on the `chat` invocation therefore cannot change
transport here; it would silently still take the noninteractive `exec`/`exec
resume` path. So every Codex trial below necessarily measures that unwatched
path, not the one the steering fix would touch -- this is the single biggest
caveat on everything that follows, and it is a hard, by-design block, not a
missed flag.

Also confirmed directly from source before trusting any timing: the
`COMMANDEM_CHAT_TIMING` phase-log hook (`tlog` in `internal/agents/chat.go`) is
CLAUDE-ONLY. `ChatViaAgent` (`internal/agents/agentproxy.go`, Codex/Gemini's
proxy) has no equivalent instrumentation anywhere in its turn path (grepped for
`tlog`/`COMMANDEM_CHAT_TIMING`/local `time.Since` call sites; none exist). So
"using existing timing hooks" is necessarily asymmetric: Claude trials carry a
millisecond-resolution local phase log down to the `ready` event; Codex trials
have only the NDJSON `ChatEvent.ts` fields, which are second-resolution, plus
this session's own wall-clock bracketing of the whole subprocess.

### Data (six trials, `m663-scratch`, identical prompt, fresh session each)

Claude (`--agent claude`, default mode, default/persistent stream-json proxy):

| # | load/core (pre-trial) | local ready (tlog) | hello&rarr;session | session&rarr;first content | session&rarr;result | total wall | cost | prompt/out tokens |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 | 0.514 | 44ms | +1s | +1s | +1s | 1.806s | $0.0752 | 19370 / 4 |
| 2 | 0.540 | 45ms | +0s | +2s | +2s | 3.024s | $0.0649 | 19706 / 4 |
| 3 | 0.555 | 62ms | +1s | +1s | +1s | 2.319s | $0.0040 | 19370 / 4 |

Codex (`--agent codex`, default mode -- the unwatched `exec`/`exec resume`
path; `--approve` was not attempted since it is a no-op under
`COMMANDEM_AGENT_RUN=1`, see above):

| # | load/core (pre-trial) | local ready (tlog) | hello&rarr;session | session&rarr;first content | session&rarr;result | total wall | prompt/out tokens |
|---|---:|---:|---:|---:|---:|---:|---:|
| 1 | 0.534 | n/a (no hook exists) | +0s | +4s | +4s | 4.523s | 16809 / 5 |
| 2 | 0.543 | n/a | +1s | +2s | +2s | 4.218s | 16809 / 5 |
| 3 | 0.506 | n/a | +1s | +2s | +2s | 4.007s | 16809 / 5 |

All six load/core readings are <=0.555, under the 0.6 confound threshold
stated in the task; none of these six trials are confounded by ambient load.
(The very first `commandem pressure` check of this session, taken before the
methodology pivot above and before any trial was dispatched, read 0.819/core;
it gated nothing and is not one of the six.) The whole six-trial run spanned
real wall-clock `2026-10-07T06:18:49Z` to `~06:20:18Z`, about 90 seconds.

Descriptive summary, n=3 per arm: Claude total wall mean 2.383s (median
2.319s); Codex total wall mean 4.249s (median 4.218s) -- Codex's unwatched path
ran roughly 1.4-2.5x Claude's end-to-end wall time in this sample. Claude's
local startup (process entry to `ready`, i.e. before any model work starts) is
consistently under 65ms; Codex has no comparable instrumented boundary, so
nothing here distinguishes Codex child-process/handshake startup from
provider response time -- the entire `hello`-to-`result` span is one
unresolved block for Codex, versus Claude's finer phase breakdown.

### What this does and does not establish

- CONFIRMED (this session, n=3 per arm, one host, one ~90s window, one
  trivial no-tool prompt): directionally, Codex's unwatched exec path took
  longer end to end than Claude's persistent stream-json path for a matched,
  uncomplicated single-turn exchange, under matched sub-0.6 load/core. This is
  consistent in DIRECTION with the owner's complaint and with the existing
  journal data's direction, but the magnitude here (low single-digit seconds)
  is far smaller than the journal's multi-minute/hour tail -- that tail most
  likely reflects cross-session queue wait this isolated sample does not
  contain, not a property of a single clean turn.
- NOT ESTABLISHED: whether the observed Codex-vs-Claude gap is dominated by
  per-turn child-process creation (Codex's unwatched path spawns a fresh `exec`
  child per turn; Claude's proxy holds one persistent child for the whole
  chat), provider-side generation time, or something else -- no instrument
  here splits those phases for Codex.
- NOT ESTABLISHED: anything about the WATCHED app-server/`turn/steer` path's
  startup, receipt, or uptake latency. It is structurally unreachable from an
  unattended session (see above); every number here is the unwatched path.
- NOT MEASURED AT ALL: active-turn uptake (the third thing this task named).
  A real mid-turn-correction trial needs a turn that is reliably still running
  when the follow-up is sent -- on Claude that means a tool-use turn with a
  measurable in-flight window (e.g. a deliberately slow tool call) plus a
  timed second stdin write via a FIFO/coprocess harness that does not exist
  yet; on Codex it needs the watched transport, which this session cannot
  reach at all. Building and trusting a new mid-turn-injection harness is
  itself exactly the kind of instrument the standing "validate an experiment
  on a sample before the full run" directive governs (write pass/fail
  criteria and a discriminating control first, get owner go-ahead before
  spending trials) -- improvising one inside this bounded six-trial session,
  without that preregistration step, would be the same mistake that directive
  exists to prevent. So this dimension is left honestly unmeasured rather than
  approximated.

### Graded causal go/no-go decision for a future fix mission

**NO-GO on treating this session's data as the trigger for the `turn/steer`
implementation mission.** The latency gap this sample measured lives entirely
in the UNWATCHED exec/exec-resume transport. The `turn/steer` fix (sized in the
2026-10-06 addendum above) changes behavior only on the WATCHED app-server
transport, and specifically changes whether a mid-turn follow-up is delivered
into the active turn versus queued after it -- a different mechanism than
"how long does one full unwatched turn take end to end." A faster unwatched
path would not by itself change anything about `turn/steer`; a `turn/steer`
implementation would not by itself change anything measured here. The two are
not the same bottleneck, so this data cannot certify or refute the fix.

The 2026-10-06 implementability verdict stands on its own evidence (source
trace of the RPC owner already holding `sid`/`turnID`/open stdin, the existing
mid-turn `rpc()` precedent, the Swift render path already existing) and does
not need this session's timing numbers to proceed to sizing/scheduling. What
this session adds is: (1) confirmatory, small-sample, directionally-consistent
wall-clock color on the unwatched path, explicitly not the path the fix
touches; (2) a newly-confirmed hard blocker that the REMAINING open measurement
(watched-path receipt/uptake, and any active-turn uptake trial at all) cannot
be completed by an unattended run, by design (`COMMANDEM_AGENT_RUN=1`), so it
needs a human-attended session -- either the owner running a few `commandem
chat <project> --agent codex --approve` turns themselves and comparing against
Claude, or a dedicated fake-provider discrimination harness (the design doc's
own "small future discrimination protocol" section, still not run, still
needing its own preregistration + owner go-ahead before spending further real
quota).

**Recommendation:** keep `t-ccb193e2` open rather than marking it done. This
session closes its startup/receipt-on-the-unwatched-path slice with real,
bounded data; the watched-path and active-turn-uptake slices remain, and need
an attended session (not another unattended autopilot run) to measure at all.

### Cleanup

The scratch project was unregistered (`commandem remove m663-scratch`) and its
working directory and Claude session artifacts were deleted after data
collection; nothing from this session's measurement apparatus was left
registered on the host.
