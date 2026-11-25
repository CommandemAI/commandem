# Windows Phase B validation record

Roadmap: `m-eced4d8a`, Phase B tasks `t-38c44240` and `t-291f869e`. Use stable identity when
resolving the mutable display number.

Trigger: the owner selected a native WinUI 3 client over the shared versioned
API. The original P1 slice owned setup, protected credentials, status buckets
and a read-only inbox, without dispatch. Later P2 and P3 sections record chat,
permission-gated actions and presentation changes. The client does not embed Go
services or execute providers locally.

Before the first VM build, acceptance requires:

1. Consume the Claude lane's generated C# payload types, without handwritten
   wire models. Canonical status/unknown/missing/inbox-zero-time fixtures decode
   and preserve the server's buckets and contents.
2. Injected HTTP tests verify GET-only routes, a per-request bearer, bounds,
   cancellation, malformed input and actual 403 reason handling/redaction.
   Production redirect following is disabled; no mutation probes infer scope.
3. Local connection JSON contains no bearer. A native Windows Credential Locker
   test writes, reads, replaces and deletes only a GUID-named synthetic entry.
   Setup uses a password input and never repopulates it from storage.
4. `dotnet test` passes on Windows ARM64 and `dotnet build -c Debug -r win-arm64`
   builds the native XAML app using installed tools. No VM software installation,
   GitHub credentials, real provider credentials or live provider calls.
5. UI observation is graded separately. A build is not proof a window was seen.
   SSH-only startup or inability to access the interactive desktop is reported
   explicitly; no screenshot or interactive approval is presumed.

At the initial preflight, the API had no GET identifying the caller's own
scope. The server now exposes `device_scope` through authenticated `/api/health`.
The historical P1 preview did not consume that probe or enable mutation actions.
P2 and P3 consume it before enabling or sending mutations. Actual server 403
reasons are preserved, with bearer values redacted. No guessed scope or
fabricated server receipt is displayed.

## 2026-10-15 non-model VM preflight

The coordinator fixed the generated project contract to
`windows/Commandem.Contract/Commandem.Contract.csproj`, emitted files under
`Generated/`, namespace `Commandem.Contract`. Its delivery was pending for this historical preflight.
Model adapter, presentation and canonical fixture tests are therefore excluded
from this preflight, not reported as passed. The WinUI app references that
project directly and its full build cannot pass without it.

Source `b8b7d831` initially failed compilation at CS7036: a route-safety test
called the transport without its required cancellation argument. This is a
compile failure, not a semantic RED or evidence the original tests passed.
The transport now supplies a default cancellation token consistent with its
optional caller API.

On source `46ae60e1e816453ec273b550fedf7da106697ba1`, Windows 11 ARM64,
.NET SDK 9.0.315 and ARM64 VSTest, `dotnet test` passed **43/43**, zero skips,
native exit 0. This includes the real Credential Locker GUID-scoped synthetic
round-trip/replacement/deletion; model-free HTTP/error/bounds/cancellation
checks; and vault-only persistence/URL controls. No real server or provider
was contacted. Compiler servers were shut down and the VM slot released.
Source arrived only through a Git bundle and SCP into `C:\cm\codex`; no
GitHub credentials or machine software installation was involved.

Private logs/TRX, including the initial compile failure, are retained under
support `orchestration/evidence/codex-windows-20261015/nonmodel/`.
At that preflight, generated-contract fixture execution, full WinUI Debug
ARM64 build and UI observation were **pending**. The parallel child lanes performed source
work only. An SSH test run is not evidence that a window was seen.

## Generated-model integration and causal controls

Windows preparation was rebased onto whole main `490c24b4`, then merged with
released emitter `d88d3426`. Regeneration from current schemas includes
`review_total`; focused Mac schema, fixture and C# drift checks pass.

Actual Windows ARM64 baseline `f7fbb076` compiles all **64** xUnit cases:
58 pass, six fail, zero skips. Four failures show that HTTP 200 empty/error
objects reached generated defaults instead of failing. Two show that corrupt
settings prevented reset. Healthy canonical/unknown/optional/null/type controls
and native Credential Locker pass. A separate portable Mac .NET 10 driver
links the same managed test files against the real client/contract projects:
57 pass and the identical six fail; it excludes the one native vault test and
is not a substitute for Windows acceptance.

Repair `c7174a76` validates required root members from embedded canonical
schemas before generated decoding. It resets invalid local settings only with
an explicit retained-credential warning, avoids a bearer read when deleting a
known vault resource, and preserves configuration on vault deletion failure.
Matching Windows tests pass **64/64**, zero failures/skips; portable managed
controls pass **63/63**. The test sources are unchanged between comparisons.
Required root-member presence is verified, not complete recursive validation.

The first actual WinUI build also convicted CS0266 on nullable `Stale` in a
boolean conditional; comparison with `true` repairs it. Compilation then reached
MRT generation but failed MSB4062 because .NET searched for Visual Studio PRI
tasks. `f141dcff` enables the supported CLI-compatible task route, preserving
resource generation and unpackaged application identity. Its matching full
ARM64 Debug build succeeds with **zero warnings and zero errors**, native exit
0, at `f141dcff8e334eb81f80e653b0a277e175501989`. The packaged build tasks are
selected from the existing App SDK NuGet package; no machine software was
installed. UI observation is graded separately below.

## Initial UI observation limit and cleanup

At this initial stage, the app window had **not been observed**. The SSH host is in Session 0; a
preregistered observer correctly reports `SessionZero=true`, `Unobserved=true`
and no app PID there. Same-user interactive scheduled tasks were then used to
try the same event-driven UIA observer. Both a PowerShell host and a separately
compiled native ARM64 WinExe observer failed before observer entry with task
result `0xc0000142`; neither delivered a positive result file or launched an
app PID. This is an observer-delivery failure, not evidence that the app's
layout passed or failed. The native observer's own build and Session 0 control
passed; source presence is not substituted for UI execution.

All nonce-owned task registrations were removed. Final census shows zero own
app/observer and compiler processes; the VM slot was released. No real saved
configuration was read, token entered, provider contacted, or machine software
installed. Interactive setup/password/HTTP-choice/status/inbox UIA acceptance
remains a follow-up; the Phase B roadmap task remains pending integration and
that UI verification. No owner click-through was requested.

Private source-pinned logs, native RED/GREEN TRX, build receipts, observer
controls and handoff are retained under support
`orchestration/evidence/codex-windows-20261015/`.

