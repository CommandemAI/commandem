# Design: investigate Codex mid-turn steering (why it's less responsive than Claude)

## Trigger
Owner: "why is codex so much less responsive to new messages? it doesn't
have steering like claude?"

## What's established already (CLAUDE.md, "Multi-agent chat proxy")
Claude's chat proxy holds one persistent `--input-format stream-json`
process; a second stdin message mid-turn is auto-queued as the next turn
(documented, `reference_claude_midturn_stdin_autoqueue` memory) — this is
the "steering" feel: you can type again before the current turn finishes
and it's accepted, just deferred.

Codex (and Gemini's unwatched path) use the RESUME-PER-TURN model instead:
each turn is a fresh, short-lived `codex exec resume` invocation chained
by session id (`ChatViaAgent` + `TurnAgent`, `internal/agents/
agentproxy.go`). There is structurally no live process holding open stdin
mid-turn to queue a message into — a message sent while a turn is running
has nowhere to land until that turn's process exits and a new one spawns.
This is very likely the actual mechanism behind the owner's observation,
not a bug — but it needs confirming, not assuming (per the causal-design
directive: name the mechanism, don't guess).

## Investigation tasks (research only, this mission does not ship a fix)
1. Confirm from `internal/agents/agentproxy.go` + `ChatViaAgent`: is there
   truly no in-flight write path during an active `codex exec resume`
   call, or does codex-cli's `--json` stream accept a second input on the
   same stdin before it exits? (Check actual codex-cli behavior, not just
   assume from the architecture doc — the project's own doctrine: CLI
   stream formats are external contracts, re-verify against the live
   version.)
2. Check whether `codex exec` supports a long-lived/server mode (codex-cli
   has had `codex mcp`/app-server modes in some versions) that WOULD
   support mid-turn input, which would mean the resume-per-turn choice is
   a design decision, not a hard limitation — worth knowing which.
3. Quantify "less responsive": is it (a) a message literally can't be
   delivered until the turn ends (data point: time-to-acceptance), or (b)
   messages ARE accepted but something else about per-turn spawn latency
   (process startup, context reload) makes EVERY turn feel slower, which
   would be a different problem with a different fix?
4. Compare against the EXISTING `steer` verb (phase 381, for autopilot
   runs) — it stages an operator note the run consumes on its NEXT turn
   rather than claiming live mid-turn injection, and is explicitly
   documented as not a live channel. Is interactive `chat --agent codex`
   already effectively doing the same thing (queue-for-next-turn) and the
   owner's complaint is really about the DELAY until "next turn" (an
   entire process respawn) vs. Claude's cheaper same-process requeue?

## Candidate fix directions (NOT yet designed, pending investigation results)
- If codex-cli has no live mid-turn channel: build an explicit "queued,
  will apply after this turn" UI affordance (so the delay is visible and
  expected, like `steer`'s model), rather than trying to fake immediacy.
- If codex-cli DOES support a server/long-lived mode: a follow-up mission
  to move `ChatViaAgent`'s codex path onto it, closing the gap for real.

## Tasks
1. Read current codex-cli docs/changelog for server/long-lived exec modes.
2. Trace `internal/agents/agentproxy.go`'s codex turn lifecycle precisely;
   confirm no live stdin window exists today.
3. Measure actual message-to-next-turn-start latency on a real codex
   session vs. claude's same-process requeue latency.
4. Write up findings as a decision doc: is this fixable now, or is it
   gated on an upstream codex-cli capability? Hand findings back to the
   owner before any implementation mission is created.
