---
mission_id: m-e0cee781
---
# Mission 584 — Swift 6-safe stream vocabulary

Status: implemented and verified 2026-09-26

## Trigger and evidence

The retained compiler inventory reports that `WireVocabTests` reads
`CommandemStream.handledEvents` from a nonisolated XCTest autoclosure while
`@MainActor` on `CommandemStream` implicitly isolates the static set. The
compiler states this becomes an error in Swift 6 mode. The set is immutable
wire-contract metadata used to compare the production switch vocabulary with
`contract/vocab.json`; it does not access stream or model state.

## Change

Declare only `handledEvents` as `nonisolated`. Keep process ownership, model
updates, decoding, reconnection, and every mutable stream property on
`MainActor`.

## Verification

1. `WireVocabTests` passes against the shared Go/Swift contract fixture.
2. A retained compiler log contains no `handledEvents` actor diagnostic.
3. The complete Swift suite passes before landing.

## Claim boundary

This changes the isolation of immutable metadata only. It does not change the
handled event set, stream switch, transport, or forward-compatibility rules.