## P1 qualification on main 8d5031e7

The P1 client was isolated as a single unit on main `8d5031e7`, retaining all
25 current generated C# payload files. Candidate `48d775e3` passed a fresh
native Windows ARM64 run: **64/64**, zero failures or skips, with all case
identities matching the earlier green run. The GUID-owned Credential Locker
case ran once and passed. The matching Debug `win-arm64` build succeeded with
**zero warnings and zero errors**. No window observation is inferred.

The VM's script policy refused `validate.ps1` before any tests ran. That
instrument failure is retained. The same test/build commands then ran directly
in PowerShell without changing execution policy; README documents that route.
The source transfer used a Git bundle and SCP, and the final compiler census
was zero. Fresh TRX, logs, source receipt and independent case/build grading
are retained under support
`orchestration/evidence/codex-windows-resume-20261015/`.

A single current-session delivery canary was also attempted. The Session 0
observer control passed with no app launch. Same-user Explorer identity,
birth and Session 2 checks passed, but `CreateProcessAsUserW` returned native
error **1314** (required privilege not held) before creating an interactive
child. The specific missing privilege was not identified. No positive observer
or product launch followed. All owned native handles closed; process,
compiler and task census was zero, and all 40 app/observer runtime artifact
hashes remained unchanged. This is a delivery limit, not an app rendering
failure. At that canary checkpoint the UI remained **unobserved**, with no claim of visual acceptance.
Canary criteria, raw receipts and grading are retained under support
`orchestration/evidence/codex-winui-p1-20261015/ui-delivery/`.

## P2 acceptance and semantic controls

P2 adds chat sessions and paging, NDJSON turns with explicit idempotent retry,
approval decisions, read-only roadmap and scoped stop/enqueue actions. It uses
the 25 generated C# contract files already on main, including the unified
Android/web payloads. No handwritten endpoint payloads or server changes are
part of this unit. Status and inbox behavior remain covered by the P1 cases.

Criteria were written before the P2 controls under support
`orchestration/evidence/codex-windows-p2-20261015/PREREGISTRATION.md`:

1. Verify the read permission probe, then check permissions again before every
   mutation. Read, missing and unknown scope or disabled dispatch sends no POST.
   Authentication and scope refusals also invalidate cached UI authority.
2. Preserve generated request/receipt identities, workbench source projects,
   transcript paging and the exact idempotency key on an explicit same-turn
   retry. Do not retry automatically or describe deduplication as replay.
3. Exercise fragmented NDJSON, incomplete EOF, cancellation, bounded reads,
   malformed responses, terminal errors, actual 403 reasons and redaction through
   fake HTTP handlers, without contacting a provider.
4. Exercise late responses, context changes, revocation and controller state
   through a fake API; separately test the same native view source in a synthetic
   UI host. UI fixture calls are not HTTP-delivery evidence.
5. Run native Windows tests, build Debug ARM64 with zero warnings/errors, and
   grade window observation and screenshots separately from compilation.

The existing transport initially rejects the health route: a real current-source
RED fails that test while the opposite status/inbox read control passes. The
treatment adds the route and endpoint methods. The 106 new API/stream cases do
not claim to be old-main REDs for methods that did not exist there. A separate
no-op controller scaffold executes 16 cases: 15 fail and one disconnected
fail-closed control passes; matching implemented controllers pass all 16.

A later targeted control convicts cached authority remaining enabled after a
401, 403 or explicit scope refusal. All six new cases fail before the repair;
matching controller cases pass **22/22** afterward, with identical test bytes.
The first combined portable gate passes **191/191**, zero skips. This run links
the real client/contract code and all managed cases but excludes native Locker;
it does not qualify a Windows build or UI.

Review then identifies a second-turn transcript loss: clearing the live reply
for a new receive discards the previous reply, and successful sends never add
the user's message. Two controls fail after delivering two completed logical
turns, including an uncertain receive retried with the original key. The repair
appends generated user/assistant messages only on a successful terminal result;
an incomplete or failed attempt adds neither, so retry cannot duplicate them.
The native view renders completed messages from that history. Matching controller
cases pass **24/24**, including the original 22. The final merged portable gate
passes **193/193**, zero failures or skips, with an exact case inventory and
unchanged source/test pins. Native Locker remains explicitly excluded.

## Initial session-bound P1 observation follow-up

A same-user Task Scheduler `InteractiveToken` task using `RunEx` with an explicit
session ID successfully runs a nonce-bound delivery canary in interactive
Session 2. Its natural exit, exact parent/child identity, same-user/session,
completion markers and cleanup all pass. No console sign-in requirement is
established. Earlier failures remain recorded: a ping-only child guard rejected
the measured `conhost.exe` companion; a later manifest-reader preflight wrapped
PowerShell 5.1's JSON array and counted it incorrectly. The reader repair passes
the 40-entry control and refuses 39/41-entry or wrong-hash controls.

The corrected positive observer actually starts in Session 2 and launches the
unchanged P1 app. It reaches its observation deadline without finding a matching
UIA window. Its result is **UI unobserved**, not successful visual acceptance or
a convicted app rendering failure. The owned app is stopped during bounded
cleanup; the exact task and process family are gone, all 40 runtime artifact
hashes are unchanged, and default settings remain absent. No saved configuration,
credential or provider is read. Receipts are retained under support
`orchestration/evidence/codex-winui-p1-20261015/ui-task-delivery/`.

## P2 native gate

Checkpoint `8144715fd8f73fd168a20e178e79cacdd030a282`, on whole main
`f03ee977`, passes **194/194 native Windows ARM64 cases**, zero failures or
skips. The case multiset is exactly the 193 managed cases plus one native
Credential Locker case; all original 64 P1 case identities remain present.
The matching Debug `win-arm64` build succeeds with **zero warnings and errors**.
Test and build each exit 0 naturally, with no timeout. This run uses installed
SDK **10.0.301** from the repository root and targets .NET 9. No SDK, runtime
or application is installed.

The first native preflight refuses raw Mac hashes before starting dotnet.
Read-only comparison convicts Git checkout normalization: all 84 mismatches
are exactly LF-to-CRLF conversions; the other 30 files match unchanged. The
corrected private binder independently derives those Windows hashes from the
Mac checkpoint and requires all 114 raw Windows hashes unchanged before/after.
The Git source remains clean at the exact checkpoint, with no file rewrite or
Git configuration change. The failed preflight remains failed instrument
evidence, not a product test failure. The corrected native test/build receipts,
TRX and independent grader are under support
`orchestration/evidence/codex-windows-p2-20261015/native/` and
`orchestration/evidence/codex-windows-p2-20261015/grading/native194.final.grade.json`.

