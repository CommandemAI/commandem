+++
title   = "Native iOS App"
tags  = ["ios", "mobile", "swiftui"]
stack = "swift"
level = "intermediate"
+++
<!-- Starter: a native iOS / iPadOS mobile app (SwiftUI, generated project). -->
Build a native iOS MOBILE APP for **{{project}}** (`{{cwd}}`).

The brief from the user (what it does, primary screens/flows): {{input}}

## Opinions that apply to this project type
- SwiftUI, targeting the current iOS major and one back. Generate the
  Xcode project from a checked-in `project.yml` (XcodeGen) and DO NOT
  commit the .xcodeproj -- it is a merge-conflict generator and encodes
  machine-specific paths. The manifest is the source of truth.
- Verify with `swiftc -typecheck` against the iOS SDK in CI-less
  workflows; a full simulator build needs the matching runtime installed,
  so do not make that the only gate.
- A phone client is a VIEW, not a second brain. If this app fronts an
  existing service, it owns no business logic: it renders state and sends
  intents. Duplicated policy across two languages drifts, and the phone
  always loses.

## Mobile-specific constraints that shape the design
- The network is hostile: assume offline, slow, and interrupted. Every
  fetch has a loading, empty, error, and stale state -- design all four,
  not just the happy path. Cache last-known-good and show it with an
  honest staleness marker rather than a spinner over nothing.
- Secrets belong in the Keychain, never UserDefaults. Tokens must be
  revocable per device.
- Background execution is a privilege with a short leash: assume a task
  is suspended mid-flight and must resume cleanly.
- Touch targets at least 44x44pt, thumb-reachable primary actions, and a
  layout that survives the keyboard, Dynamic Type, and a notch/Dynamic
  Island. Test on the smallest supported device, not just the largest.
- Battery and data are user-visible costs: coalesce polling, back off on
  failure, and never poll a screen the user is not looking at.

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go,
  never one mega-commit at the end.
- Pre-commit hooks from the start: formatter + linter + the test suite.
- A real test suite that runs locally with one command (document it in the
  README); "it compiles" is not a test.
- A `.gitignore` covering build output, env files, and editor litter BEFORE
  the first commit; never commit a secret or an API key (use env vars and
  ship a `.env.example`).
- A README with: what this is, how to run it, how to test it, how to deploy
  it -- written for a stranger.
- Prefer the platform: system frameworks over dependencies; every dep is a
  liability you ship, sign, and update.
- Performance is the budget here (a phone, not a web page -- no Lighthouse):
  launch time, scroll smoothness, and battery/data cost are the numbers.
  Keep decoding, parsing, and disk off the main thread.

## Quality bar for this project type
- Tests for logic and view models from the start; snapshot tests for
  screens across Dynamic Type sizes and both color schemes.
- Accessibility is not optional on mobile: VoiceOver labels on every
  control, Reduce Motion respected, contrast verified in light and dark.
- Launch time and scroll smoothness are features. Keep the main thread
  free of decoding, parsing, and disk reads; measure before optimizing.
- README covering: generate the project, build, run on a simulator, and
  what to configure (endpoint, token) before first launch.
- Be explicit about distribution early (personal device, TestFlight, or
  the App Store) -- it changes signing, entitlements, and review needs.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
