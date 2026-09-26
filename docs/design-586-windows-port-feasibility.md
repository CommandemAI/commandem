---
mission_id: m-3a3cb9cb
status: backlog
---

# Mission 586 — Prototype a Windows shell around the portable Commandem core

## Trigger

The owner wants to know whether Commandem can reach Windows later without first
buying an x86 development machine.

## Feasibility

The port is realistic because Commandem already separates a Go command and
orchestration core from the macOS desktop shell. Go can cross-compile Windows
ARM64 and AMD64 binaries from Apple silicon, and the existing JSON/NDJSON stream
contracts can remain the boundary between core and UI.

The current desktop shell is not portable. SwiftUI and AppKit provide the
window, menu-bar, process, Keychain, notification, and terminal integration.
Swift support on Windows does not provide those Apple frameworks, so this
Mission treats Windows as a new shell over the same core rather than a source
compatible rebuild of the macOS app.

## Development and test lane

Windows 11 ARM in a virtual machine is sufficient for daily UI work and can run
both native ARM64 builds and AMD64 builds through Windows' x64 emulation. Native
Windows CI or a dedicated cloud VM supplies true AMD64 compilation and test
execution. That combination removes any need for an Intel Mac or local x86 CPU.

Emulation is not the release bar. Before distribution, one native Windows host
must verify the behaviors most coupled to the operating system: tray lifetime,
ConPTY terminal I/O, process-tree cancellation, Credential Manager/DPAPI,
notifications, Defender and SmartScreen behavior, sleep/resume, autostart,
updates, code signing, and installer repair/uninstall. A dedicated native cloud
host can cover most of this; physical hardware remains valuable for power and
display lifecycle checks.

## Architecture experiment

Keep the Go core, manifest, roadmap, policy, fleet, web API, and wire vocabulary
canonical. Build one vertical slice in candidate Windows shells before choosing
the UI stack. The slice must:

- discover projects and render status from the current stream contract;
- open one provider-neutral chat and preserve session identity;
- display and answer one approval request;
- host a ConPTY terminal pane;
- store one named Profile secret without exposing it in argv, logs, or files;
- survive close/reopen and Windows sleep/resume.

Compare a native WinUI 3 shell with one credible cross-platform shell such as
Tauri or Avalonia. Measure startup time, idle memory, accessibility, terminal
fidelity, installer size, signing complexity, and the amount of duplicated
macOS presentation logic. Choose from the prototype evidence rather than from
framework preference.

## Delivery stages

1. Inventory every Darwin build tag, AppKit/Keychain call, Unix signal/process
   assumption, filesystem path rule, and shell-command dependency in the core.
2. Make the CLI and daemon compile and pass contract tests for `windows/arm64`
   and `windows/amd64`.
3. Build and measure the vertical shell slice in Windows 11 ARM.
4. Add native AMD64 CI and a persistent Windows acceptance host.
5. Package a signed private alpha, then validate upgrade, rollback, repair, and
   uninstall on the acceptance host before calling the port releasable.

## Confidence boundary

Core portability is likely and can be tested cheaply. Effort for the desktop
shell remains uncertain until the vertical slice measures terminal integration,
accessibility, lifecycle behavior, and duplicated presentation logic. The
Mission therefore authorizes a prototype and build matrix, not a release date.
