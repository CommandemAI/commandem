+++
title   = "Cross-Platform Desktop App"
tags  = ["desktop", "cross-platform", "tauri"]
stack = "node"
level = "intermediate"
+++
<!-- Starter: a cross-platform desktop app (web UI, native shell). -->
Build a CROSS-PLATFORM DESKTOP APP for **{{project}}** (`{{cwd}}`).

The brief from the user (what it does, primary windows/flows): {{input}}

## Opinions that apply to this project type
- Choose this over native ONLY for a real reason: you need Windows and
  Linux too, or you are reusing a substantial web codebase. If the app is
  Mac-only, a native SwiftUI app will be smaller, faster, and better
  behaved -- say so rather than defaulting to a browser in a window.
- Prefer Tauri over Electron: a system webview instead of a bundled
  Chromium means a fraction of the download and memory. Take Electron only
  if you need a pinned Chromium or a specific Node-native module.
- The native layer owns privileged work (filesystem, shell, secrets); the
  web layer renders. Expose a NARROW, explicit command surface between
  them -- never a generic "run this" bridge, which is a remote shell
  wearing a UI.
- Respect each platform instead of shipping one look everywhere: menus,
  window controls, keyboard conventions, and file dialogs differ. Test on
  every OS you claim to support; "it probably works on Windows" never does.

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

## Quality bar for this project type
- Content-Security-Policy locked down and remote content untrusted: a
  desktop shell turns an XSS into local code execution.
- Auto-update planned from the start (signed releases), or state plainly
  that updates are manual -- silently stale desktop apps are a security
  liability.
- Bundle size and cold start are user-visible: measure both, and keep the
  main/native thread free of heavy work.
- Tests for the native command layer specifically -- that is the security
  boundary, so it deserves more than UI tests.
- README: how to run in dev, how to build per platform, and what signing
  each store or installer requires.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
