# Commandem remote for Windows (preview)

## What this is

This is a **remote client for a Commandem server running on a Mac**. It is not
Commandem for Windows: it runs no agents, holds no orchestration state and
does not embed or start the Go core. Without a paired Mac it shows a
connection form and nothing else.

| Question | Answer today |
| --- | --- |
| What does it do? | Pairs with a Mac, then shows status, the Needs you inbox (read-only), chat with in-turn approvals, queue approvals, the roadmap and runs. |
| Status | Preview. Not a supported build; the public download page still says so. |
| Package | One self-signed ARM64 MSIX, for the owner's own PCs. Installing it needs an administrator to import the certificate. It cannot be handed to anyone else. |
| x64 | Not accepted. Task `t-727a80d4` is open: the only x64 evidence is a cross-build and an emulated smoke on the ARM64 VM. See [the x64 gate](../docs/windows-x64-release-gate.md). |
| Signing, updates | No publicly trusted signature, no update channel, package version follows `release/version.env`. |
| Evidence | Every recorded screenshot and UI check used synthetic fixtures. No recorded run drives a real chat turn against a real Mac. |

Mission `m-eced4d8a`, Phase B tasks `t-38c44240` and `t-291f869e`, uses WinUI 3 and
the shared, generated API contract. This is an unpackaged Windows ARM64/x64 client connecting to an existing Commandem HTTP
server. It does not embed or start the Go service.

## Prerequisites and contract dependency

