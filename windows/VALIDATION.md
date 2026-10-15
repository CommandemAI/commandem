# Windows Phase B validation record

Roadmap: `m-eced4d8a`, Phase B task `t-38c44240`. Use stable identity when
resolving the mutable display number.

Trigger: the owner selected a native WinUI 3 client over the shared versioned
API. This slice owns setup, protected credentials, status buckets and a read-only
inbox. It does not implement Go services, provider execution or dispatch.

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
This read-only preview does not consume that probe or enable mutation actions.
Any actual server 403 reason is preserved. No guessed scope or fabricated
server receipt is displayed.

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

## UI observation limit and cleanup

The app window has **not been observed**. The SSH host is in Session 0; a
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

## Independent current-main qualification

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
failure. The UI remains **unobserved**, with no claim of visual acceptance.
Canary criteria, raw receipts and grading are retained under support
`orchestration/evidence/codex-winui-p1-20261015/ui-delivery/`.
