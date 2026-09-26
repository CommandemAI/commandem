---
mission_id: m-5aed8305
---
# Mission 154 — Siri and Shortcuts

## Trigger and evidence

Commandem already registers attention-count, fleet-status, and open-project App
Intents, but the roadmap promises approvals and queue reads that do not exist.
The shipped intents also have no linked design, so their authority boundary and
Team ID verification requirement are easy to lose.

The Go core already owns the relevant cross-project truth through `inbox
--json` and `queue --json`. Reusing those contracts avoids another Swift copy
of urgency, approval, or run-phase logic.

## Authority boundary

Siri and Shortcuts may read status and dispatch ordinary navigation or
attention-management actions. They must never approve a tool, approve an agent
plan, lift a policy, or start arbitrary execution. Voice recognition is not
proof that the owner is at the gate.

Mutating intents require an explicit App Intents confirmation prompt and may
only expose the existing `open`, `ack`, `snooze`, and global `kill` verbs. This
Mission introduces no new backend authority.

## Slices

- [x] Register attention count, cached fleet status, and open-project intents
      with setup-free App Shortcut phrases.
- [ ] Read the bounded unified review inbox through the Go core and return a
      short spoken count/category summary.
- [ ] Read the bounded run queue through the Go core and return a short spoken
      active/waiting/failed summary.
- [ ] Add confirmed open, acknowledge, snooze, and stop dispatch intents.
- [ ] Replace the legacy cached fleet bucketing copy with a Go-owned summary
      without making Siri fail when the CLI is temporarily unavailable.
- [ ] Sign with the real Team ID and verify Siri discovery plus one physical
      spoken round trip; ad-hoc signing is not sufficient evidence.

## Failure and privacy contract

Read intents use a short subprocess timeout and return a useful unavailable
message when the CLI cannot be found, times out, fails, or returns malformed
JSON. Spoken output names at most three projects and never reads task bodies,
errors, prompts, paths, account names, or tool arguments aloud.

## Verification

Pure tests pin CLI discovery, malformed/failure fallbacks, count grammar,
category grouping, terminal versus active queue phases, and the three-name
privacy bound. The full Swift suite and an App Intents build must pass. Actual
Siri discovery remains a signed-device gate and cannot be claimed from unit
tests or an ad-hoc build.
