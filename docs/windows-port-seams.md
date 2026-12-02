# Mission 586 task 1: Windows CLI build seams

## Trigger, evidence, and mechanism

The requested Windows ARM64 and x64 build lane initially failed on Unix-only
`syscall.Flock`, priority calls, process attributes, and signals, plus missing
Windows action and service implementations. After those failures were removed,
the CLI exposed additional detached-process and private scratchpad seams.

The change isolates those implementations behind platform files. Darwin and
Linux function bodies are preserved, with file-lock calls routed through a
small wrapper over the same `flock` operations. Windows implements file locking,
process identity probes, and background priority using the existing `x/sys`
dependency. Operations requiring unfinished Windows safety bridges return
explicit errors before launching a child or writing private content.

## Seams touched

| Package / surface | Unix mechanism retained | Windows behavior |
| --- | --- | --- |
| `internal/filelock` (new) | Blocking exclusive `flock`, nonblocking `LOCK_NB`, `LOCK_UN` | Real `LockFileEx` / `UnlockFileEx` across the full file range, including empty sentinels. Only `ERROR_LOCK_VIOLATION` means nonblocking contention; other errors remain errors. |
| `internal/store` | Existing `.lck` files, locking and unlock lifetime | Real file locks through `internal/filelock`. Existing API contracts remain: `Lock` returns failures, `TryLock` declines on lock failure, `WithLock` logs degradation before its best-effort callback. |
| `internal/policy` grants | Exclusive lock around permission read/modify/write | Real file locks; acquisition errors propagate. File names and permissions unchanged. |
| `internal/agents` state locks | Existing best-effort `flock` callback and permanent `.lck` identity | Real file locks; open/acquire failure returns a contextual error without running the callback. |
| `internal/agents`, `internal/approvals` PID probes | Signal 0 and `ps -p PID -o lstart=` for PID reuse checks | Real `OpenProcess` / zero-time handle wait for liveness and `GetProcessTimes` creation identity. Unknown liveness probe failures conservatively count as alive. |
| `internal/incognito` abandoned-owner probe | Signal 0, with EPERM counted as alive | Same native Windows liveness probe; uninspectable processes do not trigger abandoned-owner cleanup. |
| `internal/agents` subprocess lifecycle | `Setsid`, negative-PID SIGTERM, bounded wait | The Job Object launcher starts the child suspended, joins the process to a private job, and resumes it after verifying the thread. Cancellation and natural parent exit close the job. Native Windows verification is pending. |
| `internal/agents` memory watchdog | `ps` RSS polling, PID identity recheck, group SIGTERM then SIGKILL | RSS reads return an explicit unsupported error. A requested positive memory limit is disclosed as unsupported on stderr. |
| `internal/checks` check execution | `/bin/sh -c`, `Setpgid`, group SIGKILL, bounded wait | Explicit unsupported error before spawning: Windows shell execution and safe cancellation are not implemented. |
| `internal/lowpri` | Existing nice-19 `setpriority` and `getpriority` | Real `SetPriorityClass(IDLE_PRIORITY_CLASS)` and priority-class readback; existing opt-out and demotion message retained. Windows priority is not a measured Unix nice equivalence. |
| `internal/launchd` service paths / install / uninstall / status / logs | Darwin LaunchAgents / launchctl; Linux systemd user units | Every Windows service seam returns a contextual "not supported on Windows yet" error. No service files are written and no success is reported. |
| `internal/actions` app / terminal / provider sign-in dispatch | Darwin AppleScript and `open`; Linux terminal resolution and `xdg-open`; Unix `syscall.Exec` for sign-in | Terminal/app opens and sign-in process replacement return explicit unsupported errors. App-running probe is false because the macOS shell is absent. Existing command planning remains shared. |
| `internal/webverify` Chrome inspection | DevTools on inherited FDs 3/4, `Setpgid`, group SIGKILL cleanup | Explicit unsupported error for Chrome pipe transport and process-group cleanup; browser success cannot be reported through this seam. URL validation and HTTP liveness remain shared. |
| `cmd/commandem` run / detach | Shell process groups and session detachment, log redirection | Explicit unsupported errors before spawning. |
| `cmd/commandem` usage refresh | `script` PTY, process group, polling, group termination; detached auto-refresh child | Manual probe returns an explicit unsupported error. Auto-refresh prints an unsupported diagnostic and does not launch a child. |
| `cmd/commandem` roadmap background sync / locking | Detached `Setsid` sync child and existing per-project `.lock` flock | Background sync prints an unsupported diagnostic. Explicit sync uses real Windows file locking and aborts on open/acquire failure; Unix best-effort locking remains unchanged. |
| `internal/process` (new), `cmd/commandem` kill | Existing Unix signal operation | Signal / process-group kill returns an explicit unsupported error. The CLI reports it and refuses to label that live worker killed. |
| `cmd/commandem` private scratchpad append | Descriptor-pinned `openat`, `O_NOFOLLOW`, owner / link / identity checks, mode 0600 | Explicit unsupported error before any directory creation or append. Windows ACL and reparse-point validation remain unfinished. |
| `cmd/commandem` notifications | Darwin notifications and Linux `notify-send` | Explicit unsupported error; notification surface identifies Windows as unsupported. |
| `internal/privatedemo` ownership check (added later, missed by the original sweep) | `syscall.Stat_t` same-UID + single-hardlink check gating `Admit`, `CheckTree`, and `CheckBrake` | No Windows equivalent: `fs.FileInfo.Sys()` exposes `*syscall.Win32FileAttributeData`, not a POSIX UID/Nlink pair. Fails closed in `ownership_windows.go` -- `owned` always returns `false`, so every caller's admission gate is always refused rather than approximating ownership. |