## Initial P2 UI gate

A separate private WinUI fixture links the exact P2 view and real client/contract
projects, injecting only synthetic generated payloads. It never constructs
MainWindow, settings, Credential Locker or an HTTP transport. Its corrected
Debug ARM64 build passes with zero warnings/errors. Earlier private failures
are retained: a PowerShell helper collided with the built-in `H` alias, then
the default compile glob included the loose baseline view twice. Those are
instrument/project defects, not semantic product REDs.

The one delivery scenario starts the bound wrapper and owned fixture process
in same-user Session 2 on `WinSta0/Default`, using the qualified Task Scheduler
`InteractiveToken`/`RunEx` route. It does not observe the nonce/PID UIA window
before the bounded deadline. The host writes no state journals, so there is
also no `OnLaunched` evidence or target-window placement receipt. The owned
fixture requires forced cleanup after a close request. Exact task/process
cleanup completes; the final census is empty and all 47 fixture input/runtime artifacts
and 114 product source hashes remain unchanged.

At this checkpoint, **UI was unobserved**. Selection/reset baseline scenarios and the final happy/read
interaction cases never run; they are neither RED nor GREEN. No PNG is captured
and none of the planned eight screenshots is claimed. No app rendering failure
or console sign-in requirement was established. Both `t-38c44240` and
`t-291f869e` remained pending; the next investigation below uses an automated
positive control in the same interactive session.

Private source, failed/corrected build receipts and the actual delivery failure
are retained under support
`orchestration/evidence/codex-windows-p2-20261015/fixturehost/`. No real saved
configuration, credential, server or provider is used. For that prior
qualification, final repository edits after checkpoint `8144715` only record
documentation and roadmap evidence; the native-qualified C# and XAML bytes are unchanged.

## Runtime dependency diagnosis and app-local A/B

The same-user Task Scheduler `InteractiveToken`/`RunEx` observer route passes
a known-GUI positive control with in-box `winver.exe`: exact owned PID/birth,
Session 2, `WinSta0/Default`, a visible native window and its UIA Window all
agree. A nonexistent-PID negative control also passes. No license or owner
text is read. Notepad is deliberately avoided because its existing LocalState
could restore private tabs. The route requires an already logged-in interactive
user; no additional manual console sign-in was needed in the existing Session 2.

Generic exact-owned HWND-to-UIA discovery then sees the original product's
startup dialog: it requires Windows App Runtime 1.6, MSIX version at least
6000.519.329.0. The earlier exact-title UI observer excluded this dialog; its
deadline was not proof that no native window existed. Neither installer button
is pressed. The process remains alive until exact bounded forced cleanup; this
is not a spontaneous process crash. Narrow Application-event queries are empty.

