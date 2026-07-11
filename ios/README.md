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
round-trips against JSON copied from the Go emitters, RFC3339 edges, demo
fixture coherence, API request construction (URLProtocol stub) -- in seconds
via the SwiftPM harness (`Package.swift`, macOS, no simulator). Once the iOS
platform components are installed in Xcode, `make ios-test-sim` runs the SAME
`Tests/` files under a real simulator (the xcodegen `CommandemTests` target).
Doctrine, same as every other layer: a new view/model gets a test case
alongside; "it typechecks" is not evidence.

## Demo mode

"Try the demo" on the setup screen explores the whole app with sample data --
no server, nothing leaves the phone (exit from the menu). This is also the App
Review path: commandem iOS is a client for a server only you run (like the Home
Assistant / Plex apps), so reviewers evaluate it via demo mode + review notes.

## What it does (v0.1)

- **Setup**: enter your `commandem web` URL + bearer token (token stored in the
  Keychain). Connect validates against `/api/status` before saving.
- **Status**: the attention-bucketed cross-project view (Needs attention /
  Active / Idle), pull-to-refresh.
- **Detail + dispatch**: tap a project for its git/checks/suggested-action, and
  Acknowledge / Snooze / Open-in-Claude-on-the-Mac (dispatch needs the server
  started with `--allow-dispatch`).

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

## Server side

On your Mac, run the dashboard the app connects to:

```bash
commandem web --token-file ~/.commandem-token --allow-dispatch
# reachable at http://<mac-lan-or-tailscale-ip>:7375
```

Prefer a Tailscale-serve HTTPS front in practice; the app allows plain HTTP for
LAN/tailnet convenience (`NSAllowsArbitraryLoads`).

## Notes

- `Commandem.xcodeproj/` and `build/` are gitignored; `project.yml` is the source
  of truth (regenerate with `xcodegen generate`).
- Roadmap: web-push notifications, the roadmap board, and richer dispatch are
  the natural next steps (they ride the same HTTP API).