This is an inventory of the seams changed to establish compilation, not a claim
that every platform assumption in the module has been converted. In particular,
existing non-Darwin fallbacks, shell commands, Unix approval sockets, Darwin
Keychain integration, filesystem permissions, and Windows executable discovery
still require a runtime audit. The existing CapBroker fallback outside Darwin /
Linux has no native peer-lineage probe; compilation does not validate that
security boundary.

## Validation and confidence

The initial Windows AMD64 build reproduced the reported compile failures. The
Windows AMD64 / ARM64, Linux AMD64, and Darwin builds all passed, as did
`go vet ./...` on the Darwin ARM64 host (Go 1.27.1). Formatting and diff checks
also passed. No dependency or module file was changed.

New file-lock tests use separately opened handles on an empty sentinel to prove
nonblocking contention, release, blocking acquisition, and closed-handle errors.
Windows-only tests cover refusal to spawn an unconfined agent, explicit service
and signal errors, and current-process identity. These are cross-compiled here;
native Windows execution is still required to validate Win32 runtime behavior.
All four Windows test binaries (locks, process probes, services, and the isolated
agent-spawn refusal test) compiled for AMD64 and ARM64.

The host test run passed `internal/filelock`, `internal/store`, `internal/policy`,
`internal/launchd`, `internal/checks`, `internal/lowpri`, and `internal/incognito`.
Focused CLI checks and the browser suite excluding socket-binding tests passed.

The full touched-package test gate is **not claimed as passed** in the restricted
worker. Existing `TestAppRunningDetectsMatchingProcess` fails because `pgrep`
cannot inspect the spawned fake process; `TestWriteListGetRemove` fails because
`ps` cannot read the live owner's creation time. Agent concurrency tests also
lose their `ps` creation identity and prune a live holder:
`TestPerProjectLock`, `TestWatchedChatsMayShareProjectButNothingElseMay`,
`TestGlobalCapBoundsDistinctProjects`, and `TestPerProjectCapOverride`. Focused
agent persistence, process-group cleanup, and injectable watchdog tests passed.
A direct `ps` call
returns `operation not permitted`. These Unix process functions were preserved;
the tests were not changed. A browser test missed in the first exclusion list
also failed at socket bind; the corrected exclusion covers every socket-binding
browser test. The orchestrator must run the complete existing tests outside this
sandbox, including approval sockets and HTTP fixtures, before accepting the gate.

## Remaining Mission 586 tasks 2-3

Task 2, "Prototype one shell stack against the existing stream and command
contracts": build a vertical Windows shell slice consuming the canonical
JSON/NDJSON contracts. Measure project status, one provider chat with stable
session identity, one approval round trip, and pane close/reopen. Compare a
native WinUI 3 candidate with a credible alternative before selecting the stack.

