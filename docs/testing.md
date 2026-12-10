# Testing: e2e, snapshots, live-snapshots, soak

> Historical sections moved from root CLAUDE.md (original line ranges: 4542,4870).
> Current native cohort requirements are below; historical evidence is preserved.

## Go state isolation

Run repository Go tests through `scripts/git-hooks/go-test-capped.sh`, or the
Make test targets that use it. The entry pins the selected Go tool's cache
paths before creating a private `HOME` and `COMMANDEM_HOME`, clears inherited
support-directory aliases, and runs the child with umask `022`. It preserves
the requested test arguments and failure exit code. An individual fixture still
needs its own temporary state when it shares a package process with other tests.
Set `COMMANDEM_GO_JOBS` to change the package cap; build `-p` flags in the
explicit test arguments are refused so they cannot override it silently.
The check conservatively refuses cap-shaped tokens before `-args` / `--args`;
write a regex such as `-run=-p` as one argument when that literal is needed.

The full suite (the pre-push `go-test-all` hook, `make test`,
`make test-go-recorded`) runs as `go-test-capped.sh --serial-split`: first
every package except `internal/terminals` and `internal/shellinteg` at the
package cap with `-skip '^(TestTerminal|TestMCPTerminal|TestSaveSkips)'`, then
those two packages whole and the matching tests of the packages that define
them, each at `-p 1`, so no other test binary runs beside a real screen holder
(Mission m-df0336ef). The packages that define such tests are found from the
source on every run, so a new `TestTerminal*` moves to the serial step rather
than being skipped. Name a new real-screen test with one of those prefixes or
put it in one of those packages.

In a test binary, support path resolution refuses the startup home's default
support and log directories before inspecting or migrating them. This also
protects raw writers that bypass `store.WriteAtomic`. Use a temporary `HOME`
or an explicit private `COMMANDEM_HOME` / `COMMANDEM_SUPPORT_DIR`; returning an
empty path would merely turn an unsafe absolute write into a relative one.
Go and Swift both give `COMMANDEM_SUPPORT_DIR` priority over `COMMANDEM_HOME`,
with the corresponding legacy `POLARIS_*` alias after each canonical name.

## `commandem slot run`: load hold and private dirs

Trigger (2026-11-30): builders started test runs at 1-minute load 43-47 because
the limit was instruction-only, and exported private `HOME` /
`COMMANDEM_SUPPORT_DIR` before `slot run`, so its receipts, locks and queue went
to a temp dir (once a worktree-relative `slots/`) and the done-receipt check
found nothing.

- **Pass private dirs after `--`**, never exported before the runner:
  `commandem slot run --label X -- env HOME=<tmp>/h COMMANDEM_HOME=<tmp>/c
  COMMANDEM_SUPPORT_DIR=<tmp>/s go test <pkg>`. The runner follows a configured
  `COMMANDEM_SUPPORT_DIR` / `COMMANDEM_HOME` (an Outpost node keeps its own
  state) EXCEPT when that path is relative, inside a git worktree, or under the
  OS temp dir; then it uses the account default support dir from the user
  database, says so on stderr and records `slot_dir_fallback` in the receipt.
  `COMMANDEM_SLOT_SUPPORT_DIR` always wins (tests only); an explicit relative or
  in-worktree path is refused.
- **Never pipe a `slot run` command into `tail`.** `slot run -- sh -c "go test
  ... 2>&1 | tail -40"` exits with `tail`'s status, so a failing run reads as
  green (86 of 89 such runs since 2026-12-02 recorded exit 0; Mission
  m-e0a9666c). Use `commandem slot run --tail 40 -- go test ...`: it keeps the
  last 40 lines of stdout and stderr together, prints them when the command
  ends, and returns the command's own exit code. `slot run` also refuses a
  `sh|bash|zsh|dash|ksh -c` script that has an unquoted pipe and no `pipefail`
  (exit 2, message naming `--tail`); start such a script with
  `set -o pipefail;` if you need the pipe.
- **Detached jobs** (`COMMANDEM_SLOT_DETACH=1`) run under launchd on macOS, not
  as a child of the lane; see `docs/dev-workflow.md`. A slot test that detaches
  jobs must remove them when it ends (`newSlotLab` does).
- **macOS admission:** a normal or release job at the head of its queue
  starts when CPU idle meets `build_slot_min_cpu_idle_percent` (20% by
  default), memory pressure is known and below critical, and one-minute
  load is at or below the runaway ceiling (24 × logical CPUs by default).
  Set the idle threshold with `commandem prefs --set build_slot_min_cpu_idle_percent 25`.
  Use `COMMANDEM_SLOT_HARD_LOAD` for an explicit ceiling. Ordinary load no
  longer changes capacity on macOS. `commandem slot ls` identifies the
  signal holding a queued job and shows its requester or `unknown`.
- **Other platforms:** the legacy load hold still uses
  `COMMANDEM_SLOT_MAX_LOAD`, `COMMANDEM_SLOT_HARD_LOAD`, and
  `COMMANDEM_SLOT_MAX_WAIT`. The reserved fast lane remains exempt.
  Running jobs keep their slots, and a nested invocation reuses its
  parent's slot.

## Current native qualification entry

Run every Swift build and test inside `commandem slot run`. From the
repository root, use `commandem slot run --label swift-tests --
./menubar/swiftpm.sh test`. The wrapper defaults to two jobs for builds and
tests. `COMMANDEM_SWIFT_JOBS` sets a different default, and an explicit
`--jobs` or `-j` wins. For direct Swift invocations, pass an explicit job
limit, typically `--jobs 2`. Use this rule in worker specs and gates as well.

On the host `make swift-test-batch`, `swift-test-full`, `swift-test-full-awake` and
`menubar-test` REFUSE (parse-time error, exit 2, also under `make -n`) unless
`COMMANDEM_IN_VM=1` or the owner sets `COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1`: on 2026-12-02 a host
batch left an xctest process presented as (owner request) frontmost on the owner's desktop. The
description below is what those targets run where they are allowed; on the host use
`make swift-test-batch-vm`, focused `./menubar/swiftpm.sh test --filter X`, or `make snapshots`.
Guard test: `python3.13 scripts/test_host_guards.py`.

`swift-test-batch` ordinary `swift-test-full` excludes only the exact
SnapshotTests class, then mandatory `snapshot-test` runs once separately. Both
cohorts execute sequentially even if the ordinary cohort fails, and either
failure fails the batch. Missing renderer is a failure, never a skipped cohort.
`menubar-test` remains a complete-batch alias. A complete-suite tested-tree memo
is written only after both cohorts pass; ordinary full alone is incomplete.

Workbench commits remain compile-only by default. COMMANDEM_COMMIT_TESTS=1
forces focused tests; COMMANDEM_FULL_SWIFT_TEST=1 forces the complete batch.
Every real build/test branch records display pre-state, holds caffeinate -dimsu
and boundedly requires actual awake before native execution. Already-asleep to
observed-awake is valid; persistent asleep/unknown fails without native work.

SnapshotTests owns its renderer through an independent watchdog with a finite
1500-second renderer budget (the ~950-PNG cohort took 642 s alone on 2026-11-18), caller-lifetime pipe, retained same-group identity,
bounded receiving wait and explicit UNKNOWN cleanup outcomes. This covers only
same-group descendants. Signal errors retain their phase/errno/message; closure
requires independent child waits and group absence, not successful signal calls.