A private plain .NET ARM64 helper invokes the exact restored native
`MddBootstrapInitialize2`, with the product's major/minor, empty version tag,
minimum version and options `None`. Its actual HRESULT is **0x80670016**,
`STATEREPOSITORY_E_DEPENDENCY_NOT_RESOLVED`; the owned helper exits naturally
with the diagnostic refusal code. A bad-hash negative control makes no API
call. Current-user metadata contains the matching Framework but no qualifying
1.6 DDLM. The pinned [1.6.9 bootstrap source](https://github.com/microsoft/WindowsAppSDK/blob/v1.6.9/dev/WindowsAppRuntime_BootstrapDLL/MddBootstrap.cpp)
uses lifetime-manager resolution for requested 1.6 even on Windows 11. This
supports an unresolved DDLM prerequisite; it does not identify which internal
candidate-search branch ran. An earlier inference from a floating source branch
is explicitly retracted in the private evidence.

A preregistered private A/B keeps the linked production view, client, contract,
SDK version, manifest and observer route identical. The framework-dependent
baseline reproduces the runtime prompt and records no constructed/loaded-view
journal. The only treatment property is `WindowsAppSDKSelfContained=true`,
with isolated build output. Its Debug ARM64 build exits 0 with zero warnings
and errors. The actual treatment reaches bound `constructed` then `view_loaded`
journals, exposes the exact nonce/PID window and expected P2 UIA controls, and
closes naturally with exit 0. Source/runtime pins and task/process cleanup pass.
No-prompt alone would not satisfy the acceptance criterion.

Checkpoint `043666bc` applies that single executable deployment setting. Its
fresh native Windows ARM64 gate passes **194/194**, zero failures/skips, and
the matching Debug ARM64 build exits 0 with **zero warnings and errors**.
The exact committed source is checked before/after; the first preflight
incorrectly used live, subsequently edited documentation hashes and refuses
before either dotnet command. That failed instrument is retained; deriving
the expected hashes from the immutable Git checkpoint fixes only the binder.

Native SDK files now ship beside the app using supported registration-free activation;
no machine runtime installer or package registration is required by this UI
slice. **.NET 9 remains a separate prerequisite.** Bundled SDK servicing follows
the app's pinned NuGet version and redistribution. The A/B proves private
linked-view delivery; product P1 and complete P2 qualification follow below.

Preregistration, actual dialog/API receipts, pinned source correction, A/B
output and before/after inventories are retained under support
`orchestration/evidence/codex-windows-ui-20261015/`. No saved configuration,
credential, server or provider is accessed and no machine software is installed.

## Current-product P1 UI observation

The SDK-bundled product at `043666bc` passes the actual same-user Session 2
observer. Exact owned native HWND-to-UIA discovery finds the expected Commandem
window. The visible setup inputs include the URL field and protected password
field, HTTP consent is off, refresh is disabled, and Save/Forget are enabled.
Only control metadata is read; the password's value is never requested.

The observer collapses setup locally and verifies visible Needs attention (0),
Active (0), Idle (0) and the empty snapshot message. It selects Inbox and sees
the visible empty state with Approve/Dismiss disabled. The observer exits 0;
the owned product closes naturally with exit 0 and no forced cleanup. A separate
Session 0 negative exits with its expected unobserved code and launches no app.
All 114 source and 264 product/5 observer runtime hashes are unchanged; settings
remain absent and final owned task/process/compiler counts are zero.

This qualifies the disconnected product setup/status/inbox UI, alongside the
native generated-contract/HTTP tests. It does not claim a configured connection,
real-server UI or provider execution. Actual receipts and pinned observer source
are under support `orchestration/evidence/codex-windows-ui-20261015/` in
`p1-current-f080c8aa3092417b97d339c2503079e1/` and `p1-product-observer/`.

## P2 native view controls

The frozen pre-fix view is built separately with the same bundled SDK and
fixture as the current view. Its selection control delivers two session-list
reads but only one transcript read after New chat and same-row reselection:
an actual native selection RED. The reset control first observes nonempty
sessions, transcript, approvals and roadmap, then replaces the connection.
With no fresh reads, the transcript clears but the three lists remain: an
actual native reset RED. Each owned host closes naturally with exit 0; the
probe's expected semantic failure remains nonzero, with no screenshot claim.

The first selection attempt is retained as an instrument failure: after the
provider menu closes, the next UIA control lookup is absent before any API
read. A bounded event-driven readiness check for that same control permits
the matching attempt to reach the unchanged semantic assertion. This does
not establish the internal cause of the transient UIA omission.

The current-view Full run passes those same selection/reset controls, including
all four cleared surfaces before any new read. Actual chat rendering contains
the two prior messages, the new prompt and completed answer exactly once.
Allow/deny, roadmap and confirmed stop/enqueue deliver the exact five synthetic
mutation calls. Switching to read scope still permits reads while all six
mutation controls remain disabled and mutation calls stay zero. These are fake
API/view interactions; production HTTP authorization is covered separately.

The first eight native PNGs are retained but fail visual acceptance: substantial
transparent canvas hides black labels in the viewer, and some captures show the
previous Pivot tab's underline and largely absent content. Readiness from UIA
realization plus two rendering frames was insufficient for those snapshots.
No product layout defect is inferred. Functional GREEN is not substituted for
readable screenshots; a separate capture-only repair follows below.

Sources, preregistration, negative receipts and per-criterion grading are under
support `orchestration/evidence/codex-windows-ui-20261015/p2-functional/`.

## Capture repair and final eight-image qualification

The private fixture paints its captured root with the actual opaque application
theme brush. It binds the selected Pivot item and generation to its loaded
event, then samples actual rendered BGRA buffers on rendering events. Three
consecutive identical full buffers and dimensions are required, within 30
samples and ten seconds, with the page and fixture unchanged throughout.
The loaded event alone does not establish animation completion. No global
animation setting, product view source or saved image is changed.

Before the full run, a fresh opposite-page sample captures read-only Approvals
and Roadmap. Both have correct selected-tab indicators, readable distinct
content and completely opaque pixels. Their decoded PNG buffers match the
last three native render-buffer hashes. Independent metadata and visual checks
pass; the sample takes nine and eleven render observations respectively.

A later Full attempt is preserved as an instrument failure before any PNG:
the native transcript exposes no ScrollPattern. The observer instead uses its
actual TextPattern range to scroll to the bottom and verifies the completed
answer through visible ranges. No scroll percentage is invented. The final
chat image shows that answer; its first history line is normally clipped above
the scrolled viewport, while UIA separately verifies all four messages/fragments
exactly once. Capture code and the already qualified two-page sample stay
unchanged during this observer correction.

Final Full nonce `031b4d0e6ccf4d69be3801075dff77df` passes the unchanged semantic
controls, five exact dispatch fake mutations and zero read-scope mutations.
It produces exactly eight fresh **1132 x 867** view-only native PNGs: chat,
approvals, roadmap and actions in both modes. Each is individually inspected;
the intended page, synthetic content, scope reasons and disabled read actions
are readable. The observer/controller and owned fixture exit naturally with 0,
without timeout or forced cleanup. Source/runtime hashes are unchanged and
final owned task, process and compiler counts are zero; the VM slot is released.

Durable PNGs and their manifest are under support
`orchestration/screens/windows/031b4d0e6ccf4d69be3801075dff77df/`.
Actual receipts, preregistration, convergence records and retained failures are
under `orchestration/evidence/codex-windows-ui-20261015/p2-capture/`.
These qualify a synthetic linked production view, not real-server/provider
execution, production desktop pixels, x64 builds or physical hardware. No
saved connection or credential is read and no machine software is installed.

## x64 cross-build and ARM64-hosted validation

Mission `m-eced4d8a`, task `t-727a80d4`, separates the VM-doable portion from
the owner-required real x64 device receipt. The immutable integrated baseline
`e80e6e31` fails an ordinary Debug build with `-r win-x64` and `NETSDK1032`:
the RID conflicts with the hardcoded ARM64 platform target. No platform override
is used to conceal that mismatch. The evidence controller exits 0 because it
collected the expected failure; the actual baseline build exits 1.

Checkpoint `86db43b3` selects the platform target from the RID, retaining ARM64
as the default. Both the explicit x64 build and the default build exit 0 with
zero warnings/errors. All 38 native PE files, including the x64 apphost, are
AMD64; the default apphost remains AA64. The same grader rejects that ARM64
apphost as x64. Managed IL-only/AnyCPU files are classified separately, not as
native x86 dependencies. These builds use SDK 10.0.301 from the repository root.

The exact tracked `validate.ps1 -RuntimeIdentifier win-x64` also terminates
naturally with exit 0 from `windows/`, where `global.json` selects SDK 9.0.315.
Its tests pass **194/194**, zero failures/skips, including the owned synthetic
Credential Locker case; its Debug x64 build has zero warnings/errors. The
script requests `--arch x64` and emits results under `TestResults/win-x64/`.
Actual testhost CPU identity was not captured: the bounded WMI instrument fails,
and VSTest reports its runner as ARM64. This is a Windows test pass with an x64
request, not proof that the tests executed as AMD64. The product's process
architecture requires a separate runtime observation.

The first validator launcher loses its native exit code after termination;
its passing test/build output is retained but does not qualify script exit 0.
A launcher retaining the process handle obtains the actual natural exit 0 on
the matching run. No tracked source change or additional test case is involved.
The in-memory PowerShell parser preserves the tracked script's file/root context
without changing machine execution policy. Existing x64 .NET 9.0.17 is used;
no SDK/runtime installer or package registration runs.

Three pre-native admission controls also pass: `win-x86` is rejected before
the script body, the omitted argument selects ARM64, and uppercase `WIN-X64`
normalizes to `win-x64`. A private command-resolution sentinel prevents any
native command in those controls. Failed private exception-type resolution and
an incorrect derived audit field are retained before the corrected controls;
the tracked validator is unchanged throughout.

The recovered product UI receipt records an actual AMD64 process on the ARM64
host: `GetProcessInformation(ProcessMachineTypeInfo)` returns `0x8664`, while
`IsWow64Process2` reports native machine `0xAA64` and raw process field `0x0000`.
The latter is recorded without treating it as an x64-emulation failure. Exact
owned PID/birth, executable/runtime hashes, owner-token check and Session 2 agree.
The visible disconnected setup has protected password input, HTTP consent off
and refresh disabled. Local setup collapse exposes all three status buckets and
the empty snapshot; Inbox shows its empty state and disabled Approve/Dismiss.
The product and observer close naturally with exit 0, without timeout or forced
cleanup. The Session 0 negative launches no product and reports unobserved.

This positive run finished before the Mac app relaunched. Its completed remote
receipts are recovered, not replayed. A fresh post-relaunch census finds no
leftover owned tasks, product, observer or compiler processes. Source/runtime
pins and absent settings remain unchanged. The first Session 0 launcher had
read a WinExe's output before it completed; its instrument failure is retained,
and explicit process waiting qualifies the matching negative. The x64 smoke
uses no saved token, real server, provider, or P2 mutation and is not full P2
interaction or physical-device acceptance.

Final post-relaunch closure binds the clean `86db43b3` checkpoint, all 114 source
and 269 runtime hashes (264 product plus five observer files), absent settings,
and zero owned tasks, products, observers, testhosts or compiler processes. The
VM slot is released. Subsequent repository changes only record documentation
and the roadmap; the qualified product and validator source bytes are unchanged.

Preregistration, baseline/build grading and validator receipts are under support
`orchestration/evidence/codex-windows-x64-20261015/`. See
[the release gate](../docs/windows-x64-release-gate.md) for the remaining native
x64 versus physical-hardware checks. Neither cross-build nor emulation completes
the owner's real-device release requirement.

## P3 baseline and state-preserving automatic refresh

Mission `m-eced4d8a`, task `t-3864e422`, follows the owner's comparison with
Android P2 and the web client. Immutable baseline `26ea074b` delivers the
measured Demo/codex context and actual Approvals/Chat selections. Both automatic
fake read counts remain zero. Existing manual buttons then deliver approvals,
sessions and transcript reads through the same API. Two known history messages
render in one read-only text box; distinct accessible message cards, speaker
labels and body elements are absent. The actual product's direct outer tabs
are exactly Status, Inbox and Workspace. These qualify the three intended
behavioral REDs before treatment.

The functional host closes naturally 0; its expected semantic refusal is
wrapper exit 80 and outer PowerShell exit 1. The separate root-menu controller
loses `Get-Process.ExitCode` and remains a failed metadata instrument. Its
observed old menu still qualifies the semantic RED: the exact source-bound
single-action observer task completes with result 0, the completion marker is
fresh, and the product closes naturally 0 with pins and cleanup intact. That
does not turn the original failed controller receipt into a PASS.

Checkpoint `b0c8d069` replaces nested pivots with direct navigation, adds actual
message items and refreshes only the selected section. The recurring interval
is 30 seconds after completion; chat context edits coalesce for 350 milliseconds.
Per-loop singleflight and cancellation are tested with a controlled delay and
late fake results, not wall-clock speed. Selected session, draft, history and
uncertain retry identity survive session-list refresh. System/tool roles keep
their labels; unknown roles use neutral Message while retaining original state.

Review of the new refresh path produces three additional actual fake-test REDs:
401/403 session failures and a denied permission probe combined with a separate
list failure leave old allowed action state visible. Publishing the fresh probe
independently and applying the existing refusal policy fixes those cases. All
11 session-refresh cases then pass; 18 callback/presentation cases also pass,
zero failures/skips and zero final compile warnings. This uses a private .NET 10
portable test host referencing the exact .NET 9 Client, with no Locker or UI
execution claim. The first draft compile error and an analyzer-warning run are
retained; neither is called a semantic RED or a zero-warning pass.

The native Windows VM suite on `b0c8d069` then passes **223/223**, zero failures
or skips: the exact previous 194 plus the 29 new cases. Tests request ARM64;
actual testhost CPU identity is not separately measured. The first product
build fails `CS1503`: the new layout helper passes a `UIElement` to
`Grid.SetRow`, which requires `FrameworkElement`. Narrowing that helper's
parameter type is the complete correction; every caller already supplies a
framework element. No Client, test, contract, fixture or Locker bytes change,
so the 223-case evidence can be reused by exact input equivalence, not called
a rerun on the corrected commit. The failed build is retained.

Fresh product builds and full-shell UI/capture qualify separately. The
same production shell is linked into a private supplied-client fixture; its
constructor creates no connection store or credential vault. Source binding
uses immutable checkpoint files, with explicit Git LF/Windows CRLF mapping.
Evidence and preregistration: support
`orchestration/evidence/codex-windows-p3-20261015/`. See
[the parity design](../docs/windows-p3-parity.md) for scope and refresh limits.

The corrected product checkpoint `25e40711` and its exact linked-shell fixture
both build Debug ARM64 with **zero warnings/errors**. Immutable 118-file source
binding passes; product and fixture each have 264 pinned runtime files. The
initial private resource preflight had compared Git LF bytes with checked-out
CRLF bytes and refused before any test/build. Explicit content-preserving
newline mapping corrects only that instrument; the refusal remains retained.

The first two-page capture sample passes actual visual and native-buffer checks:
Status shows all three buckets/cards and Needs you shows a synthetic review
item with disabled actions. All six navigation destinations stay visible.
Both 1164 x 903 PNGs are opaque and decode to the last three equal native BGRA
buffers, with the actual selected screen reference, loaded state and generation
held stable. Host and wrapper close naturally 0, no mutations, unchanged pins and
clean task/process census. This qualifies capture design, not the full workflow.

Two later Full attempts remain failed instruments. The first cannot bind its
interactive wrapper and launches no app; its discovery cause is unproven.
One unchanged retry gets past discovery and actually opens Chat, then waits on
stale fixture telemetry. Navigation with a blank project makes no API call, and
the private selection handler had never published the new section. The final
state confirms Chat selection; no product navigation defect is inferred.
The private handler now publishes navigation changes. A new small-sample
control requires actual empty Chat selection/header, fresh navigation telemetry
and zero additional fake calls before any complete capture run. Product code,
native test inputs and the accepted product build are unchanged by that repair.

The repaired two-page sample then passes, including actual empty Chat selection
with fresh navigation telemetry and no additional API call. A fresh Full reaches
automatic reads, the session reset/reselect control and exactly four completed
message cards, then fails before the first Chat pixel sample. The failed run
records one fake chat mutation and only two images; it is not the full workflow
or an eight-image pass. Stage-only diagnostics reproduce the failure in the
private event-only Loaded waiter: at its timeout the same selected Chat element
reports loaded, visible and correctly sized, with dispatcher access and zero
frame requests. That receipt alone does not explain the missing callback. The
private readiness repair checks actual state on Loaded, LayoutUpdated and one
queued UI turn, retaining the ten-second bound and every buffer/selection guard.
Its detached-element refusal and three-page sample are separate gates before
another Full attempt. All failed instruments remain recorded.

That first readiness repair still times out, while its detached-element
negative correctly refuses capture. A trace-only sample then isolates the
observer's effect: the same Chat element reports loaded before registration,
unloaded immediately after adding the private Loaded handler, and loaded again
immediately after removing it. Its visual ancestry, root, reference and bounds
stay unchanged; the queued check also sees the perturbed false state. This
convicts private handler registration as the trigger without claiming an
underlying WinUI implementation cause. The narrow treatment checks actual
loaded/visible state before attaching any handler; actually unloaded elements
retain the bounded wait and refusal. Capture buffers and Full assertions are
unchanged.

The matching three-page sample `730d44ec` passes before another Full run.
The same helper refuses a detached, unloaded element after its ten-second
bound, producing no frames or pixels. Actual Chat, Status and Needs you take
the already-loaded fast path without attaching handlers. All three fresh
1164 x 903 PNGs are opaque and decode exactly to the last three equal native
buffers; selected identity, loaded state and generation remain stable. Root
and independent reviewers view every image. The sample makes zero mutations,
closes naturally 0 and retains unchanged source/runtime pins with clean
task/process census. Its fresh source-bound gate admits Full; it does not
itself establish the remaining workflows or eight final screenshots.

## P3 final native UI and screenshot qualification

Product checkpoint `25e40711` passes fresh Full dispatch `819eb199` and read
`dcee6bdf` through the same production shell and supplied synthetic API. Native
UI assertions verify all six flat destinations, automatic reads, sole-session
reset/reselect, four distinct completed message cards without duplicate live
text, approval decisions, read-only roadmap and stop/enqueue. Dispatch records
exactly Chat 1, Decision 2, Kill 1 and Enqueue 1; its separate reset epoch makes
zero mutations and clears four prior surfaces before releasing fresh responses.
Read scope makes zero mutations and leaves all six action controls disabled.
Both hosts, wrappers and controllers exit naturally 0, without forced cleanup.

Exactly eight fresh **1164 x 903** PNGs are individually viewed by root, the
owner's-eye parity reviewer and the independent evidence reviewer. All selected
navigation/header/content combinations agree, four Chat messages and the
composer are readable, and read-scope reasons and disabled buttons are visible.
Every opaque PNG decodes to the last three matching native BGRA buffers, with
actual loaded state, selected reference and generation stable. The durable
gallery contains only the accepted six dispatch and two read images, each
hash-identical to its raw capture:
`orchestration/screens/windows/819eb199a16645879f955df32f75dd29/`.

The final read-only closure binds clean VM source `25e40711`, all 118 source
files, 264 product and 264 linked-fixture artifacts. Settings remain absent;
owned task/process/compiler counts are zero and the VM slot is released.
Subsequent changes only record documentation and this mission's result. The
223-test result remains the actual run on source-equivalent `b0c8d069`, not a
rerun on the corrected commit; actual testhost CPU remains unknown. ARM64 Debug
product and fixture builds have zero warnings/errors. All negative and failed
instruments above remain retained under support
`orchestration/evidence/codex-windows-p3-20261015/`, alongside
`independent-final8-closure-grade.json`, `ROOT_FINAL_VISUAL_GRADE.json` and
`OWNER_EYE_FULL8_REVIEW.json`.

Task `t-3864e422` is complete for synthetic native presentation and the qualified
client behavior. These checks do not contact a real server or provider, read
saved credentials, install software or qualify physical x64 hardware. Task
`t-727a80d4` remains open; the earlier x64 VM evidence identifies its own source
checkpoint.

## Owner-eye presentation polish

Mission `m-eced4d8a`, task `t-22281744`, follows review of the integrated P3
screenshots. Immutable baseline `aa887337` reproduces all five reported
defects with actual delivered data: one item says **1 items**, all six panes
have a 56-pixel heading/body gap, unavailable history stays visible, disabled
inbox actions lack a nearby explanation and recent times show locale-dependent
absolute captions without bound tooltips. An available cursor is an opposite
control. The first private adapter failed on serializer `ArrayList` values;
accepting enumerable arrays while refusing malformed strings/dictionaries fixes
that instrument, not the product or predicates. Both receipts remain retained.

The treatment uses a shared pane inset, singular count helper, cursor-dependent
history visibility and a nearby explanation of the inbox's read-only preview
limitation. It does not mislabel dispatch tokens as read-only. One timestamp
formatter supplies recent relative captions and invariant absolute tooltips
with UTC offsets. Existing public formatting controls first fail twice with
healthy absence controls. Three further failures convict a general parser
inventing missing date/time components; accepting only complete offset-bearing
wire strings corrects those cases. The final portable driver passes 35 cases:
31 new repository cases plus four existing-API witnesses. It does not establish
native UI or Locker behavior.

Review also finds an unshipped draft caching relative words across refresh
failures. A preserved draft preimage plus the same injected clock seam actually
fails four age checks after a five-minute advance and failed native refresh.
The corrected presentation retains original instants and reprojects inbox cards.
Matching native controls then render ages 7/5/5/7 minutes and retain the original
absolute tooltips. Actual visible zero/one/two-item labels and single-message,
approval, task and mission metadata pass. The exact private data-reset routine
clears captions, cards and tooltips; this is not a credential-removal claim.
Only presentation time is injected; OS time and refresh/deadline policies stay
unchanged. This draft regression is not attributed to the shipped P3 baseline.

Checkpoint `508b747d` passes **254 fresh Windows VM tests**, zero failures/skips,
including the previous 223, 31 new presentation cases and the GUID-owned native
Locker case. Tests request ARM64; actual testhost CPU identity remains unmeasured.
The ARM64 Debug product, clock fixture and normal linked-shell fixture each
build with **zero warnings/errors**. These are direct current-checkpoint runs,
separate from the historical P3 test reuse above.

The matching native sample passes all five predicates. Every pane's measured
outer heading/body/first-action delta is zero physical pixels. Actual bound
snapshot, receipt and card tooltips contain their original absolute instants;
the available cursor remains visible/enabled while unavailable history is hidden.
The same capture helper refuses a detached element before producing pixels.
Root and independent reviewers view the fresh Chat/Status/Needs-you sample;
its opaque PNGs equal the last three native BGRA buffers. A local gate-schema
mismatch stops Full before any VM call; adding equivalent compatibility fields
preserves the original approval and all assertions, then admits Full.

Fresh Full dispatch `2fc4938e` and read `6d59f3ba` pass all workflow and reset
controls. Dispatch records Chat 1, Decision 2, Kill 1 and Enqueue 1; the separate
response-gated reset epoch makes zero mutations. Read scope makes zero and
leaves all six mutators disabled. Every host, wrapper and controller closes
naturally 0. Root, the owner-eye reviewer and independent evidence reviewer
individually view all eight **1164 x 903** final PNGs. Each opaque PNG decodes to
the last three equal native BGRA buffers, with selected reference, loaded state
and generation stable. The gallery contains exactly the accepted six dispatch
and two read images, hash-identical to raw captures:
`orchestration/screens/windows/2fc4938ec8944847979ab05cdf2da959/`.

Final read-only closure binds clean `508b747d`, 119 source files and 264 artifacts
each for product, normal fixture and clock fixture. All hashes stay stable;
settings remain absent, owned tasks/processes/compilers are zero and the VM slot
is released. Subsequent repository changes only record this result and roadmap.
Evidence, preregistration, failed instruments and independent verdicts are under
support `orchestration/evidence/codex-windows-polish-20261015/`.

Task `t-22281744` is complete for the qualified synthetic native presentation.
No real server/provider, saved credential read, installer, physical x64 device
or timing-performance result is claimed. Physical release task `t-727a80d4`
stays open. [The polish record](../docs/windows-parity-polish.md) ranks remaining
Android/web parity gaps without implementing them.

## Assistant choices and richer replies

Mission `m-eced4d8a`, task `t-a1819960`, is qualified on product checkpoint
`a5681933`. **330 fresh Windows tests** pass with zero failures/skips: all prior
254 plus 76 new cases, including the owned synthetic Locker round-trip. ARM64
Debug product and linked fixtures build with zero warnings/errors. Apphost PE
values are ARM64; actual testhost CPU was not separately measured. Portable
qualification passes 98 cases (76 new repository cases plus 22 private witnesses)
and makes no native UI/Locker claim.

Final dispatch `506bdfb7` and read `d7f8bd1d` qualify the supplied-API workflows.
Dispatch retains the prior five mutations, then one edited reply sent only by
explicit Send; its separate response-gated reset epoch adds zero (5 + 1 + 0).
Read retains two zero-mutation API epochs, all six disabled mutators and its
server reason while local choices/draft edits remain available. Actual controls
qualify source-reference/epoch identity through prepend, refresh and reset,
source-order duplicate multi labels, literal user/code/empty opposites, native
rich styles, collapsed/expanded generated details, long-body expansion and
completed live tool details without a duplicate reply.

Exactly **16 original 1164 x 903 PNGs** are individually viewed by root and the
independent UI reviewer. Each opaque PNG decodes exactly to its last three equal
native BGRA buffers, with selected reference, loaded state and generation stable.
The durable gallery contains only accepted six standard dispatch/two standard
read images plus single/multi/detail/long feature images in each mode:
`orchestration/screens/windows/replies-20261016-final16/`.

The trigger is the owner's Android/web parity review. Immutable integrated
baseline `58aa5aeb` actually fails two existing-API witnesses: recognized
assistant fences remain in display text and completed live tool details are
lost; six healthy witnesses pass. Matching native baseline receives six history
cases and lacks five expected features (single/multi choices, native rich text,
generated detail expanders and long-body folding), while user/code/empty
opposites remain literal. The treatment shares one parser, stages editable
choices without auto-send and renders a native allowlist over existing generated
payloads. No wire fields or production dependencies change. See
[the behavior record](../docs/windows-reply-presentation.md).

Preserved unshipped drafts first fail image-literal, truncated-code and
unconsumed-decision-fence controls (2, 2 and 4 failures), then pass their matching
controls. A real native component separately delivers a retired checkbox event
after view rebinding: before the guard it contaminates the current selection;
after the guard it is ignored while current selection works. This convicts an
unshipped component regression, not ordinary reachability in shipped baseline
58, whose workspace normally replaces a row for a new source. The FontWeights
namespace compile failure and private fixture list/bundle preparation failures
are retained as instrument/compilation failures, never semantic REDs.

Failed samples `48238c87` and `968ddc85` expose detail viewport visibility.
A diagnostic shows the exact native fields can be scrolled into view. A later
target-scroll diagnostic is noncausal because its fields are already visible
before each action. A detail-only final predicate read is separately validated
by seven true/false/no-signal/exact-evidence controls; successful sample `b6616bc6`
does not use that fallback. Read `6d9c9190` still refuses visibility. A known-offset
control `50334d99` qualifies one real bottom TextRange scroll, but sample `db3fbb0e`
then passes and read `93f760fa` still refuses. The latter records incomplete
glyph bounds (output 4 pixels, path offscreen) after the action despite expanded
peers and a TextPattern. These are retained negatives; no failed partial PNG
enters the final gallery, and peer availability is not accepted as readiness.

The installed SDK 1.6.250602001 template is hashed (`fc92fb42`) and inspected.
Its expanded state makes content visible before its state storyboard completes;
visual-state notification alone does not establish that completion. A private
observation relay therefore captures actual storyboard completions and requires
current source/epoch/live template parts, interpreted full local clip geometry,
zero transform and three distinct real Rendering frames matching within 0.01 DIP.
Unsupported/absent expected clips refuse. Cached readiness permanently invalidates
on later collapse; reset removes handlers. It changes no product, animation,
focus or scroll property. The external test still performs one real bottom scroll
and the unchanged all-five-field/finite-text visibility check with its 20-second
bound. Local presentation readiness does not claim instantaneous viewport scroll
completion or a timing benchmark.

Actual native controls `b828e364` discriminate the old peer condition: both peers
are expanded/current/visible, yet the second storyboard is active, has no captured
completion and its local content does not fit; readiness refuses. Both recorded
TranslateY values are zero, so no measured nonzero progression is claimed. Later,
both captured completions plus interpreted InsetClip containment and three real
frames pass. Initial collapsed, same-reference collapse-after-ready and reset
controls refuse; callbacks unsubscribe. Fresh sample `66c059e6` passes 31 steps,
the detached-element negative and three root/independent visual/native-buffer
grades before a new source-bound gate admits the final read run. Exact historical
timeout animation/layout/provider cause remains unknown.

The observational fixture has a fresh zero-warning ARM64 build; only its private
DLL/PDB differ, and its other 262 artifacts and all production inputs match the
qualified original. Dispatch retains its original App/probe/fixture binding;
read uses the new one. Their per-unit manifests disclose both maps, with no
same-binary or dispatch-rerun claim. The native 330 result and product build are
direct original runs, not repeated for this private observation-only change.

Final read-only closure `21cd46b1` verifies clean `a5681933`, 123 source files,
264 product artifacts, both 264-file fixtures, four effective eight-file private
source maps and both actual UI launch inventories. Settings stay absent;
owned tasks/processes/compilers are zero, no cleanup signals are sent and the VM
slot is released. Subsequent repository edits are documentation and this mission's
record only. Evidence, preregistration, negative receipts and independent grades
are under support `orchestration/evidence/codex-windows-replies-20261015/`.

Task `t-a1819960` is complete for this synthetic native client qualification.
No configured real-server/provider session, network-traffic measurement,
installer, physical x64 or performance result is claimed. Physical release task
`t-727a80d4` remains open. At that checkpoint, pairing/device management was
next; project discovery, run history and roadmap rollups were deferred.

## Pairing and device-management qualification

The subsequent unit is task `t-8704cddf` under the same stable mission. Its
causal controls, focused and native results, instrument failures, screenshots
and remaining limits are recorded in
[Windows pairing and devices](../docs/windows-pairing.md). Historical counts
above remain attached to their original checkpoints; they are not a result for
this unit. Source-bound raw receipts live under support
`orchestration/evidence/codex-windows-pairing-20261016/`.

## Project discovery qualification

The next separate unit is `t-00c24cae`. Its declared controls, current gate status
and limits are recorded in [Windows project discovery](../docs/windows-project-discovery.md).
Historical counts above do not qualify the new picker; source-bound receipts are
under support `orchestration/evidence/codex-windows-projects-20261016/`.

## 2026-11-25 Windows Remote stage A0

Stage A0 of the Windows release plan validates the November 24 in-turn approval,
SPKI pinning, and HTTP host-policy increment. The tested main commit was
`7ba017e6d09d2840b09694d4ad7cc94d46a68c53`. An incremental Git bundle was
sent by SCP, verified by SHA-256 in the guest, and checked out in an isolated
directory under `C:\cm\codex`. The existing checkout was preserved. No GitHub
credentials were transferred and no tools were installed.

The Windows 11 ARM64 VM used .NET SDK 10.0.301 with the existing .NET 9
runtimes. PowerShell's effective policy was `Restricted`. The documented
inline equivalents of `validate.ps1` ran with the same architecture, two
MSBuild workers, test-before-build order, and separate native exit statuses.
The measured wall times below include restore and compilation.

| Architecture | Tests passed / failed / skipped | Test wall time | WinUI Debug build | Build wall time | Executable PE machine |
| --- | --- | ---: | --- | ---: | --- |
| Native ARM64 | 694 / 0 / 0 | 26.91 s | 0 errors, 0 warnings | 49.94 s | `0xAA64` |
| x64 under Prism | 694 / 0 / 0 | 28.89 s | 0 errors, 0 warnings | 42.15 s | `0x8664` |

Both test sets include 31 `ChatConfirmationTests` and 61
`TransportSecurityTests`. VSTest diagnostics for the x64 pass show that the
ARM64 SDK selected and verified the installed x64 `dotnet.exe` for testhost.

The mutation control removed the `api/chat/decision` POST and its dependent
receipt check in the guest checkout only. The mutated code compiled. The
focused ARM64 run exited 1 after 12.56 s with 24 passed, seven failed, and
zero skipped. Both Allow and Deny wire cases saw GET alone where they
expected GET and POST. Five receipt/refusal cases also failed. After
restoring the original file byte for byte and checking its SHA-256, all
31 confirmation tests passed in 5.82 s. The guest source checkout was clean
afterward.

A0 required no product compile fixes and exposed no required server change.
Live server interaction, interactive WinUI validation, and physical x64
acceptance remain separate gates. Raw output, TRX files, the x64 test-host
trace, and the mutation receipts are under
`orchestration/evidence/windows-a0-20261125-7ba017e6/` in Commandem support.

## A8 native ARM64 MSIX lifecycle

The Windows 11 ARM64 VM ran the matrix from the signed-in desktop session
with its existing self-signed development certificate. Test package names
were unique, and the test used the production settings and Credential Locker
implementations with a synthetic token and URL.

| Step | Observed result |
| --- | --- |
| Fresh beta.1 install | No fixture settings or credential before seeding. Settings and Locker round-tripped after seeding. The JSON held no token. |
| Alternate beta.2 family | The full-trust app could still read both the fixture settings and the Locker entry. Changing the package family alone did not isolate these stores. |
| Red control in beta.2 | Keeping the settings and changing only the Locker lookup resource caused the retention check to fail. The original Locker entry remained accessible. |
| Same-family beta.1 to beta.2 | Upgrade from `1.2.1.0` to `1.2.2.0` kept the settings and token. |
| Uninstall and same-family reinstall | The package registration disappeared. After reinstall, the settings and Locker entry were both present. |
| Cleanup | The fixture explicitly cleared settings and the Locker entry, removed its packages and confirmed unchanged preexisting package registrations. |

Credential and settings retention are observations for this Windows
full-trust development package. Native x64 remains untested.

### A5 visible toast follow-up

An interactive scheduled task launched the unpackaged notification fixture,
hid its window, waited for the Windows notification-history entry, and
captured the lower-right desktop region. The image shows **Approval requested**
and **Open Commandem to review this item.** This verifies visible delivery
from the native shell with a synthetic inbox response. Installed-package
click-through remains unverified.
