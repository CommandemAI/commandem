---
mission_id: m-f59c9821
---
# Mission 579 — Outpost provider readiness

Status: implementation in progress

## Trigger and evidence

The paired Outpost rehearsal became reachable at `127.0.0.1:7375` after its
host route was corrected. `commandem fleet --json` consequently reported
`reachable: true`, but the node's latest run had already failed because its
Claude credential was expired. A new remote enqueue would therefore be
accepted and fail only after the runner picked it up.

## Mechanism

Fleet reachability currently means only that an authenticated `/api/queue`
request succeeded. It says nothing about whether the provider CLI on that node
can run. The queue already contains durable terminal evidence, but the node
does not reduce that evidence into a readiness state and the Mac does not check
it before dispatch.

## Design

The node adds an additive `readiness` object to `/api/queue`:

- `unknown`: no terminal evidence establishes provider readiness.
- `ready`: the newest relevant terminal evidence is a successful run or
  completion receipt.
- `blocked`: the newest relevant terminal evidence is a provider
  authentication failure and no later success has cleared it.

The evidence reducer emits only a bounded classification, provider name,
observation time, and generic reason. It does not copy raw provider output into
the fleet surface. HTTP reachability remains separate.

The Mac decodes this object, shows it in `commandem fleet` text and JSON, and
performs a queue preflight before remote enqueue. It refuses dispatch only for
`blocked`; `unknown` remains usable because absence of evidence is not failure.
A repaired credential clears the block when a later successful run or receipt
is recorded.

Status polling never invokes a provider CLI and therefore cannot spend tokens,
open a login flow, or turn provider availability into a fleet-list latency
dependency.

## Verification contract

1. A newer authentication failure reduces to `blocked`.
2. A later success clears it to `ready`.
3. Empty or unrelated failure evidence remains `unknown`.
4. `/api/queue` carries the additive state.
5. Remote enqueue performs no POST when readiness is `blocked` and continues
   for `ready` or `unknown`.
6. Fleet text and JSON distinguish reachable from runnable.

## Field boundary

This fixes the dispatch failure mode discovered by the rehearsal. It does not
complete Mission 506's second-machine field verification: the current node is
on the same Mac and its Claude credential remains expired. That task closes
only after a paired node returns a successful remote-run receipt.
