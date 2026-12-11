# Windows WinUI x64 release gate

Mission `m-eced4d8a`, task `t-727a80d4`. **This task is still open.**

## What is being packaged

The product is **Commandem remote for Windows**, a preview. It is a remote
client for a Commandem server running on a Mac: it pairs with the Mac and
shows status, chat, approvals, the roadmap and runs. It runs no agents and
does not contain the Go core, so it does nothing without a Mac to pair with.
Do not describe it as Commandem for Windows.

| Item | State |
| --- | --- |
| ARM64 | One self-signed MSIX (`CN=Scarcrux`, version 1.0.0.0 when that run was built; the current MSIX version scheme is in windows/README.md). It installs only after an administrator imports the certificate, so it is limited to the owner's own PCs. |
| x64 | Not accepted. Evidence so far is a cross-build and an emulated, disconnected smoke on the ARM64 VM. A native x64 host has not run it. |
| Trust | No publicly trusted signature, no timestamp, no update channel. |
| Public statement | The download page says Windows is not a supported build. That stays true. |
| Latest native test run | Predates in-turn approvals and certificate pinning; see the Verification section of [the Windows README](../windows/README.md). |

The rest of this document is the x64 gate itself.

The owner requires a real x64 Windows device before release. This unit covers
the part possible on the existing Windows 11 ARM64 VM: cross-build x64 and
observe an emulated, disconnected application. It does not waive that release
requirement, add hardware, or include UI polish. The client remains the thin
WinUI client described in [the client architecture](design-client-architecture.md).

## Build and dependency boundary

The app defaults to `win-arm64`. Select x64 explicitly with `-r win-x64`:

```powershell
dotnet build windows/Commandem.WinUI/Commandem.WinUI.csproj -c Debug -r win-x64 -maxcpucount:2
```

The validation script selects matching tests and build output:

```powershell
& .\windows\validate.ps1 -RuntimeIdentifier win-x64
```

Its default remains ARM64. Results are under `windows/TestResults/<RID>/`
with a fresh GUID in each log/result name. SDK output directories already
include the RID; do not combine files from ARM64 and x64 outputs. If script
execution is refused, preserve the policy and use the equivalent commands
documented in [the Windows README](../windows/README.md).

Native App SDK files are bundled, but .NET is framework-dependent. An x64
build needs the matching x64 .NET 9 runtime to execute; an ARM64 runtime alone
does not establish that prerequisite. The VM inventory finds existing x64
.NET 9.0.17 and App SDK assets, so this gate requires no installation. This
document authorizes no SDK/runtime installer, package registration, execution
policy change or machine-wide configuration change. Ordinary project NuGet
restore remains part of the existing build workflow. See Microsoft's
[App SDK deployment guide](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/self-contained-deploy/deploy-self-contained-apps).

## What qualifies on the ARM64 VM

The unchanged baseline fails its ordinary x64 build with `NETSDK1032`: the
`win-x64` RID conflicts with hardcoded `PlatformTarget=ARM64`. The treatment
selects matching target architecture while retaining the default ARM64 build.
Neither an exit code nor a filename alone qualifies the emitted architecture.

Required evidence is a clean committed source identity, natural build exit 0,
zero warnings/errors, AMD64 apphost and required native App SDK dependencies,
and a default ARM64 build with AA64 artifacts. The same PE grader must reject
the real ARM64 apphost as an x64 artifact. Managed IL-only/AnyCPU assemblies
must not be misclassified as native x86 dependencies.

Execution needs additional proof: exact owned PID, birth, executable hash,
owner and session; a direct process-machine query reporting AMD64; and the
native host reporting ARM64. Record `IsWow64Process2` fields without assuming
its WOW64-specific process field always reports AMD64. Microsoft's
[emulation overview](https://learn.microsoft.com/en-us/windows/arm/apps-on-arm-x86-emulation)
and [process-machine API](https://learn.microsoft.com/en-us/windows/win32/api/processthreadsapi/ns-processthreadsapi-process_machine_information)
describe these distinct facts.

The smoke uses the qualified same-user interactive Session 2 route. It requires
visible disconnected setup, protected password input, HTTP consent off,
disabled refresh, the three status buckets and read-only inbox. It must close
naturally, preserve source/runtime pins and leave zero owned tasks/processes.
Session 0 must correctly refuse observation without launching an app. No saved
connection, token entry, real HTTP/provider call or real mutation is needed.
This is startup/UI smoke, not a repeat of the complete P2 interaction suite
under x64, a performance benchmark or physical-device acceptance.

Actual commands, variants, test counts and result limits belong in
[the validation record](../windows/VALIDATION.md); source presence is not a
successful runtime result.

## What remains outside that evidence

Some checks need native x64 execution but do not intrinsically require a
physical desktop. Others depend on actual device hardware. The distinction
below is an engineering test plan, not a claim that these checks have run.

| Check | Native x64 VM or CI can cover | Physical device requirement |
| --- | --- | --- |
| Native Intel/AMD execution, CLR/native-library ABI and OS API behavior without ARM translation | Yes, on an actual x64 host | The owner's separate real-device release check still applies. |
| Generated contracts, HTTP/controller cases and isolated Credential Locker round-trip | Yes; use only owned synthetic state | Hardware-backed identity behavior would need its own device-specific test if later claimed. |
| Ordinary resize/DPI logic, keyboard focus and software accessibility automation | Yes, with controlled virtual displays/input | Real monitor/GPU/driver, multi-monitor docking and physical assistive/input-device behavior need the corresponding hardware. |
| Signing/trust, installer/update/repair/uninstall and autostart checks for implemented distribution artifacts | Yes, in a clean native x64 snapshot | Physical hardware is not technically necessary for these software checks. No installer or signing acceptance is claimed here. |
| Real GPU/display-driver behavior, monitor hot-plug, docking and supported touch/pen input | Limited simulation only | Test on the actual supported device/display/input combinations. |
| Battery, lid, Modern Standby, hardware sleep/resume and power-related lifecycle | A VM can test only its virtual lifecycle | A physical Windows device is needed for hardware power behavior. |

Before release, retain the owner-required physical x64 receipt: exact build
and dependency identity, OS/CPU/device class without personal identifiers,
implemented UI flows, and actual display/input/power outcomes. Record missing
hardware as unverified rather than inferring success from emulation. A native
x64 VM may reduce the remaining work but cannot replace that owner decision.

Tray lifetime, ConPTY, Job Objects, local services and notifications have
separate core/platform work in
[the Windows feasibility plan](design-586-windows-port-feasibility.md) and
[the seams inventory](windows-port-seams.md). Their appearance in a future
release checklist does not mean this remote WinUI client implements them.