Native gates hold `/usr/bin/caffeinate -dimsu` through their child commands.
The shared `with-awake-display.py` records the real display pre-state, then
requires an actual awake display after acquiring assertions and before native
execution. Persistent asleep or unknown state fails as `INSTRUMENT_INVALID`;
assertions alone are not readiness. Fake-tool Go controls inject display
readings into the real policy and do not manipulate the owner's display.

## Native gates that launch the app run in the VM only

Owner directive 2026-11-28: nothing that activates an app or takes focus runs on
the owner's desktop. Gates that launch the app (or can leave a test process frontmost) each have a VM target and the
host form refuses:

| Host target | Host behavior | VM target |
|---|---|---|
| `make swift-test-batch` (also `swift-test-full`, `swift-test-full-awake`, `menubar-test`) | refuses (exit 2) unless `COMMANDEM_IN_VM=1` or the owner's `COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1`; with the override the relaunch cohort is still not run and no complete-suite memo is recorded | `make swift-test-batch-vm` |
| `make update-path-test` | refuses (exit 2; the script also refuses, exit 1) unless `COMMANDEM_IN_VM=1` or the owner's `COMMANDEM_ALLOW_HOST_APP_LAUNCH=1` | `make update-path-test-vm` |
| `make menubar-relaunch-test` | refuses (exit 1) unless `COMMANDEM_IN_VM=1` | `make swift-test-batch-vm` |
| `make soak` | refuses (exit 1) unless `COMMANDEM_IN_VM=1` | `make soak-vm` |

All the VM targets (`swift-test-batch-vm`, `live-snapshots-vm`, `soak-vm`, `packaged-install-check-vm`, `update-path-test-vm`) share `scripts/vm-load-gate.sh` (refuse with exit 75 when
the 1-minute load is 14 or more, or two VMs already run; `COMMANDEM_VM_GATE_WAIT=<s>`
waits) and `vm-gate-guard.sh` (one gate run per VM). Swift batches, live snapshots,
soaks, fresh-install checks, and standalone VM runs reserve the first stopped, unlocked guest from
`commandem-tahoe27-qa` and `commandem-tahoe27-qa-2`. If only one guest is
installed, jobs wait for it or exit 75. Use `COMMANDEM_QA_VM=<name>` to pin a
guest. The pin takes precedence over `COMMANDEM_TEST_VM` and `COMMANDEM_VM_NAME`.
Run concurrent jobs in separate workbenches so each has its own build products
and output directory. The wrappers pass their selected guest to `vm-run.sh`,
which boots it headlessly. Both Tahoe guests use the same provisioned SSH key
by default.

`scripts/vm-run.sh` copies the build in, runs a guest script, and copies the
results out. Build on the host first (the Makefile target does). `scripts/vm-load-gate-test.sh` (fake load, no VM) proves the wait and refusal and fails if any `*-vm.sh` script skips the gate.

- `make update-path-test-vm [APP=path]`: the Sparkle update-path check in the guest. The host
  packages A and B ad hoc and signs the good feed with a throwaway key whose public half is
  baked into the apps (`update-path-test.sh --prepare DIR --throwaway-key`; the guest has no
  keychain, so this proves the update chain, not the real key); nothing launches on the host.
  The guest runs `update-path-test.sh --run` in the GUI session and the host prints the
  `PASS  positive` and `PASS  negative` lines; exit 0 only when both pass. Needs
  `./menubar/build.sh release` first.
- `make swift-test-batch-vm`: builds the test bundle on the host
  (`swiftpm.sh build --build-tests -c debug`). The guest has no Xcode, so `vm-run.sh --share`
  mounts the host's Xcode read-only (`tart --dir`, seen at `/Volumes/My Shared Files/xcode`);
  the guest script links it to `/Applications/Xcode.app`, runs `xcode-select -s` and
  `xcodebuild -license accept` (guest-only state; the fixtures use `#!/usr/bin/python3`, which
  needs an active developer dir) and runs the bundle with `xctest -XCTest <classes>`, one
  cohort at a time (ordinary, relaunch, snapshot; class lists from `swift test list`). Each
  cohort is bounded (`BATCH_COHORT_TIMEOUT`, default 3000 s). Prints
  `swift-test-batch-vm: ordinary=N relaunch=N snapshot=N` and exits 0 only when all are 0 and
  each ran at least one test; a missing share is a harness failure (70).
  Knobs: `BATCH_COHORTS="ordinary relaunch"` (subset), `BATCH_CLASSES='<ERE>'` (scope to
  matching classes).
  The VM stages tracked macOS and iOS Swift sources, macOS tests, gallery
  assets, shared contracts and fixtures, Go source, and source-guard inputs
  at their repository-relative paths. The
  guest temporarily aliases the host checkout path embedded by Swift
  `#filePath` to the staged tree and refuses a conflicting guest path.
  OCR-dependent checks report an XCTest skip in the guest if Vision cannot
  recognize the owned warm-up image. The skip records missing coverage.
  Host calibration failures and guest OCR timeouts still fail. On Tahoe Tart,
  the Fleet load and menu stream-error checks use Vision's fast recognition
  after validating the same rendered-text assertions in that mode. Other
  checks retain accurate recognition, including the privacy canary controls.
  The full ordinary cohort still requires a fresh VM receipt.
  **Planted control:** `make swift-test-batch-vm PLANT_TEST_FAILURE=1` sets
  `COMMANDEM_PLANT_TEST_FAILURE=1`, which makes `PlantedFailureControlTests` fail; the batch
  exits non-zero and prints `CONTROL HELD` when the log names the planted failure (or says
  the red came from elsewhere). The same scoped command without the knob exits 0. Seen on
  2026-12-01 with `BATCH_COHORTS="ordinary relaunch"
  BATCH_CLASSES='PlantedFailureControlTests$|LiveChatRelaunchRuntimeTests$'`: planted run
  exit 1 (make exit 2) in 114 s; clean run exit 0 in 80 s.
- `make soak-vm`: launches the debug app with `COMMANDEM_SOAK=1` in the guest GUI session
  against a staged throwaway support dir; PASS needs the explicit
  `commandem-soak: PASS` line. Control: `SOAK_PLANT=nopass` (the app is not started, the
  verdict must be red). **Not calibrated:** the first VM soak (2026-12-01) ran to a verdict but
  read FAIL with `rl.dispatch` STALLs on the 4 CPU guest; whether that is the VM or the code
  is unknown, so a VM soak FAIL is not yet evidence of a regression.
