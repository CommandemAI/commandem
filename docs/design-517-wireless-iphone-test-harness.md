---
mission_id: m-8381d003
---
# Phase 517 — Wireless physical-iPhone test harness

## Trigger and evidence

Physical mobile acceptance repeatedly stopped while the iPhone was unplugged.
The test commands treated a cable as the device connection even though Xcode's
CoreDevice registry already reports the paired phone with
`transportType=localNetwork`, a connected developer tunnel, Developer Mode
enabled, and an eligible `xcodebuild` destination.

Apple's supported boundary is a device paired with the Mac: after that pairing,
Xcode can run the app over Wi-Fi or another network connection. The harness
should consume that existing Xcode/CoreDevice capability rather than implement
its own device transport.

## Design

- Discover connected, paired, physical iOS devices from `xcrun devicectl list
  devices --json-output`. Do not commit a device name, serial number, UDID, or
  Team ID.
- Select the only eligible phone automatically. When several are eligible,
  require `IOS_DEVICE` to name a device, UDID, or CoreDevice identifier.
- Pass the discovered physical-device UDID to `xcodebuild`; CoreDevice chooses
  the available local-network or cable transport. A cable therefore remains an
  automatic fallback rather than a separate code path.
- Expose status, build, full XCTest, install, launch, and screenshot actions.
  Status names the active transport and tunnel state so a failed wireless run
  explains itself before spending build time.
- Preserve the locally configured signing team in the generated, gitignored
  Xcode project. The physical lane does not regenerate that project because
  regeneration would erase the user's local Team selection.

## Acceptance

- Parser tests prove simulator exclusion, physical-device selection, legacy
  CoreDevice compatibility, and explicit selection when multiple phones exist.
- Live status detects the paired phone over `localNetwork` without using a
  committed identifier.
- `xcodebuild -showdestinations` contains the dynamically discovered UDID.
- The README explains the one-time cable/trust/Developer Mode pairing and the
  cable-free steady-state commands.
