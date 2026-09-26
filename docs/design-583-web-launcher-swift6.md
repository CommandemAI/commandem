---
mission_id: m-bd8b8e95
---
# Mission 583 — Swift 6-safe supervised web launcher

Status: implemented and verified 2026-09-26

## Trigger and evidence

Canonical test compilation reports that the main-actor `FakeLauncher`
conformance crosses into the nonisolated `WebProcessLauncher` protocol. The
compiler states this becomes an error in Swift 6 mode. The only owner of a
launcher is `WebServerSupervisor`, which is `@MainActor`; start, restore, stop,
and test injection all call the seam there. The protocol already documents
main-actor exit delivery.

## Change

Put the existing ownership rule into the type system by marking
`WebProcessLauncher` as `@MainActor`. Keep process termination delivery on the
main queue and leave the process handle abstraction unchanged.

## Verification

1. Every web supervisor state-machine test passes with the real protocol and
   fake injection seam.
2. A retained compiler log contains no launcher conformance-isolation
   diagnostic.
3. The complete Swift suite passes before landing.

## Claim boundary

This formalizes the actor on which launch is already called. It does not alter
server arguments, token handling, reachability, restoration, or process
lifetime.