- `make packaged-install-check-vm VM=commandem-sonoma-qa|commandem-sequoia-qa [APP=...]`:
  the packaged-app install check (RC gates 9 and 10). Boots headless, copies the built
  `Commandem.app` (or a package zip) in, records `sw_vers`, installs to `/Applications`,
  verifies the signature, launches it in the guest GUI session, requires it alive for 15 s,
  quits it gracefully and records the exit status and any new crash report. Default app:
  `menubar/.build/Commandem.app`. Control: `PLANT=corrupt-bundle` overwrites the staged
  executable and the check must go red. Only one QA VM can run at a time while
  `pathem-tahoe27-dev` holds the other slot. Seen 2026-12-01 with the installed 1.1.0 app:
  macOS 14.8.7 (sonoma) PASS in 38 s; macOS 15.7.7 (sequoia) FAIL once, with the app exiting by itself
  with status 0 within 15 s; after the script fix below it passed 11 of 11 runs on sequoia and
  5 of 5 on sonoma with a 1.1.0 build from main. The cause is the app's singleton guard: the
  app is a login item in both guests, so a Commandem is already running (holding
  `.singleton.lock` and `ui.lock`) at boot, and a second instance logs `duplicate instance ...
  quitting (singleton lock held)` and exits 0 by design. The check now judges aliveness on the
  launched child PID, prints `app.log`, the `instance-guard.log` tail and a process census on
  an early exit, records `preflight.txt` (census, lock holders, `sfltool dumpbtm`), and writes
  each control to its own output dir. Knobs: `RUNS=N`, `ISOLATE_SUPPORT=1`,
  `HANG_RECOVER_OFF=1`; control `PLANT=preexisting` starts a first instance with `open` and
  must go red with "exited by itself" (seen on sonoma). The corrupt-bundle control is red on
  both (`FAIL codesign`).
  **Login item (2026-12-01):** the preflight now disables it for the guest, then verifies no
  Commandem process and no `ui.lock`/`singleton.lock` holder before the check. `sfltool
  resetbtm` needs interactive authorization (denied over ssh, hangs on a GUI prompt) and System
  Events login items time out, and the BTM database is never edited by hand, so the preflight
  sets the app's own `loginItem.wanted=false`, stops every instance and removes
  `/Applications/Commandem.app`; the check reinstalls it and removes it again at exit, followed
  by `sync` (an unflushed delete came back at the next boot because the VM is stopped hard).
  What persists in a guest: the `loginItem.wanted=false` preference, no installed app between
  runs, and the untouched (now dangling) BTM entry. `preflight.txt` records what was disabled.
  Controls: `SKIP_LOGIN_ITEM_DISABLE=1` (old preflight, app left installed) shows the boot-time
  instance at preflight on the next boot; `KEEP_INSTALLED=1` leaves the app in place.

## Sidebar stream lifecycle test catalog

`SidebarStreamLifecycleReceivingTests` launches a fresh owned XCTest worker with
a fake CLI, private home/support/provider directories and finite fixture safety.
Foundation's native child process groups are preserved. The actual parent
checks native PID, birth and owner before permitting a TERM handler; final
cleanup signals only those registered identities and verifies their exit.
No provider, owner credential or real support directory is used.

| Receiver | Required observation |
| --- | --- |
| `test01HealthyTermActuallyClosesReadersAndRequester` | Actual TERM receipt, exit 0, both real EOFs and reader/original-requester return. |
| `test02WrongGuardianBirthRefusesBeforeTermResistance` | Wrong-birth refusal before arming; no signal-resistant behavior admitted. |
| `test03OffMainByteReceiptPrecedesMainActorProcessing` | Received bytes and parsed lines advance during an actual main-actor hold; processing resumes afterward. Bounds use the same-process measured hold interval. |
| `test04WatchdogTermIgnoringPeerRequiresActualJoin` | Actual TERM survival followed by termination and joined readers/requester, rather than a canceled waiter called complete. |
| `test05ExitedLeaderWithHeldStdoutRequiresActualJoin` | Actual leader exit and retained inherited writer; reader retirement is distinct from stdout EOF. |
| `test06ExitedLeaderWithContinuouslyWritingStdoutRequiresBoundedReaderRetirement` | Actual leader exit with continuing received bytes cannot defer retirement forever. A writer/observer gap is instrument-invalid, not a false GREEN. |

