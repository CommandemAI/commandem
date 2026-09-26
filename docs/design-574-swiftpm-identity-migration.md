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

## Implementation evidence (2026-09-26)

The initial failure theory was only partly correct. Standalone upstream builds
of CodeEditSymbols 0.2.3 and CodeEditSourceEditor 0.15.2 both pass under the
Xcode 27 default SwiftPM engine, including the real SwiftLint plugin. The full
Commandem graph cannot use that engine yet: SwiftTerm 1.13.0's Metal resource is
compiled with Xcode's nonfunctional default `metal` path, while `xcrun metal`
resolves the downloaded cryptex toolchain. Commandem's native-engine fallback
therefore remains load-bearing. Under that engine, CodeEditSymbols' implicit
asset catalog is not registered as a resource and `Bundle.module` fails exactly
as originally observed.

The compatibility boundary is consequently expressed without identity
collisions: repository-owned copies of the unmodified CodeEditSourceEditor
0.15.2 and CodeEditTextView 0.12.1 runtime sources carry small manifests that
select the adjacent resource-free CodeEditSymbols package and omit dependency-
only SwiftLint plugins. The root manifest points only to that local editor
source. `Package.resolved` no longer contains CodeEditSourceEditor,
CodeEditTextView, CodeEditSymbols, or SwiftLintPlugin remote pins.

The production build path also captures SwiftPM output and rejects duplicate-
identity, unused-dependency, or any SwiftLint activity. The gate's positive and
negative paths were exercised before the full clean-build matrix: ordinary
output passed, while a synthetic unused-dependency warning failed with status
1. A reset resolver then fetched no remote editor, text-view, symbols, or
SwiftLint package. The complete Swift gate passed 1,705 tests with 31
intentional skips and zero failures, including the 171-view snapshot catalog.
The optimized build passed the dependency-output gate and produced the signed
application bundle. Install identity is recorded separately after this commit
lands on current main so it cannot claim a dirty or pre-land revision.
