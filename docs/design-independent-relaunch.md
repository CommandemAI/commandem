---
mission_id: m-27c7485e
---

# Self-contained update detection and user-chosen relaunch

Trigger: public macOS contributors cannot resolve the private AppRelaunch
dependency. Evidence: Commandem imports only a stale-build watcher, executable
mtime lookup, stale comparison and explicit relaunch operation. An independent
implementation needs none of the private repository's source or licensing.

Owner authorized the independent replacement on 2026-10-03. No private source
was inspected or incorporated; this repository-owned package is authored from these
Commandem call sites and tests. No helper repository is published or vendored.
The new code is part of Commandem under the root MIT license and existing
copyright notice. Other third-party dependency notices are unchanged; this is
not a blanket redistribution/license clearance for the complete release.

## Acceptance criteria, before implementation tests

- No remote AppRelaunch dependency or resolved pin; local package depends only
  on macOS system frameworks and runs its own tests without credentials.
- Read Info.plist and executable metadata by path on each observation. An
  atomic bundle replacement must not retain the original cached Bundle object.
  Missing/invalid metadata yields no update, never an inferred newer build.
- Use an explicit five-second launch grace, satisfying Commandem's existing
  own-build (+4 seconds) and newer-build regression cases, and persistent, once-per-
  process stale callback; snapshot environments suppress watching. No polling
  operation terminates, signals, launches, or installs an application.
- Relaunch is explicit and follows the existing graceful chat-pause boundary.
  Prepare a child before terminating. Spawn failure leaves the current app
  alive. Child waits for the original PID to exit, with a finite timeout;
  continued life never causes an early open or forced kill. This helper does
  not observe AppKit cancellation; that limitation is stated below.
- Use a fixed script with positional arguments, fixed system tools, and no
  inherited credentials. Bundle paths containing whitespace/shell metacharacters
  are arguments, not executable source. Refuse invalid PID/path/timeout input.
- Actual isolated subprocess tests discriminate parent-still-alive (no open)
  versus parent-exited (one open), without opening or terminating Commandem.

## Limits and evidence

An executable mtime is a best-effort local install observation, not signed
release provenance. A replacement preserving its timestamp may be undetected.
Relaunch allows 60 one-second polling sleeps, plus OS scheduling/command time,
not a hard wall-clock deadline. It never reopens while the PID remains alive.
It cannot distinguish a canceled termination followed by an unrelated quit
within that window: that later exit will reopen. Commandem's current delegate
always approves termination asynchronously after graceful cleanup; a future
cancelable quit flow needs an explicit cancellation handshake before claiming
cancel-aware relaunch.
PID reuse may cause a conservative timeout; the helper never sends a signal.
System `open` success is not proof the replacement reaches usable UI.

The detached child uses macOS `/bin/sh`, `/bin/kill -0`, `/bin/sleep` and
`/usr/bin/open`; it is not a general cross-platform process supervisor. Tests
use disposable process and opener fixtures, not the installed application.
Fresh public dependency resolve/build, existing app tests and snapshots remain
separate verification gates. Removing one private dependency is not a claim
that all public-release, signing, credentials or redistribution gates passed.
Background polling reads on a worker and delivers on the main actor; existing
on-activate and changelog reads remain synchronous and are not claimed fixed.

Verification so far: eight standalone helper tests and thirteen integrated
focused tests pass. Fresh credential-free main dependency resolution passes
with netrc, keychain, Git credential helpers and shared dependency caches
disabled. Contributor/structural/design e2e contracts pass. The first full
native gate failed four existing tests; its snapshot contract passed. See
[the retained negatives and fixture corrections](design-release-gate-fixture-integrity.md).
The corrected combined focused gate passes 38 tests. Both required full native
commit gates subsequently pass, including the Notes integration. The 196-PNG
catalog renders; the two new Notes failure states were visually inspected.

Fresh source `fd8f0422c6db2159df2891e017aefc91cd1806a6`, exported without `.git`
or build products to a private temporary tree, builds the complete native
`CommandemMenuBar` product successfully in 118.40 seconds. Git global/system
config, credential helpers/prompts/askpass, SwiftPM netrc/keychain access and
inherited environment credentials are disabled; dependency/config/security
caches are the isolated directories created for the earlier credential-free
resolve, and compiler/module artifacts begin empty in that new source tree.
This is a fresh native build plus separately verified full native tests and
snapshots, not a claim that the full test suite ran inside the exported tree.
The integrated Go/e2e suite and focused Matrix/context-manifest race tests pass.
Original failures remain recorded; their unexplained timing causes remain
Mission 641 work, not retrospectively dismissed as harmless load.

Mission 640's private-helper access blocker is closed. No installed artifact,
repository visibility, remote, tag or release publication changed. macOS
signing, universal distribution, platform/runtime and owner release approvals
are separate gates; this development build does not certify those.