Use the existing Windows 11 ARM64 VM with .NET SDK **9.0.315** or **10.0.301**, Visual Studio
Build Tools 2022 with C# and C++ ARM64 tools, and Windows SDK **26100**.
`global.json` selects the .NET 9 SDK; the WinUI project references Windows App
SDK **1.6.250602001** and defaults to `win-arm64`; an explicit `win-x64` RID
selects the x64 target. `WindowsAppSDKSelfContained=true`
copies the native App SDK beside the executable, so distribute the entire
output directory. This setting does **not** bundle .NET: the .NET 9
runtime for the selected architecture remains a prerequisite. App SDK security and servicing updates require
updating the app's NuGet version and redistributing its bundled files. See the
[Microsoft deployment guide](https://learn.microsoft.com/en-us/windows/apps/package-and-deploy/self-contained-deploy/deploy-self-contained-apps).
The validation script installs no SDK, runtime, application, or tool; package
restore uses the project references. Ask the coordinator before any VM install.

The client consumes `Commandem.Contract/Commandem.Contract.csproj`, with emitted
files under `Commandem.Contract/Generated/` in namespace `Commandem.Contract`.
The released C# emitter is integrated and regenerated from current schemas,
including `review_total`; do not hand-edit generated payload records. Recorded
fixtures under `../contract/fixtures/` are copied into the test output. The API
adapter checks root member presence against embedded canonical schemas before
generated decoding. It accepts and ignores additive unknown fields, retains
known content and accepts legal null collections. This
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
# Request x64 tests and build x64 output:
& C:\cm\codex\windows\validate.ps1 -RuntimeIdentifier win-x64
```

If the machine's execution policy refuses scripts, leave that policy in place
and run the equivalent commands directly in the PowerShell session:

```powershell
$env:Path = [Environment]::GetEnvironmentVariable('Path','Machine') + ';' + [Environment]::GetEnvironmentVariable('Path','User')
Set-Location C:\cm\codex
dotnet test windows/Commandem.Tests/Commandem.Tests.csproj --arch arm64 -maxcpucount:2
if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
dotnet build windows/Commandem.WinUI/Commandem.WinUI.csproj -c Debug -r win-arm64 -maxcpucount:2
exit $LASTEXITCODE
```

The script refreshes the process PATH from the machine and user environments,
runs the xUnit project with the selected `--arch`, then builds the WinUI
application with `dotnet build -c Debug -r <selected-RID>`. For the inline x64
equivalent, use `--arch x64` and `-r win-x64` in the respective commands.
Both commands use at most two MSBuild
workers. A nonzero test exit stops the script before the application build;
build failure also propagates its exit code. Logs and test results go under
the ignored `windows/TestResults/<RID>/` directory, with a GUID per run. There is no application launch
or machine configuration change in the script.

## Connection and credential handling

Open **Connection and devices**, enter the server URL, a one-time code created
on the Mac and a device name, then choose **Pair this device**. The server
chooses the device's scope. Existing tokens remain available through the
collapsed manual-token section. URLs containing credentials, queries, or
fragments are refused. Production HTTP requests refuse redirects.

Transport rules (`Commandem.Client/TransportSecurity.cs`):

- **HTTPS is the default.** The Mac serves a self-signed certificate and
  prints its pin in the pairing link as `pin=sha256/<base64>`: the SHA-256 of
  the certificate's SubjectPublicKeyInfo. Paste the whole
  `commandem://pair?u=...&c=...&pin=...` link into **Server URL**, or type the
  pin into **Certificate pin**.
- **With a pin, the pin is the whole trust decision.** The client connects
  only to a server holding that key, including for the first request that
  carries the one-time code. A different key is refused even if Windows would
  trust its certificate. Chain and name errors are ignored, because a
  self-signed certificate always has them.
- **Without a pin** (a pairing made before the Mac published one, or a server
  with a publicly trusted certificate) ordinary Windows certificate validation
  applies. A pairing link that names a pin the client cannot parse is refused;
  it never falls back to unpinned.
- **Plain HTTP needs the checkbox and a private address.** It is accepted only
  for loopback (`localhost`, `127.0.0.0/8`, `::1`) and Tailscale
  (`100.64.0.0/10`, `fd7a:115c:a1e0::/48`, `*.ts.net`). Any other host,
  including a LAN address, is refused even with the checkbox ticked. A saved
  HTTP connection to such a host no longer loads; pair again over HTTPS.

The token is saved in Windows Credential Locker. The settings JSON contains
only the server URL, the HTTP opt-in and the public certificate pin, never the
token. Tokens must not enter
command arguments, committed fixtures, screenshots, or build logs. The API
client attaches the bearer to requests and redacts it from displayed server
error messages. Invalid saved metadata can be reset without selecting an
unidentified vault entry; the client explicitly warns that the credential was
retained. Known credential deletion failures keep the configuration for retry.

The same section automatically loads paired devices and their scopes. Names
do not identify which roster row is this computer. **Unpair this device**
revokes the current paired token only after confirmation; read-only devices
can revoke themselves. **Forget connection on this computer** removes local
configuration without claiming server revocation. An uncertain server outcome
or incomplete local cleanup is reported separately. Code exchange is never
retried automatically. See [pairing and devices](../docs/windows-pairing.md)
for the connection lifecycle, qualification record and remaining limits.

The native adapter uses Microsoft's
[Credential Locker APIs](https://learn.microsoft.com/en-us/windows/apps/develop/security/credential-locker).
The unpackaged app uses the App SDK's automatic registration-free WinRT
initialization through `WindowsPackageType=None` and native SDK bundling.

## Navigation and conversations

The persistent navigation pane opens Status, Needs you, Chat, Approvals,
Roadmap, and Runs and tasks directly. Needs you is the read-only review inbox.
Each selected section loads automatically and refreshes 30 seconds after its
previous read completes. Enter a project name for Chat or Runs and tasks;
chat context edits are coalesced briefly. Leaving a section cancels its refresh.
Each refresh loop allows one callback at a time; the overview and workspace
use separate loops. Refreshing chats preserves the selected conversation,
draft and retry identity, and skips active sends and transcript loads.

Headings and page content share one outer inset. Counts use singular wording
for one, and unavailable older history is hidden. Needs you explains its
preview-only read-only limitation beside Approve/Dismiss, including for
dispatch-capable devices. Recent timestamps use relative words with an absolute
time and UTC offset in their tooltip. Older/future times use that absolute
format directly; invalid times say Time unavailable. Retained snapshot and
inbox ages are recomputed when presented, including after failed refreshes.

Chat renders separate selectable message cards with You/Agent speaker labels,
paged history and streamed turns. System and tool messages retain their own
labels; unknown roles use Message without changing the generated payload.
Assistant `options` and `options-multi` fences render as choices. Clicking a
choice fills an editable draft; multi-selection uses an explicit Use selected
action. Neither action sends automatically. Duplicate labels retain their
source positions, and stale message/context callbacks cannot replace a new
draft. Read-only devices can edit locally while Send remains disabled.

A default-mode turn is sent with `approve`, so a tool that needs permission
raises a pending approval card above the composer instead of ending the turn.
The card names the tool, shows the server's preview and offers **Allow once**
and **Deny**. Both post a one-time decision to `/api/chat/decision` (the turn
key, the confirm id and the decision, nothing else). This client cannot send a
remembered scope; "always allow" stays a decision made on the Mac. Several
requests queue, a request answered on the Mac removes its card, and a request
that needs a form says to answer it on the Mac. Steering (mid-turn
corrections) is not built.

Assistant replies support native headings, lists, quotes, emphasis, literal
code and explicit HTTP(S) links. Thinking/tool sections start collapsed and
retain literal output, path and failure state. Long replies have an explicit
expansion control. This is a Markdown subset; HTML and images are not executed.
See [the reply behavior record](../docs/windows-reply-presentation.md).

The activity projection now consumes the shared 16-case
`contract/fixtures/transcript_presentation/v1.json` corpus. Within each message,
tools share a collapsed group when there are at least two calls; reasoning
shares a separate group. One readable reasoning record stays visible without a
tap. Empty reasoning uses a neutral unavailable-text notice with its logical
step count. Attached output does not add a tool call, unknown detail kinds break
runs, and distinct equal records keep their source positions. Input, output,
path and failure fields survive the projection. Main narration/answer text and
the optional earlier-steps notice remain outside the activity disclosures.

This increment has portable managed source/control validation only. The test
driver uses .NET 10 on macOS and links the actual client, generated DTOs and
repository test sources; it excludes WinUI and Credential Locker. It does not
qualify the Windows .NET 9 build, mounted UI, interaction, live stream adapter or
provider runtime. The native acceptance records below describe earlier units.

| Agent | Evidence for this Windows increment | Windows native/live runtime |
| --- | --- | --- |
| Codex | Shared synthetic corpus, including the recorded 17/29-detail kind sequences and counted reasoning/omission cases | Unverified |
| Claude | The same provider-independent projection; no Windows Claude route canary | Unverified |
| Gemini / local | The same projection; Windows saved-history provider routes have not been sampled here | Unverified |
| AGY / Grok | No Windows provider canary; no support or runtime claim from generic DTO acceptance | Unverified |

Approvals supports decisions, Roadmap is read-only, and Runs and tasks supports
confirmed stop requests and adding tasks to the queue.
Session reads and resumed turns use the session's source project, including
workbench sessions. Enqueue stages a task; it does not start execution. Stopping
a run requires confirmation; an acknowledgement is not proof the run stopped.

An authenticated `/api/health` read checks `device_scope`, `allow_dispatch` and
`ok` before enabling actions. Each mutation checks again immediately before its
POST. Read scope, unknown scope or a refusal disables actions and displays the
reason. A local metadata refusal is labelled as such; an actual HTTP 403 retains
the server reason with the bearer redacted. Successful status/inbox reads alone
grant no mutation authority.

Chat sends a fresh `idempotency_key` for each logical turn. A failed or interrupted
receive offers an explicit retry with the same request and key; nothing retries
automatically. Editing the draft starts a new logical turn. The server's duplicate
response is not transcript replay. Server deduplication is an in-memory, bounded
cache (currently 15 minutes); retry after expiry, eviction or a server restart
can execute again. Refresh the transcript before a late retry. Stopping reception does not establish whether
server execution stopped. Streaming has bounded lines, total bytes and elapsed
time. Approval/confirmation events that need an interactive confirmation channel
remain visible as incomplete; this preview does not synthesize confirmation.

The client consumes generated payloads for all endpoints. Controller state is
presentation state, not a second wire contract. It cancels old reads/streams on
connection or chat context changes and discards late responses from that context.
Inbox mutation and local Go-service lifecycle controls remain outside this slice.
See [the P3 parity record](../docs/windows-p3-parity.md) for the causal controls,
refresh limits and synthetic-shell composition boundary.

## Self-signed sideload package (owner's own machines only)

Mission `m-eced4d8a` (2026-10-21). The project default build stays the
unpackaged client described above (`WindowsPackageType=None`); packaging is an
explicit, opt-in publish that changes no existing build or test path.
`windows/Commandem.WinUI/Package.appxmanifest` and its `Assets/` images exist
only to support this packaging; they are never loaded by the default
`dotnet build`/`dotnet test` path (confirmed: the Debug ARM64 build stays zero
warnings/errors with both files present).

Before transferring source to the Windows build machine, run
`python3 scripts/windows_version.py --write` to stamp the package manifest
from `release/version.env`. The release script tests check for a stale
manifest. The About section under **Connection and devices** shows the
marketing version (for example, `1.0.0-beta.1`), while MSIX uses its
numeric equivalent. The scheme is Store-safe: the Microsoft Store requires the
MSIX revision (fourth part) to be 0, so it is always 0. The beta count lives in
the third part (`X.Y.Z-beta.N` becomes `X.Y.(Z*100+N).0`, so `1.0.0-beta.1` is
`1.0.1.0`), and a final `X.Y.Z` maps to `X.Y.(Z*100+99).0`, above every beta of
that version (N is 1 to 98). The next patch's first beta sorts above both.

This produces an **unsigned sideload build for the owner's own PCs, never a
distributed or published package.** There is no Store submission, no
timestamp server call, and no publishing of any kind.

```powershell
# Create a self-signed code-signing certificate once, in the certificate
# store (no exportable private key, no PFX file on disk):
$cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject 'CN=Scarcrux' `
    -CertStoreLocation Cert:\CurrentUser\My -KeyUsage DigitalSignature `
    -KeyAlgorithm RSA -KeyLength 2048 -NotAfter (Get-Date).AddYears(5)

# Package.appxmanifest's Identity/Publisher ("CN=Scarcrux") must byte-match
# this certificate's Subject, or Windows refuses to install the result.

# Build + package (unsigned .msix):
dotnet publish windows/Commandem.WinUI/Commandem.WinUI.csproj -c Release -r win-arm64 `
    -p:WindowsPackageType=MSIX -p:SelfContained=true -p:AppxPackageSigningEnabled=false `
    -p:GenerateAppxPackageOnBuild=true -p:AppxBundle=Never -p:UapAppxPackageBuildMode=SideloadOnly

# Sign in place using the certificate's thumbprint directly from the store
# (no PFX export needed for signing):
$signtool = 'C:\Program Files (x86)\Windows Kits\10\bin\10.0.26100.0\arm64\signtool.exe'
$packageVersion = ([xml](Get-Content windows/Commandem.WinUI/Package.appxmanifest -Raw)).Package.Identity.Version
$msix = "windows\Commandem.WinUI\bin\Release\net9.0-windows10.0.19041.0\win-arm64\AppPackages\Commandem.WinUI_${packageVersion}_arm64_Test\Commandem.WinUI_${packageVersion}_arm64.msix"
& $signtool sign /fd SHA256 /sha1 $cert.Thumbprint /s My $msix
```

### Install the self-signed build (on the owner's own PCs only)

1. Export the certificate's **public** half only (`Export-Certificate`; never
   the private key or a PFX) and copy the resulting `.cer` to the target PC.
2. On the target PC, trust the certificate once, as an administrator:
   ```powershell
   Import-Certificate -FilePath .\commandem-winarm-selfsigned.cer `
       -CertStoreLocation Cert:\LocalMachine\TrustedPeople
   ```
3. Install the package:
   ```powershell
   Add-AppxPackage -Path .\Commandem.WinUI_1.0.1.0_arm64.msix
   ```
   If that reports an access-denied deployment error from a non-interactive
   context (e.g. a script run over SSH/WinRM rather than at a real console),
   use DISM's all-users provisioning path instead, which does not depend on
   an interactive session to register the package for the signed-in user:
   ```powershell
   Add-AppxProvisionedPackage -Online -PackagePath .\Commandem.WinUI_1.0.1.0_arm64.msix -SkipLicense
   ```

This is sideload-only trust: the `.cer` is specific to this self-signed
certificate and must never be installed on a machine outside the owner's own.
Reinstalling a newer build re-signed with the same certificate replaces the
package in place; a build signed with a *different* certificate must be
uninstalled first (`Remove-AppxPackage`), since MSIX ties package identity to
the signer.

## Verification

**Unrun increment (November 24):** in-turn approvals, certificate pinning and
the HTTP host policy were written on a Mac with no .NET SDK. Their C# has not
been compiled and their tests (`ChatConfirmationTests`, `TransportSecurityTests`
and the edited cases in `ConnectionTests`, `PairingApiTests`, `P2StreamTests`,
`P2StateTests`, `ReplyChoicesTests`) have not been run. The counts below
predate them. Run `validate.ps1` on the VM before relying on any of it.

Native build, HTTP/controller tests and window observation are separate claims.
The P1 baseline passed **64 native Windows ARM64 tests**, including a GUID-owned
Credential Locker round-trip, and Debug ARM64 built with zero warnings/errors.
P2, including the native SDK bundling checkpoint `043666bc`, passed **194 native
tests**, zero failures/skips, and Debug ARM64 built with **zero warnings/errors**
on SDK 10.0.301 from the repository root. The target
remains .NET 9; running from `windows/` selects SDK 9 through its `global.json`.
The historical P3 suite passed **223 Windows VM tests**, zero failures/skips, on checkpoint
`b0c8d069`. Its inputs are byte-identical on corrected product checkpoint
`25e40711`; this is evidence reuse, not a test rerun. The corrected ARM64 Debug
product and linked UI fixture both build with **zero warnings/errors**. The
tests request ARM64, but actual testhost CPU identity was not measured separately.
The native and UI gates are recorded in [VALIDATION.md](VALIDATION.md).
The subsequent presentation-polish checkpoint `508b747d` passes **254 fresh
Windows VM tests**, zero failures/skips, including 31 new formatter cases.
Its ARM64 Debug product and both linked fixtures build with zero warnings/errors.
This is a new native run, separate from the historical P3 evidence reuse.
The assistant-reply checkpoint `a5681933` passes **330 fresh Windows tests**,
zero failures/skips: all prior 254 plus 76 new cases. Product and linked fixture
ARM64 Debug builds have zero warnings/errors. Its private presentation observer
is separately built and qualified; only the fixture DLL/PDB change, with
production inputs and the other 262 fixture artifacts unchanged. Requested
ARM64 still does not establish actual testhost CPU identity.
Portable tests exclude the native Locker case and cannot establish that a window
was seen. Private UI fixtures inject synthetic data into the same view source;
they do not contact a server or provider or read saved credentials.

The startup diagnosis reproduced the original build's runtime prerequisite
dialog, then qualified a private same-source fixture with native SDK bundling:
it reached the loaded view, exposed the expected UIA controls and closed
normally. This uses the existing logged-in Session 2 without an additional
manual console sign-in or runtime installer. The actual SDK-bundled product also passes same-session UIA checks
for visible disconnected setup, all three status buckets and read-only inbox,
then closes normally. P2 passes native selection/reset regression controls and
the scripted chat, approvals, roadmap and stop/enqueue flows. Eight synthetic
view-only PNGs, covering dispatch and read scope, are captured and individually
inspected. Read scope sends zero fake mutations and leaves all six mutation
controls disabled. The dispatch chat image is scrolled to the completed answer;
complete history is checked separately through UIA.

The historical P2 screenshots use an opaque theme background inside the private
captured view and bounded pixel-buffer convergence after the selected Pivot
item loads. The first transparent/transition snapshots remain recorded as failed
capture evidence. The qualified P2 PNGs are under support
`orchestration/screens/windows/031b4d0e6ccf4d69be3801075dff77df/`.
The historical P3 shell passes automatic-navigation, session selection/reset,
four-message transcript, approvals, roadmap and stop/enqueue UI checks. Its
dispatch flow makes exactly five fake mutations; read scope makes zero and
disables all six action controls. All eight fresh **1164 x 903** screenshots
are individually viewed by root and independent reviewers and verified against
three matching native pixel buffers. The P3 gallery and source manifest are
under support `orchestration/screens/windows/819eb199a16645879f955df32f75dd29/`.
The earlier polish gallery is
`orchestration/screens/windows/2fc4938ec8944847979ab05cdf2da959/`: all eight
native images are individually viewed and matched to three equal native pixel
buffers. Matching controls qualify all five owner-reported presentation fixes
and failed-refresh age updates. Dispatch still makes five synthetic actions;
read scope makes zero and disables all six action controls. See
[the polish record](../docs/windows-parity-polish.md) for policies and the
ranked remaining Android/web parity gaps.
The reply gallery is
`orchestration/screens/windows/replies-20261016-final16/`: exactly 16 accepted
originals (ten dispatch and six read), individually viewed and decoded against
three equal native buffers. Dispatch makes five existing fake actions plus one
explicitly sent edited reply; selecting or expanding alone sends nothing. Read
scope makes zero mutations across both API epochs and leaves all six mutators
disabled while choices can edit a local draft. Each run retains its own actual
fixture/observer pins; the old dispatch is reused without claiming a rerun on
the new observational host. All failed and sample images remain outside this
gallery. Pairing/device management subsequently qualified in
[Windows pairing and devices](../docs/windows-pairing.md).

Chat now offers a filterable project picker populated from the server's status
buckets; Status cards also offer **Open chat**. **Change project** reopens the
picker. Filtering or refreshing the catalog keeps the current conversation and
draft; only an explicit different selection changes context. The implementation
and its current qualification state are recorded in
[Windows project discovery](../docs/windows-project-discovery.md).

Retained private capture failures, their diagnoses and matching controls
are recorded in [VALIDATION.md](VALIDATION.md); they require no product change.
These checks use no saved connection, real server or provider. The separate
[x64 release gate](../docs/windows-x64-release-gate.md) records cross-build and
emulated-smoke qualification. Native physical x64 and configured real-server
UI remain separate release evidence; emulation does not establish either.
