---
mission_id: m-c57d484f
---
# Mission 582 — Swift 6-safe notification constants

Status: implemented and verified 2026-09-26

## Trigger and evidence

Canonical compilation reports that the notification store's poll cadence and
background-PR policy constants are main-actor isolated while their tests read
them from nonisolated XCTest autoclosures. The compiler states these warnings
become errors in Swift 6 mode. The values are immutable `Sendable` metadata;
they do not read or mutate the observable store.

## Change

Declare only `pollInterval`, `backgroundPollInterval`, and
`backgroundIncludesPRs` as `nonisolated`. Keep the observable store and all of
its mutable notification state on `MainActor`.

## Verification

1. Existing cadence and background-PR policy tests pass.
2. A retained compiler log contains none of the three actor-isolation
   diagnostics.
3. The complete Swift suite passes before landing.

## Claim boundary

This removes isolation from immutable configuration only. It does not change
poll timing, inbox fan-out, delivery behavior, or store ownership.
