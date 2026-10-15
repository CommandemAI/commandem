# Windows native preview

Mission `m-eced4d8a`, Phase B task `t-38c44240`, uses WinUI 3 and
the shared, generated API contract. This is an unpackaged Windows ARM64 client connecting to an existing Commandem HTTP
server. It does not embed or start the Go service.

## Prerequisites and contract dependency

Use the existing Windows 11 ARM64 VM with .NET SDK **9.0.315**, Visual Studio
Build Tools 2022 with C# and C++ ARM64 tools, Windows SDK **26100**, and Windows
App Runtime **1.6**. `global.json` selects the .NET 9 SDK; the WinUI project
references Windows App SDK **1.6.250602001** and targets `win-arm64`. The runtime
is a machine prerequisite because this preview is framework-dependent. The
validation script installs no SDK, runtime, application, or tool; package
restore uses the project references. Ask the coordinator before any VM install.

The client consumes `Commandem.Contract/Commandem.Contract.csproj`, with emitted
files under `Commandem.Contract/Generated/` in namespace `Commandem.Contract`.
The released C# emitter is integrated and regenerated from current schemas,
including `review_total`; do not hand-edit generated payload records. Recorded
fixtures under `../contract/fixtures/` are copied into the test output. The API
adapter checks root member presence against embedded canonical schemas before
generated decoding, preserving unknown fields and legal null collections. This
is envelope validation, not a complete recursive JSON Schema validator.

`EnableMsixTooling=true` selects .NET-compatible MRT resource build tasks while
`WindowsPackageType=None` keeps this application unpackaged. See the
[Windows App SDK maintainer guidance](https://github.com/microsoft/WindowsAppSDK/issues/3548#issuecomment-2159581581).

## Validation on the VM

VM builds are serialized. Read the Commandem board for another holder, post
`VM build start <what>` through `tell Commandem`, and post `VM build done` when
the command has terminated. Transfer source with a Git bundle and SCP into
`C:\cm\codex`; keep GitHub credentials and tokens off the VM.

From Windows PowerShell 5.1, run:

```powershell
& C:\cm\codex\windows\validate.ps1
```

If the machine's execution policy refuses scripts, leave that policy in place
and run the equivalent commands directly in the PowerShell session:

```powershell
$env:Path = [Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User')
Set-Location C:\cm\codex
dotnet test windows/Commandem.Tests/Commandem.Tests.csproj -maxcpucount:2
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
dotnet build windows/Commandem.WinUI/Commandem.WinUI.csproj -c Debug -r win-arm64 -maxcpucount:2
exit $LASTEXITCODE
```

The script refreshes the process PATH from the machine and user environments,
runs the xUnit project with `dotnet test`, then builds the WinUI application
with `dotnet build -c Debug -r win-arm64`. Both commands use at most two MSBuild
workers. A nonzero test exit stops the script before the application build;
build failure also propagates its exit code. Logs and test results go under
the ignored `windows/TestResults/` directory. There is no application launch
or machine configuration change in the script.

## Connection and credential handling

Setup takes a server URL and its paired-device token. HTTPS is the default;
unencrypted HTTP requires an explicit choice and sends the bearer without TLS,
so use that option only on a trusted network. URLs containing credentials,
queries, or fragments are refused. Production HTTP requests refuse redirects.

The token is saved in Windows Credential Locker. The settings JSON contains
only the server URL and the HTTP opt-in, never the token. Tokens must not enter
command arguments, committed fixtures, screenshots, or build logs. The API
client attaches the bearer to requests and redacts it from displayed server
error messages. Invalid saved metadata can be reset without selecting an
unidentified vault entry; the client explicitly warns that the credential was
retained. Known credential deletion failures keep the configuration for retry.

The native adapter uses Microsoft's
[Credential Locker APIs](https://learn.microsoft.com/en-us/windows/apps/develop/security/credential-locker).
The unpackaged app uses the supported
[Windows App SDK auto-initializer](https://learn.microsoft.com/en-us/windows/apps/windows-app-sdk/use-windows-app-sdk-run-time)
through `WindowsPackageType=None`.

## Current limits and evidence

The preview shows attention-bucketed status and a read-only inbox. Actions are
disabled for every connection. Existing status and inbox reads do not identify
the caller's paired-device scope, so the client cannot infer read versus
dispatch authority from a successful GET. A real HTTP 403 response retains its
server reason; the preview does not send a mutation to discover permissions.
A dedicated authenticated `/api/health` probe now reports `device_scope` on
the server; this read-only preview does not consume it or enable mutation
actions. There is no chat, local Go-service lifecycle, dispatch, or inbox mutation UI.

Source review and a successful build are different from visual verification.
The app window has **not yet been observed**. Interactive PowerShell and native
observer tasks failed before launching the observer (`0xc0000142`), while the
Session 0 no-launch control passed. This does not establish an app startup or
layout failure. Full Debug ARM64 build passes with zero warnings/errors; a
separate interactive UI verification remains pending. See
[VALIDATION.md](VALIDATION.md) for the exact limits and cleanup.

The initial model-independent preflight passed 43 cases. After generated-model
integration, native Windows ARM64 tests pass **64/64**, with no skips, including
the native synthetic Credential Locker round-trip. Six targeted failures were
observed before the envelope/settings repairs and pass afterward. Full build
and UI-observation evidence is recorded separately in
[VALIDATION.md](VALIDATION.md).