The pre-treatment receiving record was **34 nominal methods passed**, then
**two adverse lifecycle receivers RED** (TERM resistance and silently retained
stdout). The continuously writing-holder control was added afterward; its
result must be recorded separately. These are scoped fixture results, not a
full-suite pass or attribution of the earlier owner incident. Keep actual exit,
reader return, EOF, discarded bytes and parent cleanup as separate receipts.
Post-treatment qualification must include the same controls and discrimination;
MainActor-dependent joins and the inherited uncapped partial-line buffer remain
limits, documented in [known limitations](known-limitations.md#sidebar-stream-recovery).

## How the app is tested end-to-end (`test/e2e`)

The unit tests cover the internal LOGIC; they do NOT prove the shipped
binary actually parses a flag, resolves a project, formats output, and
exits correctly. That gap is closed by **`test/e2e`** (`make e2e`, also
part of `go test ./...` so the pre-PUSH hook stage runs it -- the full test
suite gates pushes, not commits, since the 2026-08 hooks audit moved it to
shrink the parallel-session stash race): a blackbox harness that
**builds the real `commandem` binary once** (TestMain) and drives actual
`commandem <verb>` invocations, asserting on stdout/stderr/exit code.

Doctrine for it, so it stays trustworthy:

- **Hermetic by construction.** Every case runs in its OWN temp `HOME`
  with a deliberately MINIMAL env (`HOME` + `PATH` only -- no `POLARIS_*`
  / API keys leak in), so the support dir (registry, state), `~/.claude`
  sessions, and `triggers.toml` are isolated and provider availability /
  embed config are deterministic. A test can never see or mutate your
  real commandem state, and `route` deterministically picks claude (the
  only PATH-available provider in that env) with NO tokens spent.
- **Real fixtures, real verbs.** Helpers build a git repo + `commandem.toml`
  and register it via the actual `commandem add`, and seed synthetic
  `~/.claude` transcripts (encoded dir + jsonl) so `trace`/`import`/
  `sessions` have genuine data. The checks exercise the new feature
  surface (add/projects/status/recipe/route/context/trace/import/
  triggers/orchestrate) plus exit-code contracts (unknown verb -> 2,
  one-task `orchestrate` -> 2).
- **It earns its place: it caught a real thing on first run.** The
  `triggers` preview fetches a snapshot, so it errors on an EMPTY
  registry exactly like `status` does -- the harness surfaced that the
  preview path shares the no-project-source contract (the test now seeds
  a project, the realistic path). That class of wiring fact is invisible
  to a unit test.
- **Adding a case is the norm, not an afterthought.** A new verb gets an
  e2e check alongside its unit tests; "it compiles + the logic test
  passes" is explicitly NOT sufficient evidence the verb works. Keep the
  harness fast (the binary build is `go test`-cached; reuse it across
  cases) and hermetic (never reach the network or osascript).
- **Admiral verbs** (`test/e2e/admiral_test.go`, unit tests in
  `internal/admiral/watch_test.go`): status, pause/resume, mute, wakes
  `--since`, `tick --once`, refusal of pause/resume/mute under
  `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`, and a newer-schema state file
  left untouched. The watch's unit tests drive a fake clock and fake sources
  (dedup, coalescing, replay, load backoff, quarantine, frequency alert);
  they never touch the real support directory.

## How the app is tested visually (`make snapshots`)

The unit + e2e harnesses prove the LOGIC and the CLI contract; they say
nothing about whether the menubar app actually *looks* right. That gap is
closed by the **visual snapshot harness** -- a standing testing convention,
not a one-off tool -- alongside the unit and e2e layers.

`menubar/Sources/CommandemMenuBar/Snapshot.swift` renders every significant
view (25 today: overview, detail, palette, sidebar, search, files, diff,
agents, monitor, terminal, roadmap, source editor, the light/accent theme,
...) into an OFF-SCREEN `NSHostingView` and writes each to a PNG. It runs
when `POLARIS_SNAPSHOT=<dir>` is set: the app renders the set and exits
without ever opening or activating a window (the `.accessory` +
snapshot-guard path -- this is also why a stray snapshot run must never
steal focus; that regression already bit once and is guarded in
`PolarisApp`/`LaunchWindowOpener`/`GlobalHotKey`).

Run it with **`make snapshots`** (builds debug, renders to
`menubar/.snapshots/`, hang-bounded). Doctrine, so it stays trustworthy and
useful:

- **A new or restyled view gets a snapshot case.** Add it to
  `Snapshot.renderAll` with realistic fixture data (`Snapshot.fixtureModel`),
  the same way a new verb gets an e2e case. "It compiles" is NOT evidence a
  view looks right.
- **Eyeball the renders before shipping a UI change.** `make snapshots`
  then look at the PNGs (diff against a prior run if you kept one). This is
  how a visual regression is caught locally rather than after install. It is
  also the grounding surface for an AI design pass -- an agent reads the
  PNGs and proposes concrete fixes against real pixels, not guesses.
- **Hash report, never a gate.** After a render, `make snapshots` runs
  `scripts/snapshot_hashes.py`: a perceptual hash per PNG goes to
  `snapshot-hashes/main.txt` under the support dir (rewritten only on main or
  with `--record`), and views whose hash moved since the last main run are
  listed. The size floor cannot see a recolor; this can. It prints and exits 0.
  Tests: `make snapshot-hashes-test`.
- **Dev-only, macOS-only, deliberately NOT in `go test`.** Rendering needs a
  Mac + a GUI toolkit + a debug app build, so it's a `make` target a human
  (or an agent) runs, not part of the hermetic Go/Swift unit suites. Keep
  the harness itself hermetic otherwise: fixture data only, no network, no
  real registry, no focus steal.

## How the iOS app is tested visually (`make ios-snapshots`)

The iOS twin of `make snapshots`. `ios/SnapshotTests/IOSSnapshotTests.swift`
(target `CommandemSnapshotTests`, scheme `CommandemSnapshots`, hosted in the
app) renders each main screen from `DemoData` in a hosting controller inside a
real `UIWindow`, inside a HEADLESS simulator process, to PNGs under
`ios/.snapshots/` (gitignored): Needs you, Chats, Fleet, Bridge, and a project
page with its Plan, Queue, Review and Diff pages; dark (Midnight) and light
(Paper); an iPhone (default iPhone 16 Pro) and an iPad (iPad Pro 11-inch M4,
`IOS_SNAPSHOT_PAD=none` skips it). 36 PNGs plus `manifest-<device>.json`.

`scripts/ios_snapshots.py` drives it and is wrapped in `commandem slot run
--label ios-snapshots` by the Makefile (`-jobs 2`). Doctrine:

- **Never the owner's desktop.** Simulators are booted with `simctl boot` only;
  Simulator.app is never opened and no UI-test runner or key window is used.
  A guard polls `lsappinfo front` every 0.2 s for the whole run and kills the
  run if Simulator, or any process descended from the run, comes to the front.
  The sample count and front-app tally are printed and saved to
  `ios/.snapshots/guard.json`.
- **Non-blank means content, not opacity.** Each PNG must be at least 99%
  opaque, have at least 0.1% of pixels differing from its dominant color and at
  least 20 distinct 4-bit colors. An empty view still paints an opaque
  background, so opacity alone would pass it. The floors are checked in the
  test; the script also fails on a missing PNG or a guard trip.
- **The check can fail.** `IOS_SNAPSHOT_BREAK=<screen> make ios-snapshots`
  renders that screen empty and must exit non-zero (the planted control).
- **Eyeball the renders** before shipping an iOS UI change, as with
  `make snapshots`. A new or restyled iOS screen gets a case in
  `IOSSnapshotTests.screens`.
- Dev-run only: it needs xcodebuild and an installed iOS simulator runtime, so
  it is not in `go test` or pre-commit. `make ios-test` still runs the logic
  tests; the snapshot sources live outside `ios/Tests` because SwiftPM
  compiles that directory without the SwiftUI views.

## How the ASSEMBLED window is tested visually (`make live-snapshots`)

The off-screen harness above has one STRUCTURAL blind spot, and it is
exactly where every unverified UI regression has shipped: it renders each
view as a standalone off-screen `NSHostingView`, which CANNOT render the
composed window -- `NavigationSplitView` assertion-fails under a borderless
off-screen host (see the `03-detail` note in `Snapshot.swift`). So the
sidebar+detail SPLIT, the super-pane OVERLAYS (home / Settings), `Form`
scroll/tab behavior, and any LIVE render-storm are all invisible to it.
Those are precisely the surfaces where "it compiles + looks right in code"
kept being wrong (the Settings tab filter that shipped broken; the theme
being hard to reach). **The lesson, written after that pattern repeated:
static reasoning is least trustworthy on the assembled, layer-hosted,
runtime-driven window -- so verify it with a real one, don't ship on faith.**

`menubar/Sources/CommandemMenuBar/LiveSnapshot.swift` closes it. Gated by
`COMMANDEM_LIVE_SNAPSHOT=<dir>`, the app launches NORMALLY (real window on
screen, real registry data -- it is NOT `isSnapshotting`, and it bypasses
BOTH singleton locks so it runs alongside a live `Commandem.app`; `NSApp.windows`
is per-process, so it captures its OWN window), the window's `onAppear` calls
`LiveSnapshot.run`, which SCRIPTS the window through states (select a project;
open Settings and cycle each tab via the persisted `commandem.settingsTab`
key; ...), captures each, and quits. Run with **`make live-snapshots`**
(debug build, briefly opens a window, self-quits, writes to
`menubar/.live-snapshots/`).

Two capture paths, tried best-first on EVERY capture, no opt-in required:
(1) `CGWindowListCreateImage` of the window -- the fully-COMPOSITED window
including the layer-hosted sidebar and any other Core-Animation-hosted
SwiftUI surface, needing the Screen Recording permission; absent it, the
call silently returns a blank/nil image rather than prompting, so trying
it unconditionally never triggers TCC's consent dialog -- (2) `cacheDisplay`
on the content view -- no permission, renders the laid-out hierarchy, but
cannot composite CA-hosted content (the `NavigationSplitView` sidebar
column, and apparently more, see the OPEN FOLLOW-UP note below) and comes
out BLANK there (its table layer isn't traversed).

**CORRECTED 2026-10-21 (Mission m-59b6972f, coordinator finding):** this
section used to say the harness "auto-selects: composite when permitted,
else the reliable cacheDisplay floor" -- true of `WindowSelfCapture.
captureLatest` (the separate diagnostics "capture window" route, which
always tried the compositor first), but NOT true of `LiveSnapshot.capture`,
the function this harness actually calls. It required an explicit
`COMMANDEM_LIVE_COMPOSITE=1` opt-in before even ATTEMPTING the compositor
path, so a bare `make live-snapshots` silently stayed on the `cacheDisplay`
floor for every state -- even on a machine that already held the Screen
Recording grant for the signed debug binary. The trigger: a night of lanes
found Fleet panes rendering white with only colored text, the Agent
Builder sheet measuring 0% opaque, and several other panes (chat document,
project switcher, activity tabs) at only ~20-30% opaque, while an
explicit `COMMANDEM_LIVE_COMPOSITE=1` run on the same machine produced
complete, correct captures of the same states. The mechanism was the
opt-in gate itself, not a wrong permission probe or a missing grant.
`LiveSnapshot.capture` now tries the compositor FIRST on every call, with
no opt-in or env var: it measures `WindowSelfCapture.opaqueSampleFraction`
on whatever comes back and only falls back to `cacheDisplay` when that
measurement is below `WindowSelfCapture.completenessFloor` (0.80). The
blank-sidebar case from `cacheDisplay` alone is fine in isolation because
the sidebar IS covered by the off-screen `07-sidebar` case -- the two
harnesses are COMPLEMENTARY: off-screen = each pane's pixels; live = the
assembly, the overlays, the tab filtering, and any active `RenderWatch`
storm. (Its first real run immediately surfaced a live `ActivityEventRow`
render storm the off-screen set could never show.)

**Incompleteness is now LOUD, not something a human has to notice in a PNG
viewer.** Every `capture()` call is recorded (name, source used, measured
opaque fraction); at the end of the run `LiveSnapshot.run` prints a CAPTURE
SUMMARY naming every state and flagging any below the completeness floor,
and -- unless `COMMANDEM_LIVE_SNAPSHOT_ALLOW_INCOMPLETE=1` is set -- calls
`exit(1)` when one exists. `make live-snapshots` captures the app's own
stdout/stderr to `<dir>/live-snapshots.log`, greps the CAPTURE SUMMARY +
INCOMPLETE/FAILING lines to the terminal, and propagates that exit code as
its own, so a regression to the cacheDisplay-only floor (a dropped Screen
Recording grant after a rebuild with no persistent signing identity, say)
fails the `make` target instead of shipping an unverified claim that the
assembled window was checked.

Doctrine: a change to WINDOW-LEVEL structure (the split, an overlay/super-pane,
Settings tab filtering, themed chrome) gets driven + eyeballed here before
shipping -- "the off-screen snapshot looks right" is NOT evidence the assembled
window does. Add a scripted state to `LiveSnapshot.run` the same way a new pane
gets an off-screen case. Dev-only, macOS-only, never in `go test`.

**A SHEET STACKED ON A SHEET needs a window-identity fix, and its content can
still be unfaithful under the `cacheDisplay` floor for a THIRD, separate
reason (Mission m-59b6972f).** Two lanes found the Agent Builder sheet
(Profiles -> Personas -> Agent Builder, a `.sheet()` presented from inside
another `.sheet()`'s content) captured mostly blank. Investigated with
`logWindowDiagnostics`/`logAllWindows` (dump every `NSApp.windows` entry's
class/frame/`isSheet`/`sheetParent`/`appearance`/`effectiveAppearance` and
its content view's `needsLayout`/subtree, right before capture) and
`WindowSelfCapture.opaqueSampleFraction` (the existing popover completeness
gate, reused as a measurement). Three convicted/ruled-out mechanisms, all now
handled in `LiveSnapshot.cacheDisplayCorrectly` + `LiveSnapshot.capture`:

1. **WRONG WINDOW (the actual original bug).** AppKit genuinely supports a
   sheet attached to a sheet (`window.sheetParent` chains two levels deep,
   confirmed live: a `SheetPresentationWindow` whose own `sheetParent` is
   another `SheetPresentationWindow`), but the old capture logic broke on the
   FIRST non-main window it found -- the OUTER Profiles sheet, which becomes
   key within ~0.3s, well before the INNER Agent Builder sheet (opened from
   an async `model.reload` inside the pane's own `.task`) ever presents. Fix:
   poll for the non-main window COUNT to reach 2, not just >0, before
   capturing (see the "AGENT BUILDER sheet" block in `LiveSnapshot.run`).
2. **LAYOUT TIMING (CONVICTED).** `cacheDisplay` does not itself trigger
   `-layout`; the newly-presented sheet's content view logged
   `needsLayout=true` at the exact moment of the old capture. Fix:
   `view.layoutSubtreeIfNeeded()` before `cacheDisplay`.
3. **CA COMPOSITING (CONVICTED as the Agent Builder sheet's remaining,
   UNFIXABLE-without-Screen-Recording cause).** Even with the window-identity
   and layout fixes both applied (`needsLayout == false` at capture time),
   `live-10-agent-builder.png` measured an `opaqueSampleFraction` of **0.0**
   -- `cacheDisplay` wrote an almost entirely TRANSPARENT bitmap, because the
   sheet's content is heavily Core-Animation-hosted SwiftUI (a template
   gallery grid, a `DiffDoc` compile preview) that the no-permission
   `cacheDisplay` path cannot composite at all -- the exact limitation this
   file's own header comment already named before either fix above existed.
   A transparent region renders as a plain, misleading WHITE field in an
   image viewer rather than visibly "missing", which is why it read as
   "blank" rather than "obviously broken". `LiveSnapshot.capture` measures
   this on every cacheDisplay-path write and LOGS it loudly. **There is no
   code fix for `cacheDisplay` itself**: a faithful capture of this specific
   sheet needs either the compositor path (`CGWindowListCreateImage`) or
   the Screen Recording permission grant it requires -- neither obtainable
   in a headless/CI-style run. CORRECTED 2026-10-21: `capture()` now tries
   the compositor path FIRST, automatically, on every call, so on a
   machine that already holds the grant (as this project's dev machine
   does, per signing-identity.sh's persistent identity) this sheet is
   captured faithfully with no manual flag or re-run. Reaching the
   cacheDisplay fallback with a sub-floor fraction logged is itself the
   signal that the grant is missing on THAT machine, not a code bug to
   re-chase.

> Superseded (2026-11-12): the user-facing names are Squadron (was Swarm) and Crew (was Team); the CLI verb name `swarm` is unchanged.

An APPEARANCE-resolution mechanism (`cacheDisplay` resolving dynamic
system/theme colors against whatever `NSAppearance` is ambient rather than
the captured window's own -- the same "must not depend on ambient Aqua"
class `ChromePalette.resolve` already guards for layer colors) was
hardened defensively in the same helper after a DIFFERENT lane (Swarms)
reported a white-background-with-only-hardcoded-colors symptom on
`live-11`/`live-12`; it is cheap insurance (`NSAppearance.
performAsCurrentDrawingAppearance` around the `cacheDisplay` call) but was
NOT independently reproduced against the Agent Builder sheet -- that
sheet's own window already reported `effectiveAppearance ==
NSAppearanceNameDarkAqua` correctly even without the guard.

**RESOLVED 2026-10-21 (Mission m-59b6972f) -- the OPEN FOLLOW-UP above was
the same opt-in-gate mechanism, at wider scope, not a new AppKit bug.**
Once `LiveSnapshot.capture` started trying the compositor path FIRST on
every call (no opt-in), a verification run with NO env var set
(`LIVEDIR=/tmp/livecomposite-live make live-snapshots`) captured all 24
scripted states -- including every one named above
(`live-07-chat-document`, `live-08-project-switcher`, the
`live-01c-activity-*` set) plus `live-10-agent-builder` and
`live-11-fleet-overview` -- at a measured 100% opaque fraction via the
`composited` source, confirmed by eye against the PNGs. So the ~20-30%
cacheDisplay fractions previously logged for these "should be ordinary
AppKit" panes were real measurements of a real gap, just not a NEW
mechanism: they were cacheDisplay's documented inability to composite
CA-hosted content, hit far more often than the single sidebar column
because `LiveSnapshot.capture` was defaulting to the cacheDisplay-only
path for every state, every run, until this fix. Re-open this only if a
future `make live-snapshots` CAPTURE SUMMARY reports an INCOMPLETE state
again -- the log will name the source used (`composited` vs
`cacheDisplay`) and the exact fraction for that state.

## The live-snapshot gate in the VM (`make live-snapshots-vm`)

The VM wrapper records host load every half second. Both Plan mount paths
record their start time and guest 1-minute load. The host verdict joins the
last host sample preceding that start, with a maximum age of three seconds.
Above 1.0 host load per core, the mount limit is INCONCLUSIVE and the wrapper
returns 75. Missing load evidence also returns 75. At or below that threshold,
the existing mount limit determines pass or failure. Other capture failures
keep their failure status. See `diagnostics/host-load.jsonl` and
`diagnostics/plan-mount-verdict.log` in the returned artifact directory.

Owner directive 2026-11-28: **never take the owner's desktop for UI test
runs.** macOS Spaces do not isolate focus or the frontmost app, so a harness
that activates the app or makes a window key steals keyboard focus mid-work.
So there are two live-snapshot gates:

| Gate | Where | Activation | What it proves |
|---|---|---|---|
| `make live-snapshots` | host | never (no-activate mode) | window-level drawing for every state that is visible; key-window checks report `SKIP vm-only`, never PASS |
| `make live-snapshots-vm` | Tart VM, headless | on (`COMMANDEM_LIVE_SNAPSHOT_ACTIVATE=1`) | the full harness, nothing may SKIP, key-window control must pass |

`make live-snapshots-vm` builds the **debug** app on the host (`LiveSnapshot`
is `#if DEBUG`), then `scripts/live-snapshots-vm.sh` calls `scripts/vm-run.sh`,
which:

1. waits for a free VM slot (macOS allows two running VMs; another lane may hold
   both), boots a macOS 27 guest from the QA pool (`COMMANDEM_QA_VM=commandem-sequoia-qa` selects macOS 15) with `tart run --no-graphics` (no window
   on the host), waits for its IP and ssh;
2. refuses a guest that is logged out, locked or showing the screensaver;
3. copies in the debug app, its bundles and frameworks, the `commandem` CLI built
   from this tree, and `scripts/`;
4. runs `scripts/live-snapshots-guest.sh`, which launches the app into the
   guest user's GUI session with `launchctl asuser`, not from the bare ssh
   session;
5. copies the PNGs and `live-snapshots.log` back to `menubar/.live-snapshots-vm/`
   (`LIVEDIR=` overrides), prints the CAPTURE SUMMARY and exits nonzero on any
   failure; stops the VM only if this run started it.

Every step is bounded and fails with `commandem: vm-run FAILED at <step>: ...`
(`preflight`, `vm-slot`, `boot`, `ssh`, `gui-session`, `stage`, `copy-in`, `run`,
`copy-out`). Knobs: `COMMANDEM_TEST_VM` (alias `COMMANDEM_VM_NAME`; switch to the macOS 27 VM when it exists), `COMMANDEM_VM_USER`,
`COMMANDEM_VM_PASSWORD` (default is the public default of the Cirrus base
image and is never printed), `COMMANDEM_VM_KEY` (key-only guests; defaults to
`~/Library/Application Support/commandem/vm-<name>/id_ed25519` when present), the `COMMANDEM_VM_*_TIMEOUT` set, `COMMANDEM_VM_KEEP=1`,
`LIVEHANG`, `MIN_STATES`.

### What makes the VM run green

- `make live-snapshots` (host) and the VM run both print a `PRECONDITION
  SKIPPED: N state(s): ...` line in the CAPTURE SUMMARY when a state's
  precondition was absent (no scrollable transcript, fewer than two recent
  projects). The Makefile greps that line to the terminal with the other summary
  lines (`SKIP vm-only`, `VM-ONLY SKIPPED`, `INCOMPLETE`, `FAILING:`). A skip
  with no written reason in `knownSkippablePreconditions` fails the VM gate; the
  list is empty on purpose, because a silent skip is a hole in coverage.

- The harness fails (not skips) when a window never opened, when fewer than the
  declared minimum of states were captured (`COMMANDEM_LIVE_SNAPSHOT_MIN_STATES`,
  default 100 with activation on), or when any check SKIPs with activation on.
- The key-window control: the Discover filter must receive real key events as the
  key window and the sentinel text `abc` must land. A run that never reached it,
  or where it failed, is red.

### Controls (a gate that cannot go red proves nothing)

```bash
make live-snapshots-vm PLANT=blank:live-07-chat-document   # planted blank must fail; only that capture INCOMPLETE
CONTROL=activate-red ./scripts/live-snapshots-vm.sh        # an activating launch must be flagged by the observer
```

The planted run passes the control only when the run is red, exactly the planted
capture is INCOMPLETE, and the other states are `ok` in the same run.

### The host never activates: the activation observer

`make live-snapshots` runs `scripts/activation_observer.swift` for the whole
run. It logs every `NSWorkspace` didActivateApplication event and fails on any
activation whose PID is a descendant of the recipe shell or whose executable is
under `menubar/.build`. It never matches by app name (the owner's own Commandem
runs). Fail-closed: an event it cannot identify, zero events seen, or an
observer that died is INCONCLUSIVE (exit 2), never green; a violation kills the
offender and exits 3. Verdict file: `<LIVEDIR>/activation-observer.log`.

### Mac interaction coverage in the VM (`scripts/verify-mac-interaction.sh`)

Native menus, window sheets, Settings keyboard traversal and Settings persistence
across a relaunch. Snapshots prove drawing; none of these were exercised before.

```bash
./scripts/vm-run.sh -- ./scripts/verify-mac-interaction.sh --skip-build
./scripts/vm-run.sh --env COMMANDEM_INTERACTION_PLANT=esc-skipped -- ./scripts/verify-mac-interaction.sh --skip-build
```

Two launches of one throwaway app (`MacInteractionLiveProbe`). Phase 1 checks that
every top-level menu exists and no enabled item is dead (110 items), that Help >
Keyboard Shortcuts fires a real menu action, that 11 window sheets present and close
on Escape, that Tab moves focus on each of the 12 Settings routes (a stuck
multi-line text view passes only if Control-Tab leaves it), and sets a Settings
control through the real segmented control. Phase 2 relaunches with the harness
preference domain kept (`COMMANDEM_HARNESS_KEEP_PREFS=1`, honored for this probe like
Your Day) and checks the route and the control survived and render. Exit 0 only when
every check passes.

**Planted controls** (each sabotages the action, never the assertion; all seen red
2026-12-03): `menu-no-fire` fails `menus.fire-help-shortcuts`; `esc-skipped` fails all
11 `sheet.*` checks (its leftover state also fails the Tab checks); `tab-skipped`
fails all 12 `tab.*` checks; `persist-skipped` fails the three `persist.*` checks.
Real finding recorded: Settings > Chat has a multi-line text view that keeps Tab, with
Control-Tab as the way out (standard AppKit, not a trap). The guest sets full keyboard
access so Tab reaches buttons, not only text fields.

### The seven `scripts/verify-*.sh` probes

They activate the app and send real clicks and keys, so on the host they
**refuse** (exit 64) unless `COMMANDEM_IN_VM=1` or `COMMANDEM_ALLOW_HOST_ACTIVATE=1`
(one deliberate host run). Run them in the VM:

```bash
./scripts/vm-run.sh -- ./scripts/verify-tab-click.sh --skip-build
```

Measured on macOS 27 (4 CPU): a full run takes about 13 minutes and captures 115 states.
The guest has no git and no Vision runtime, so the fixture registry is seeded on
the host and the Agent Setup check reads the accessibility tree (enabled in
activation mode).

Lanes share these VMs and macOS runs at most two at once. Take a lease before booting one:
`commandem vm lease take <vm> --owner <lane> --pid <long-lived pid> --purpose <text>` (exit 3 when another
live lane holds it or two leased VMs are running), release it when done, and let
`commandem vm lease reap` (dry run; `--apply` stops only VMs whose lease it reaped) clear leftovers.
`vm-run.sh` owner records are read, not replaced: a VM a live runner still claims is never stopped.

Do not edit `vm-run.sh` or the live-snapshot scripts while a VM run is in
progress: bash reads scripts incrementally and a mid-run edit corrupts the run.

## How the owner's everyday flows are tested (`make your-day`)

`make your-day` drives the REAL assembled app (the signed debug executable,
as in `make live-snapshots`) through scripted flows with FAKE agents, no paid
calls. Mission 1125. Pieces:

- `scripts/your-day.sh` builds the app and the Go CLI, signs the debug binary
  (`menubar/sign-debug.sh`), runs the `YourDayTests` XCTest target, and merges
  per-flow fragments into `menubar/.build/your-day/report-<timestamp>.json`
  (`flows[{name,pass,evidence,failure}]`, `build`, `signed_identity`,
  `screen_recording`). Exit 0 only when every flow passed.
- `menubar/Tests/YourDay/YourDayApp.swift` launches the app with an isolated
  environment built from scratch: private HOME, a support dir seeded with the
  fixture registry, a throwaway prefs domain (the live-harness marker),
  Midnight theme, and `COMMANDEM_CLAUDE_BIN` and its codex, gemini and
  antigravity siblings pointed at `test/fakeagents`. Methods: `launch`,
  `relaunchPlanned`, `killHard`, `quit`, `waitFor(logLine:)`, `perform`,
  `capture`. The class skips unless `YOUR_DAY_RUN=1`, and `swift-test-full`
  skips the target.
- `YourDayHook.swift` (DEBUG only, inert unless `COMMANDEM_YOUR_DAY=1` with the
  live-harness marker) takes JSON commands from `<support>/your-day/inbox` and
  writes results and a `state.json` (chats, messages with times, busy, session
  ids, approval cards ever shown, windows) to `outbox`. No Accessibility and no
  URL routing, so it can never reach the owner's running app. Built-in actions:
  ping, state, selectProject, addTab, selectTab, sendMessage, setDefault,
  capture, quit. Flow lanes register more with `YourDayHook.register`.
- Fake agents speak each provider's stream protocol. `FAKE_AGENT_SCRIPT`
  selects reply, slow-reply, tool-calls, never-result, resume; a prompt that
  starts `fake:<name> ` overrides per turn. Claude's fake writes a session
  transcript and asks the real PreToolUse hook about each tool command. The
  codex, gemini and antigravity fakes do not write transcripts yet.
  `test/fakeagents/selftest.sh` checks them.
- Red controls: `make your-day-control CONTROL=<name>` reads
  `scripts/your-day-controls/<name>.conf` (env overrides, or a commit to revert
  in the working tree and restore afterwards), runs the named flow and requires
  it to FAIL. A flow is not done until its control was seen failing.

## How the app is tested under interaction (`make soak`)

> Since 2026-12-01 `make soak` refuses on the host (it launches the app); run it with
> `make soak-vm` (see "Native gates that launch the app run in the VM only"). The text
> below describes the harness itself, which is unchanged.

The third harness, and for UI-PERF changes the REQUIRED bar. Born 2026-08-09,
when three typing-driven freezes shipped in one day past unit suites, both
visual harnesses, AND a 60-second idle RenderWatch tail -- because **idle-clean
is structurally not evidence for classes that only fire while the user TYPES
across live chats**. The owner had been the stress harness; this replaces them.

`LiveSoak.swift` (COMMANDEM_SOAK=1, wrapped by `make soak`): launches the real
app beside any running one (singleton bypassed), pointed at a THROWAWAY support
dir via COMMANDEM_SUPPORT_DIR -- so the live app's own render_storms.log lines
can never fail or mask a soak, and soak writes touch no real state. It then
selects three real projects, pins a second pane, and for the soak length (`COMMANDEM_SOAK_SECONDS`, default 90; see
[Test-only switches](#test-only-switches)) TYPES into the composer through real AppKit key events
(`window.sendEvent` -> the composer NSTextView -- no Accessibility permission
needed, unlike CGEvent posting) at ~8-12 chars/s with bursts, while the
non-visible projects' chats receive synthesized message appends (the
multi-live-chat churn) and the selection rotates every ~15s.

PASS/FAIL is deterministic and reuses the shipped instrumentation: ANY new
STALL/HANG/STORM line in the (isolated) render_storms.log, or any new
hang_samples/ file, fails the run and prints the offenders. A pass REQUIRES
the explicit PASS line -- an early exit 0 is not evidence (the first-ever run
was exactly that: a missed singleton carve-out exited 0 before soaking, which
the Makefile now refuses to count).

Honesty about coverage: sessions are NEVER spawned (CommandemChat.start is a
no-op under soak -- zero cloud spend), so the claude proxy pipe, refusal, and
stream-error paths stay uncovered here; churn approximates streaming by
appending whole messages at flush-ish cadence. Transcript preloads are real.
It earned its keep on its FIRST honest run: 75s of typing reproduced the field
freeze as two 5.5s HANGs in pane=detail:Diff with auto-captured samples naming
the exact recursion (CoreText typesetting under nested flex frames), on a build
where 60s of idle had been clean. Doctrine: **a UI-perf change ships only
after `make soak` passes; the soak-caught sample, not intuition, names the
next fix.** Dev-only, macOS-only, never in `go test`.

**The load a harness OMITS is the class it cannot gate (2026-08-11).** The
soak pinned a Diff pane from the start, and the detail:Diff wedge still went
un-reproducible for two days -- because NOTHING EVER CHANGED under that pane.
It mounted once and then cost nothing; a `sample` of a passing run contains no
diff frames at all. The field composition is the opposite: an agent EDITS
FILES CONTINUOUSLY while it streams, so the pane reloads every few seconds for
the whole run. The soak now owns a git repo under the throwaway support dir
(`LiveSoak.prepareWorkRepo`), injects it as a project, pins the second pane to
it, and rewrites a file every few seconds (`COMMANDEM_SOAK_EDIT_SECONDS`, see
[Test-only switches](#test-only-switches)) -- real
FSEvents, the real `refreshFromWatcher` coalescer, real `git diff`. The
harness therefore takes ownership of `model.projects` (the real stream's
snapshot assignment is skipped under soak, `LiveSoak.ownsProjects`) since it
already synthesizes that churn itself. Two calibration facts, recorded because
both were learned the wrong way first:

- **A harness-owned fixture removes an AMBIENT dependency, which is where the
  flakiness lived.** Before this, the pinned pane's content was whatever the
  user's repos happened to be that day -- a loaded pane one day, an empty one
  the next, from the identical command.
- **Size the fixture ABOVE the field, on purpose, and say so.** A tree matching
  a real dirty repo (measured: 142 KB / 3.3k diff lines) PASSES; ~3.7x that
  wedges main for 5.5s and trips the 30s auto-restart. A gate calibrated to
  exactly field conditions sits on its own threshold and is flaky by
  construction. `COMMANDEM_SOAK_DIFF_FUNCS` (see [Test-only switches](#test-only-switches)) tunes it back down for an A/B
  against real scale.

Also honest about what the gate is NOT: pre-fix it failed ~2 runs in 7 at the
stress size, so a SINGLE pass has never been evidence and a single failure is
not a regression. Run it 3+ times. For development, `sample`ing the soak
process (a debug build names our own views, unlike the release app) and
comparing MAIN-THREAD BUSY between two builds is the finer instrument -- the
STALL tier posts one heartbeat per second, so it structurally under-samples
sub-second wedges and cannot serve as a continuous measure.

**A SOAK RATE MEASURED ON A BUSY MACHINE IS NOT EVIDENCE (2026-08-19).** An
entire session of rates -- broken-vs-healthy arms, a field-scale arm, ~30
reps -- was thrown away because the machine had an unrelated process at ~141%
CPU (plus WindowServer ~47%) the whole time, so ambient load sat at 6-7 on 16
cores with NOTHING running. This harness measures main-thread wedges, which is
exactly what ambient load induces, so the arms were measuring the machine. The
tell was never care; it was a CONTRADICTION -- a batch reported 8/8 FAIL while
a hand-run rep of the identical command passed minutes later. Three rules came
out of it, the first two now ENFORCED by `soak-preflight` (which refuses over
35% load/core and names the top consumers, and refuses beside another
CommandemMenuBar since $(SOAKDIR) is one fixed path the target wipes on entry):
quiet the machine; never run two soaks at once; and INTERLEAVE arms rep-by-rep
rather than batching them, because sequential batches let load drift map onto
the arm boundary. What survived the retraction is the useful lesson about
WHICH findings are load-proof: samples and counts (the AttributeGraph leaf
profile, per-view eval counts, remount tallies) held up, while everything
timing-derived did not.



## Test-only switches

The app reads a set of `COMMANDEM_*` environment variables that exist only for
the test, soak and probe harnesses. They stay in the release app, ungated (a
build flag would make the release binary differ from the one the harness
exercised), and every one is **test-only: it does nothing unless set**. Nothing
in normal use sets them, and none is a setting. This is separate from
[dev mode](dev-workflow.md#dev-mode-off-by-default-not-for-normal-use), the
owner-facing switch for the `diag` instruments. Set them through the named
script or `make` target, not by hand in your shell profile, and never against
the real support directory (the harnesses pair them with a private
`COMMANDEM_SUPPORT_DIR`).

| Switch | What it does | Set by |
|---|---|---|
| `COMMANDEM_SNAPSHOT=<dir>` | Runs the off-screen render harness: renders each view to PNGs in `<dir>` and exits (`LiveSnapshot`'s sibling, `Snapshot.swift`). | `make snapshots` |
| `COMMANDEM_SNAPSHOT_ONLY`, `_SCALE`, `_RSS_LOG` | Render one case, render at 2x density, and append per-case `phys_footprint` before and after to a file. | `make snapshots` and snapshot scripts |
| `COMMANDEM_LIVE_SNAPSHOT=<dir>` | Launches the real assembled window beside any running app (singleton bypassed) and captures its own window to `<dir>`. | `make live-snapshots`, `make live-snapshots-vm` (`scripts/live-snapshots-vm.sh`, `scripts/live-snapshots-guest.sh`) |
| `COMMANDEM_LIVE_SNAPSHOT_ONLY`, `_ACTIVATE`, `_PLANT`, `_MIN_STATES`, `_SEED_TURNS`, `_PLAN_COLLAPSED`, `_ALLOW_INCOMPLETE` | Narrow to one state, activate the app (VM only), plant a blank-window control that must turn the gate red, set the declared state floor, seed chat turns, collapse Plan, and (never for a pass) tolerate an incomplete capture. | the same live-snapshot scripts; the `scripts/verify-*.sh` probes |
| `COMMANDEM_SOAK=1` | Launches the soak harness: types into the composer under load for the soak length and reports latency (`LiveSoak.swift`). | `make soak`, `make soak-vm` (`scripts/soak-guest.sh`), `scripts/fieldarm.sh` |
| `COMMANDEM_SOAK_*` (`SECONDS`, `SESSIONS`, `SCREEN`, `SCROLL`, `ADMIRAL`, `BRIDGE`, `PLAN`, `PLAN_MODE`, `DIFF_FUNCS`, `DIFF_SHAPE`, `DIFF_DISPLAY`, `EDIT_SECONDS`, `SEED_ROWS`, `FAT_TITLES`, `HOME_WIDGETS`, `ROADMAP_INTERACTIVE`, `REPO_BROKEN`, `FIELD_DIR`, `FIELD_NAME`, `ALLOW_BUSY`, `PLANT_STALL_MS` and the timing knobs) | Shape the soak: length, screen, fixtures and load. `PLANT_STALL_MS` plants a stall in debug builds as a control. | `make soak` and the `scripts/verify-*.sh` probes |
| `COMMANDEM_SEEDED_DEMO=1`, `_ROOT`, `_CLI_SHA256`, `_BACKEND_SHA256` | Launches the seeded demo workspace from a fixed, hash-bound fixture root. | `scripts/demo_workspace_launch.py`, `scripts/demo_workspace_cli.py` |
| `COMMANDEM_SEEDED_DEMO_CAPTURE`, `_CAPTURE_THEME`, `_CAPTURE_PROBE`, `_SIMULATION`, `_SIMULATION_SHA256`, `_SIMULATION_PROBE` | Paired opt-ins that capture the seeded demo (no activation path) and run its scripted simulation. | `scripts/capture_family_media.py`, `scripts/probe_harbor_simulation.py`, `scripts/test_demo_simulation.py` |
| `COMMANDEM_RENDER_NO_NOTIFY=1` | Keeps the render-storm logging but suppresses the macOS alerts, so a probe does not spam notifications. | `make soak`, `scripts/soak-guest.sh`, `scripts/fieldarm.sh` |
| `COMMANDEM_RENDER_STORM_THRESHOLD`, `_STORM_SECONDS`, `_WARN_THRESHOLD` | Override `RenderWatch`'s storm rate, sustain window and warn rate (see `docs/render-performance.md`). | probe sessions; no script sets them by default |
| `COMMANDEM_REMOUNT_PROBE`, `_MS` | Records the enqueue-to-service gap around a remount (and a control heartbeat) in `RenderWatch`. | set by hand for a remount study |
| `COMMANDEM_AUTOSCROLL_TRACE_FOLLOW=1` | Traces chat auto-scroll follow decisions (`ReadingAnchor.swift`). | `scripts/verify-chat-autoscroll.sh` (with `COMMANDEM_AUTOSCROLL_RENDERERS=fallback`) |
| `COMMANDEM_DASH_STRIP_COLUMNS=N` | Draws exactly N columns in `DashCompactStrip`, no outer `ViewThatFits` (the Plan mount probe's arm D, read once). | `scripts/live-snapshots-vm.sh`, `scripts/live-snapshots-guest.sh` |
| `COMMANDEM_DEBUG_DOCHEIGHT=1` | Logs document height measurements in `DecoratedDoc.swift` while chasing an AppKit layout bug. | set by hand |

Rule for a new switch: name it in this table in the same change, say which
script sets it, and keep its default (unset) behavior identical to the product.

## Debug-build signing and the Screen Recording grant

`make live-snapshots` (and the your-day harness) sign the debug binary through
`scripts/sign-debug.sh`, which uses the Developer ID Application identity when
the keychain has one (selection order in `menubar/signing-identity.sh`), prints
the authority it got, and exits non-zero if a Developer ID was available but not
used. `scripts/sign-debug-test.sh` checks that, including a control that forces
ad-hoc and must be refused. `package-app.sh` and the installed app are
unchanged.

One-time owner step: after the first signed debug run, grant Screen Recording to
`CommandemMenuBar` (identifier `com.scarcrux.commandem.menubar.debug`) in
System Settings > Privacy & Security > Screen & System Audio Recording. The
grant then persists across rebuilds. Never Accessibility.
