---
mission_id: m-39ccb961
---
# Phase 516 — A first-class Mobile Settings destination

## Trigger and evidence

The physical iPhone setup exposed a discovery problem: pairing exists under
**System**, alongside launch behavior, settings files, backups, integrations,
and reset controls. The owner found it only after being told the exact path.
Pairing is a primary onboarding and recovery action, so the information
architecture should name it directly.

## Change

- Add **Mobile** as a top-level Settings sidebar destination with an iPhone
  symbol, placed near Chat and Audio.
- Move the existing `PairingSection` there. Keep one implementation and one
  source of paired-device state; do not leave a duplicate under System.
- Add search terms for phone, iPhone, iOS, QR, pairing, remote access, and
  devices so Settings search routes to Mobile.
- Present the section as **Connect your iPhone** and retain device refresh and
  revocation below it.

## Acceptance

The stable Settings-destination test includes Mobile, a scripted Settings
fixture shows the destination and pairing controls without clipping, and the
existing Settings-generated QR completes a physical Camera-to-status pairing
on the signed iPhone build.
