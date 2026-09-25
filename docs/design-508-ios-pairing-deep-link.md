---
mission_id: m-ada19061
---
# iOS pairing deep link

## Trigger and evidence

During the phase 349 physical-device check, scanning Commandem's pairing QR
with the iPhone Camera produced no visible action. The Mac pairing ledger stayed
armed with zero failures, proving that no `/api/pair` request reached the
server. The QR payload uses `commandem://pair`, while `ios/project.yml` declares
no `CFBundleURLTypes`. The source comment saying the scheme is registered is
therefore stale.

## Mechanism

iOS can hand a custom-scheme QR from Camera to an app only when the app declares
the scheme. Commandem also needs an `onOpenURL` receiver to parse the payload,
exchange its one-time code, and surface failure. The existing in-app scanner
calls the exchange directly, so it does not cover the Camera route.

## Change

1. Register the `commandem` URL scheme in the generated iOS Info.plist.
2. Route incoming URLs through the existing strict `PairingPayload` parser and
   `CommandemAPI.pair` exchange.
3. Show pairing progress and failure on the setup screen. Ignore unrelated or
   malformed deep links without changing the saved connection.
4. Keep the in-app scanner as the primary route and share the same exchange
   state so both paths have identical feedback.

## Verification

- A generated-project assertion proves the Info.plist registers `commandem`.
- Unit tests pin strict URL parsing and the deep-link state transition seam.
- The complete SwiftPM and iPhone 16 simulator suites pass.
- Phase 349 remains open until a real iPhone opens the Camera link, loads
  status, sends one chat turn, and completes one approval decision.

## Limits and rollback

Registration makes the app eligible to receive the URL; a physical scan is the
only proof that Camera presents and opens it. Removing `CFBundleURLTypes` and
the `onOpenURL` receiver restores the prior in-app-scanner-only behavior.
