---
mission_id: m-3c1426f2
---
# Phase 512 — Mobile Claude turn envelope

## Trigger and evidence

On the paired physical iPhone, sending a Claude message left the transcript at
the `…` placeholder. A matching live `/api/chat` probe produced no text event
and remained open. Source tracing showed that the web handler sent Claude a
plain line while `agents.Chat` now routes input through `classifyInput`, which
accepts only the structured `{"text":"…"}` user-turn envelope and silently
ignores plain text.

## Mechanism

With `approve=true`, the handler intentionally keeps stdin open for later tool
decisions. Because the initial plain line was discarded, no user turn reached
Claude, no terminal result reached `resultCloser`, and neither side closed the
pipe. The iOS stream remained active with an empty accumulator and rendered its
ambiguous ellipsis placeholder indefinitely.

## Change

- Encode the same structured user-turn envelope for Claude and every other
  provider at the authenticated web boundary.
- Make the hermetic fake-Claude test reject a plain initial line.
- Exercise an approved HTTP turn through a real server and require both the
  assistant message and terminal result before a short deadline.
- Replace the bare ellipsis with a provider-named waiting state so startup is
  self-explanatory even before the first token.

## Acceptance

The focused handler tests, full Go suite, iOS logic tests, and signed physical
build pass. A real phone-originated Claude turn must replace the waiting state
with assistant text and close its stream; that field observation remains the
final acceptance step.
