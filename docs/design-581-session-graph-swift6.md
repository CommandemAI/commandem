---
mission_id: m-c2fca112
---
# Mission 581 — Swift 6-safe session graph layout

Status: implemented and verified 2026-09-26

## Trigger and evidence

The canonical optimized build reports that `SessionGraphCanvas.layout` is
main-actor isolated but called from `Task.detached`. The compiler states that
this warning becomes an error in Swift 6 language mode. The method is already
documented as a deterministic force-layout calculation and touches no view,
actor, or shared mutable state; its isolation came implicitly from being a
static member of a SwiftUI `View`.

## Change

Declare the pure layout function `nonisolated` and make its node and edge
inputs `Sendable`. Keep the small-graph synchronous path and large-graph
detached path unchanged. Remove the adjacent immutable-variable warnings so
the affected loop is honest about its mutation boundary.

## Verification

1. A test invokes layout through `Task.detached`.
2. Repeated calls return identical positions for identical input.
3. Every returned point remains inside the requested canvas.
4. Focused graph tests and an optimized build pass without the actor-isolated
   layout diagnostic.

## Claim boundary

This makes the existing calculation concurrency-correct. It does not change
the graph algorithm, node cap, animation, or visual geometry.
