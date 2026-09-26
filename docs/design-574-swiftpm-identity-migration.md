---
mission_id: m-ecfcaac1
---
# Mission 574: SwiftPM package-identity migration

## Trigger and evidence

The clean production build for Commandem 1.1.0 (2507) succeeds, but SwiftPM
emits three duplicate-identity warnings and says this condition will become an
error in a future release. `CodeEditSourceEditor` declares remote
`CodeEditSymbols` and `SwiftLintPlugin` dependencies. Commandem also declares
local packages with those identities so the local compatibility versions win.
SwiftPM additionally reports the direct `CodeEditSymbols` declaration as unused.

The local packages are load-bearing. They were introduced after the upstream
CodeEditSymbols asset catalog failed under Swift 6.3 and the SwiftLint prebuild
plugin crashed in SwiftPM's empty build environment. Deleting the overrides
without replacing those constraints would trade a future failure for a current
one.

## Product contract

Production, test, snapshot, and clean-checkout builds must resolve exactly one
source for every Swift package identity. They must keep CodeEdit editing
features, avoid running third-party lint plugins during dependency compilation,
and require no developer-specific absolute path or mutable global SwiftPM
configuration.

## Plan

1. Reproduce the two original upstream failures against the currently pinned
   revisions and check whether newer compatible releases have fixed either one.
2. Prefer an upstream release when it passes the complete build matrix. If an
   upstream constraint remains, use a reviewable repository-owned dependency
   source whose manifest expresses the compatibility change directly; do not
   depend on identity collision or a user-global mirror.
3. Remove the duplicate declarations and stale vendor stubs only after a clean
   resolver build proves the replacement.
4. Gate release builds against the warning text so a future dependency update
   cannot silently reintroduce ambiguous identities.

## Verification

- Delete SwiftPM build and resolver state, then resolve from a clean checkout.
- Run the complete macOS Swift test suite and snapshot catalog.
- Build and install an optimized universal app and run `make verify-install`.
- Assert build output contains no conflicting-identity, unused-dependency, or
  SwiftLint prebuild warnings.

## Claim boundary

Build 2507 is valid and installed; this is a future toolchain compatibility
risk, not evidence that the current binary is broken. The Mission closes only
on a clean dependency graph, not by filtering warning text.