Task 3, "Implement Windows terminal, credential, tray, notification, and process
bridges": replace the explicit unsupported seams with reviewed bridges. This
includes ConPTY and Windows command quoting, Job Objects for descendant
containment and cancellation, a native RSS watchdog, Task Scheduler/service
lifecycle without respawning an intentionally killed runner, Credential Manager
or DPAPI, owner-only ACLs and reparse-point defenses for private state, tray and
notification lifecycle, and approval/peer identity transport. Audit AppData
paths and provider CLI discovery rather than assuming Unix shell commands or
POSIX file modes have Windows semantics.

Run file-lock and PID-identity tests on Windows 11 ARM and native x64, including
independent processes, access denial, cancellation with grandchildren,
sleep/resume, and installer repair/uninstall. x64 emulation is useful smoke
coverage but does not replace native x64 acceptance. This task establishes a
build lane; it does not claim a usable Windows agent runtime, desktop shell, or
release candidate.

## Native Windows ARM64 verification (Mission m-eced4d8a Phase A, 2026-10-15)

Everything above (and `docs/known-limitations.md`'s Windows entry) was
verified by CROSS-COMPILING from macOS -- `GOOS=windows go build`/`go vet`/
`go test -c` -- never by actually running the resulting binaries or test
binaries on a real Windows machine. The owner's Windows 11 ARM VM
(made agent-buildable for this Mission) closes that gap:
this section records what has now been run NATIVELY, not cross-compiled.

**Clean on a native run, no changes needed:** `go build ./...`,
`go vet ./...` (both exit 0, Go 1.27.2 windows/arm64), and the full test
suites of `internal/filelock`, `internal/stream`. `commandem.exe version` /
`projects --json` / `status --json` against an isolated, empty
`COMMANDEM_HOME` all behave correctly (`status` exits 1 with "no project
source available", the documented empty-registry contract -- not a bug).

**Real, previously-invisible Windows-only bugs found and fixed** (each with
a RED-before/GREEN-after test, commit history in `agent/claude-windows`):

1. **Test isolation was a complete no-op on Windows.** `os.UserHomeDir()`
   reads `USERPROFILE` there, never `HOME`, so the `t.Setenv("HOME",
   t.TempDir())` idiom this entire test suite relies on never reached
   `resolveDir`'s windows branch -- every native `go test` run resolved
   `Dir()`/`LogDir()` through the REAL `%LOCALAPPDATA%\commandem`
   regardless of isolation. This is the Windows instance of the exact
   hazard the project's own "Settings reverting = test leak" lesson
   already names for darwin/Linux, just never seen before because nobody
   had run native Windows tests. Fixed with `testHomeOverride()`
   (`internal/support/testguard.go`): under `testing.Testing()`, an
   isolated (diverged-from-startup) `HOME` now takes priority over the
   live `%LOCALAPPDATA%` on Windows too. `ExpandHome`/`CollapseHome` had
   the identical gap (direct `os.UserHomeDir()` calls) and got the same
   fix via a shared `currentHome()` helper.
2. **The `GuardTestWrite` safety net was inert on Windows.**
   `startupSupportDir()` (the reference point a test write is checked
   against, specifically to stop a test from clobbering the owner's real
   state) had no Windows case, so it could never correctly identify "the
   real support dir" there. Fixed by mirroring `resolveDir`'s own
   `windowsStateDir` call.
3. **`LogDir()` had no Windows case at all** (unlike `Dir()`, fixed for
   Mission 827): logs landed in a dotfile-style
   `%USERPROFILE%\.local\state\commandem\logs` instead of alongside
   `Dir()`'s own `%LOCALAPPDATA%\commandem`.
4. **`ExpandHome` only recognized `"~"` + the host's native separator**
   (`"~\"` on Windows), but `CollapseHome` -- and every manifest/doc in
   this codebase -- stores a tilde path with a forward slash
   (`"~/Code/x"`). A forward-slash tilde path silently failed the prefix
   check and was returned UNCHANGED, reopening the exact
   `"<repoPath>/~/Code/x"` doubled-path bug `CollapseHome`'s own doc
   comment already names as the thing it exists to prevent -- just for
   the one separator Windows uses natively.
5. **Three `internal/registry` tests embedded a raw Windows path
   (containing backslashes) into a double-quoted TOML string** via naive
   Go string concatenation -- invalid TOML (`\U` starts a Unicode
   escape), so the fixture never parsed on Windows. Switched to TOML
   literal (single-quoted) strings, which the TOML spec itself
   recommends for exactly this case. Production manifest writes were
   never affected (`Register` already uses the real `toml.Encoder`).
6. **A POSIX-permission-bits assertion doesn't hold on NTFS**
   (`internal/store`'s `TestWriteAtomicCreatesFile`): Go's `os.FileMode`
   on Windows synthesizes a value from the read-only attribute alone, so
   a requested `0o755` is never reported back literally. Skipped just
   that one assertion on Windows; the content and tmp-cleanup checks in
   the same test are unaffected.
7. **`test/e2e`'s binary-build harness needed a `.exe` suffix on
   Windows** (`go build -o <explicit-path>` does not auto-append one the
   way the package-name-inferred default output does), and every spawned
   subprocess needed `USERPROFILE` set alongside `HOME` in its minimal
   env, for the same reason as finding #1 -- but this time in PRODUCTION
   code running as a real subprocess, not a test binary, so
   `testHomeOverride` does not apply. Added a shared `baseEnv(home)`
   helper and pointed the four `e2e_test.go` subprocess-launch sites at
   it; `test/e2e`'s core verb tests (`TestVersionAndEmptyRegistry`,
   `TestAddAndProjects`, `TestStatusRuns`, `TestStatusSince`,
   `TestHelpAndUnknownVerb`) now pass natively.

**Support path fixtures.** The four historical macOS-path failures
(`TestDirAndPathHonorHome`, `TestDirIsUnderExpectedBase`,
`TestLogDirIsUnderExpectedBase`, and `TestPathNestedParts`) were fixed in
`186294228`. They now assert native paths. The Ubuntu portability job runs
the `internal/support` package with the isolated test runner, along with
the locking, priority, journal, account, and Claude history packages.

**~20 other `test/e2e/*.go` files** construct a subprocess env inline the
same ad-hoc way `e2e_test.go` did before fix #7 (`[]string{"HOME=" + ...,
"PATH=" + ...}`, no `USERPROFILE`) -- `grep -rl '"HOME=" + ' test/e2e/*.go`
finds them. NOT migrated to `baseEnv` in this pass (bounded scope); they
likely need the same fix to pass natively on Windows.

**Native rename follow-up (qualified after the original Phase A report):**
`TestSavePreferencesAloneDoesNotSurviveConcurrentStaleCallers` originally
failed intermittently on native Windows with `Access is denied` replacing
`settings.toml`. The completed [native diagnosis](windows-prefs-rename-diagnosis.md)
now distinguishes the fixture from production replacement semantics.

An actual owned Go reader held over the destination caused Windows errno 5;
the original bytes and valid candidate remained intact. Closing that exact
handle allowed the same save. A delete-sharing reader also blocked classic
replacement, refuting the prediction that its share flag alone would cure it.
No trace identifies antivirus or any particular foreign holder in the original
failures, so those remain unverified attributions.

The stale-snapshot control now finishes all 20 outer reads before releasing
writes. It deterministically exercises its intended lost-update limitation
without overlapping its own readers with replacement. Matching native runs
passed 20/20, each still detecting 19/20 lost updates; the unchanged locked
mutation control passed 20/20. Production reader/writer replacement remains
unqualified. A retry wrapper is a proposed treatment, not an instrument or a
validated fix; none was added to `prefs.go` or `internal/store`.

### Run the Windows process lifecycle controls

From the Stage B checkout in a Windows guest with Go and Python 3 on the path:

```powershell
py -3 scripts/windows-job-fixture.py --receipt "$env:TEMP\commandem-job-fixture.json"
```

The runner requires an explicit pass for direct-start refusal, cancellation
with a live grandchild, and natural parent exit with an inherited pipe. It
uses the test binary as the child and requires native Windows. The receipt
covers process lifetime. Filesystem and network confinement have separate
qualification.
