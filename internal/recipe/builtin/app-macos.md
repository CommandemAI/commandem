+++
title   = "Native macOS App"
tags  = ["macos", "desktop", "swiftui"]
stack = "swift"
level = "intermediate"
+++
<!-- Starter: a native macOS desktop app (SwiftUI, no Xcode project). -->
Build a native macOS DESKTOP APP for **{{project}}** (`{{cwd}}`).

The brief from the user (what it does, primary windows/flows): {{input}}

## Opinions that apply to this project type
- SwiftUI on SwiftPM, NO committed .xcodeproj: a Package.swift target plus
  a build script that wraps the binary into a .app. It builds
  hermetically, diffs cleanly in git, and needs no Xcode to be installed
  on a build machine. Generate a project only if a capability truly
  requires it.
- AD-HOC CODESIGN THE ASSEMBLED BUNDLE (`codesign --force --deep --sign -`).
  This is load-bearing, not cosmetic: SwiftPM only linker-signs the
  executable, leaving the wrapped .app with an unbound Info.plist, and
  UNUserNotificationCenter refuses to register against that identity. The
  symptom is oblique (notifications silently fall back to osascript and
  get attributed to another app), so sign from day one.
- Native platform integration is the reason to be native: menu bar or
  Dock presence, keyboard shortcuts on every primary action, Services,
  drag-and-drop, and state that survives relaunch. An app that ignores
  these is a website in a window.

## Render performance is a FIRST-CLASS requirement, not a later pass
SwiftUI makes invalidation invisible, and the failure mode is a wedged
main thread rather than an error. Build these in from the start:
- Rows in any list holding live state are EQUATABLE CHILD STRUCTS, never
  methods on the parent view -- a method-built row inherits every one of
  the parent's invalidations.
- With `@Observable`, READING a property in a body IS a subscription.
  Excluding the object from a view's `==` does NOT undo the read; the
  `==` simply stops bounding anything. Pass hot state in as a value
  snapshot instead.
- A lazy container is not a bound unless EVERY ancestor is lazy too. One
  plain VStack between a ScrollView and a LazyVStack forces the whole
  list to lay out.
- Never block a render path: no subprocess, no whole-file read, no XPC
  in a body, a computed property a body reads, or a Binding getter.
  Remember a Menu builds its content EAGERLY, so a menu body is a render
  path -- and each rebuild re-resolves every item's accessibility label.
- A read/IO cap is NOT a render cap. Bound what a single Text LAYS OUT
  (fold long content behind a "show more"), because SwiftUI cannot
  virtualize within one view.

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
  convey meaning, and keep stdout parseable (a screen reader / a pipe both
  read it fine).
  unless it earns its keep. Every dependency is a liability.
  Lighthouse): sub-10ms cold start, stream large output instead of buffering
  it, and bounded memory on big inputs.
- Prefer the platform: system frameworks over dependencies; every dep is a
  liability you ship, sign, and update.
- Performance is the budget here (a desktop app, not a web page -- no
  Lighthouse): a responsive main thread is the headline number. Nothing
  blocking in a render path, and layout bounded regardless of data size.

## Quality bar for this project type
- Tests for logic from the start; a visual snapshot harness for views
  (render each into an off-screen NSHostingView and eyeball the PNGs) --
  "it compiles" is not evidence a view looks right. Note that an
  off-screen host cannot render an assembled NavigationSplitView, so
  also drive the real window for anything window-level.
- Accessibility: full keyboard navigation, VoiceOver labels on controls,
  Dynamic Type, and both light and dark appearance verified.
- Instrument main-thread responsiveness early (a background heartbeat
  that logs when main stops answering, and captures a sample when it
  does). Finding a freeze after users feel it is the expensive path.
- README with build + run in two commands; .gitignore covering .build/
  and generated bundles.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
