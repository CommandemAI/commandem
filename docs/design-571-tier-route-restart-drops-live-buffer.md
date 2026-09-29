---
mission_id: m-b8e348b0
---
# Mission 571: keep replay behind the restart boundary

Status: implemented and regression-tested on 2026-09-29. The earlier
`commitLive()` hypothesis was refuted before implementation; this document
replaces it with the mechanism proven by the same incident's raw records.

## Trigger

At 06:37 local, the owner sent the one-word reply `Both` after a long Claude
analysis. Commandem's tier router moved the next turn from Opus to Sonnet and
restarted the proxy on the same Claude session. The analysis and its choices
then appeared to disappear from the pane.

Two symptoms were initially conflated:

1. Did the new model lose the conversation?
2. Why did the visible transcript move away from its newest rows?

The raw provider transcript and Commandem trace answer them separately.

## Provider continuity was preserved

The Claude JSONL record for the switched turn is parented directly to the full
4,844-character analysis. The resumed Sonnet turn immediately inspected the
two experiments selected by `Both`. At 06:38:15, while that turn was still
running, the owner sent a newer message asking Claude to inspect a screenshot.
Claude Code stored it as a `queued_command` and marked it
`absorbed_mid_turn`; Claude then pivoted to the screenshot.

So this incident is not evidence that Sonnet forgot the Opus context. The
provider continuation worked and the apparent subject change was live steering.

## Refuted hypothesis

The first design claimed `routeTierTurn` called `stop()` without first folding
`liveBuf` into `messages`, and proposed another `commitLive()` immediately
before that call.

Source history disproves it. `CommandemChat.stop()` has called `commitLive()`
before caching or teardown since commit `ff0b5e04` on 2026-07-18. Every
`routeTierTurn` call to `stop()` already receives that ordering guarantee. The
proposed extra call would be a no-op, and a test that only places a row in
`liveBuf` before `stop()` would already pass on the affected build.

This correction matters because the project requires fixes to follow convicted
mechanisms. A plausible call-site difference was not the cause.

## Proven display mechanism

The live trace recorded:

```
KEPT-ACROSS-RESTART Commandem ... msgs=92 .../CommandemChat.swift:2298
KEPT-ON-CONTINUE   Commandem shown=165 replay=3 .../CommandemChat.swift:2298
```

The 73-row increase occurred before the `ready` reconciliation boundary.
`message` and `tool` history normally stay in `historyBuffer` until `ready`,
but three historical control-event handlers violated that contract:

- `thinking` called `flushHistory()` before appending its historical row;
- `confirm` called `flushHistory()` even when the confirmation was historical
  and would not be presented;
- `plan` did the same for a historical plan card.

Each replayed control event could therefore append the accumulated old history
to the already visible live transcript. The old rows landed after the newest
answer and moved the viewport away from it. When `ready` arrived,
`continuingLiveSession` correctly kept the on-screen transcript, but by then it
had already been polluted: `shown=165` rather than the 92-row authoritative
preload. This also explains why the analysis remained intact in Claude's JSONL
while appearing absent in Commandem.

## Change

Historical thinking, confirm, and plan events no longer call `flushHistory()`.
Thinking rows remain in `historyBuffer`; historical confirmation and plan cards
remain inert. Live events keep the existing flush-before-live ordering.
`ready` remains the only point that reconciles a resumed replay with a kept
same-session transcript.

The regression constructs the field shape directly through the real event
decoder:

1. seed an authoritative live transcript;
2. prepare a same-session restart;
3. feed historical message, thinking, confirmation, and plan events;
4. assert no historical row reached `messages` before `ready`;
5. feed `ready` and assert the live transcript stayed byte-for-byte unchanged.

The test failed on the prior code with:

```
[live0, live1, live2, old replay, old thought]
```

and passes after the event-boundary fix with exactly the three live rows.

## Limits and remaining work

This fix convicts and closes the 92-to-165 growth seen in the 2026-09-29
tier-route incident. It does not claim that every older Mission 571 restart has
the same mechanism. In particular, the original 2026-09-25 double restart
within 14 seconds still needs its own call-site evidence if it occurs again.

The addressed `commandem announce` handoff is also separate. The handoff was
durably recorded on Mission 571, but the live Codex pane did not visibly surface
it before the owner pasted it. `announce` currently deletes each staged record
after the app chooses delivered/drafted/skipped without a durable outcome
receipt, so the sender and recipient cannot distinguish those states later.
That delivery-observability gap belongs to the addressed-announce Mission, not
this transcript reconciliation fix.

## Follow-up: generated recovery seeds stay out of visible history

Trigger: the owner's 02:58 screenshot showed a giant right-aligned blue user
bubble beginning with the exact `reseed.Compose` header and ending at
`--- END RECOVERED CONTEXT ---`. The compact `Restored N fact(s)…` system note
was also present and already conveyed the intended visible fact.

Evidence and mechanism: Commandem deliberately prepends that generated block
to the next provider turn after compaction, but provider transcripts persist the
combined seed and user text. Codex, Gemini, and local resume replay copied their
history messages verbatim in `agentproxy.go`; Claude remapped the same persisted
user record in `replayHistory`. The Swift reconcile path then correctly treated
the resulting historical event as an ordinary user message. Alignment only made
the leak conspicuous; the missing display projection was the cause.

Change: `internal/reseed` now owns an exact framing parser shared by every
history surface. It removes only a leading block with one of Commandem's exact
generated headers and a complete closing delimiter, preserving the actual user
suffix byte-for-byte. Embedded, incomplete, and user-authored lookalikes remain
unchanged. Desktop Claude, Codex, Gemini, and local replay apply that parser only
to historical user events; the web transcript projection does the same. A
seed-only record produces no user bubble. Canonical provider history and model
context remain untouched, and the compact `Restored N fact(s)…` system note
still renders.

Effect and confidence: the exact Compose fixture now replays as only `Both`,
and a seed-only fixture produces no visible row. Focused tests cover the shared
parser, Codex desktop resume, Claude desktop replay, and the web Claude
transcript. Confidence is high for the observed generated formats and all four
readable providers. This deliberately does not attempt fuzzy Markdown cleanup
or modify live user turns, tier routing, replay reconciliation, or transcript
storage.
