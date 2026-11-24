# Commandem for iOS

A native SwiftUI iPhone/iPad client for the Commandem command center. It's a
**thin client of the Go core's HTTP API** (`commandem web` / `commandem control`) —
no business logic lives here. Attention bucketing, summaries, and suggested
actions are all computed Go-side; the app renders `/api/status` and dispatches
via `/api/dispatch`, exactly the contract the macOS shell has with
`commandem stream`.

This is the same architecture as the menubar app: a rendering shell over the Go
core. It talks to the core over the network (your Mac's LAN/Tailscale address)
rather than shelling a local binary, since a phone can't run the Go binary.

## Tests

`make ios-test` (repo root) runs the logic tests -- wire-contract decode
round-trips against JSON copied from the Go emitters, transcript parsing and
event reduction, RFC3339 edges, demo fixture coherence, and API request
construction (URLProtocol stub) -- in seconds via the SwiftPM harness
(`Package.swift`, macOS, no simulator). Once the iOS platform components are
installed in Xcode, `make ios-test-sim` runs those tests plus the
`CommandemUITests` critical-flow checks in a real simulator. The UI harness
covers first-run recovery, every primary tab, approval persistence, rich chat
rendering, and an Accessibility XXXL layout pass.

The UI-test target uses `commandemUITestApplication()` to set
`OS_ACTIVITY_MODE=disable` only for apps it launches. This suppresses the
injected XCTest accessibility attribute logger that reached Apple's logging
quarantine callback in retained simulator crashes. It does not change normal
app logging. Runner activities, assertions, result bundles and screenshot
attachments remain enabled; app-process unified-log diagnostics are suppressed.
For a bounded logging diagnostic, pass `systemLogging: true` to the helper
to omit this override. Merge additional `launchEnvironment` values rather than
replacing the dictionary, so the test launch policy survives.
The measurements and unfiled report are in
[the Apple Feedback draft](../docs/apple-feedback-xctest-ax-logging.md).

## Demo mode

"Try the demo" on the setup screen explores the whole app with sample data --
no server, nothing leaves the phone (exit from the menu). This is also the App
Review path: commandem iOS is a client for a server only you run (like the Home
Assistant / Plex apps), so reviewers evaluate it via demo mode + review notes.

## What it does (v0.2)

- **Setup**: enter your `commandem web` URL + bearer token (token stored in the
  Keychain), or scan the one-time code from `commandem pair`. Connect validates
  the server and reports an unreachable Mac, revoked token, and dispatch-disabled
  server as distinct states. Settings can save and switch among multiple Macs;
  each profile has its own Keychain credential and live reachability state.
- **Status**: the attention-bucketed cross-project view (Needs attention /
  Active / Idle), pull-to-refresh.
- **Fresh detail + dispatch**: tap a project to refresh its current git state,
  checks, and suggested action independently of the status-list snapshot, then
  Acknowledge / Snooze / Open-in-Claude-on-the-Mac (dispatch needs the server
  started with `--allow-dispatch`). A failed refresh keeps the labeled stale
  snapshot visible.
- **Read conversations**: browse a project's provider sessions and open their
  transcripts from the Chat tab. Assistant turns preserve Markdown and fenced
  code, identify the provider, expose thinking and tool activity on demand,
  make file paths tappable/copyable, and show reported token/cost usage.
- **Continue conversations**: send a text turn into a new or resumed session
  and render the reply as NDJSON events arrive. A stable per-turn idempotency
  key prevents a flaky-link retry from spawning the same turn twice.
- **Steer tool approvals**: when a watched turn asks for permission, the phone
  shows the request and sends Allow once or remembers the exact operation for
  the conversation, project, or all projects through `/api/chat/decision`.
- **Approval inbox**: review live requests from any local agent in one tab and
  send Allow or Deny through the same shared approval registry used by the Mac
  and CLI, with the same duration choices when a reusable pattern is available.
  Stale requests are reconciled and explained in place.
- **Fleet review**: the Fleet tab shows running work and completed receipts;
  receipts with a branch open the server-redacted, size-capped change diff.
- **Roadmaps**: the Roadmap tab shows fleet progress, Now/Next work, task and
  due metadata, recent Mission notes, and per-project Mission drill-downs.
- **Local Comments**: Project, Campaign, and Mission rows open their durable
  local thread. Posts require the phone's revocable paired-device credential,
  stay in Commandem's mode-0600 local store, and never become a Board Message,
  agent turn, or external-tracker write. A failed post leaves the draft intact.

The server-side read, streaming-turn, deduplication, and decision contracts are
covered by hermetic Go integration tests using a fake Claude process. The iOS
logic tests cover the shared wire models and authenticated request construction.
A real-device conversation and approval round-trip is the remaining release
acceptance check; it is tracked separately because a Mac-only test cannot prove
phone networking, background delivery, Keychain state, or the rendered device
interaction. Push notification and approval deep linking remain roadmap work.

## Build & run

```bash
# One-time: the project is GENERATED from project.yml (not committed).
brew install xcodegen
./build.sh                 # xcodegen generate
open Commandem.xcodeproj
# In Xcode: set your Team (Signing & Capabilities) once your $99 Apple
# Developer membership is active, pick a simulator or your iPhone, Run.
```

`./build.sh build` also compiles for the iOS Simulator (needs the matching iOS
simulator runtime installed via Xcode → Settings → Components).

### Physical iPhone over Wi-Fi

The cable is needed only for initial trust and Xcode pairing. In Xcode's Device
Hub, pair the unlocked phone with this Mac, enable Developer Mode on the phone,
and leave wireless connection enabled. After that, keep the Mac and phone on
the same network. Xcode's CoreDevice tunnel chooses Wi-Fi automatically and
uses USB as a fallback if a cable is attached.
[Apple's physical-device guide](https://developer.apple.com/documentation/xcode/running-your-app-on-simulated-or-physical-devices)
describes the supported pairing and run-destination workflow.

The physical-device commands regenerate `Commandem.xcodeproj` from
`project.yml` and pass the sole locally installed Apple Development team only
to `xcodebuild`. No phone name, UDID, serial number, identity name, or Team ID
is stored in the repository.

```bash
# Prove the phone is paired and show whether CoreDevice chose Wi-Fi or USB.
make ios-device-status

# Build, run the unit + UI suites, install, launch, or capture the real phone.
make ios-device-build
make ios-device-test
make ios-device-install
make ios-device-launch
make ios-device-approval-check
make ios-device-screenshot IOS_SCREENSHOT=/tmp/commandem-iphone.png
```

When multiple physical iOS devices are available, select one without changing
the repository: `make ios-device-test IOS_DEVICE='<device name or UDID>'`.
`make ios-device-approval-check` is the one-command Mission 349 handoff: it
selects the sole local Apple Development team without printing identity names,
builds and installs the current app, and opens the physical phone directly on
Review. If more than one signing team exists, pass `IOS_DEVELOPMENT_TEAM`.
The command prepares the live check; the Mission closes only after the owner
sees and answers a real pending approval from that screen.
Project generation preserves the Team selected in the local generated project;
the Team identifier remains inside the gitignored `.xcodeproj` and is never
written to `project.yml` or another committed artifact.
The phone must be awake and unlocked for install, launch, screenshots, and UI
tests. If Wi-Fi discovery fails, reconnect USB once, open Xcode's Device Hub,
and verify the device remains paired; the commands themselves do not require a
different cable-specific mode.

## Server side

On your Mac, run the dashboard the app connects to:

```bash
commandem web --token-file ~/.commandem-token --allow-dispatch
# reachable at http://<tailscale-ip>:7375
```

Transport rules (`Sources/MobileTransport.swift`): the app uses HTTPS by
default and keeps App Transport Security on. When the pairing QR carries
`pin=sha256/<base64>` (the SHA-256 of the Mac certificate's public key), the
app accepts only that key for that Mac, which is how a self-signed certificate
is trusted. Plain `http://` is refused except to a Tailscale address
(`100.64.0.0/10`, `fd7a:115c:a1e0::/48`) or loopback. A LAN address such as
`http://192.168.x.y` no longer connects; use HTTPS or Tailscale.

## Notes

- `Commandem.xcodeproj/` and `build/` are gitignored; `project.yml` is the source
  of truth (regenerate with `xcodegen generate`).
- Roadmap: native approval notifications/deep links are the next remote-parity
  step.
