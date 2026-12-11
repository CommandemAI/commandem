# Dev workflow: running Commandem while developing it

Two things happen at once in this repo: you **run** Commandem (the menubar app as
your command center) and you **develop** it (commits that rebuild it). This doc
is the contract for how those coexist — what hot-swaps under a running app, what
forces a relaunch, and what survives either.

## What a change forces

Go test hooks and Make test targets share `scripts/git-hooks/go-test-capped.sh`.
It resolves Go caches before moving `HOME`, then supplies private home and
support directories for the whole test run, with a four-package default cap.
Raw writes through the support resolver are refused before reaching the
startup owner's state, even when they do not use the store guards. This is a
lexical guard, not a sandbox against literal paths or symlink aliases.
Tests retain an ordinary `022` umask; the private
home and support roots remain `0700`. Test failures still fail the hook.

| Change | Rebuild (post-commit hook does this) | App relaunch? |
|---|---|---|
| **Go / CLI** (`cmd/`, `internal/`, `go.mod`) | `make install-native` (this Mac) or `make install` (universal) → `~/go/bin/commandem` | **No.** The menubar execs `~/go/bin/commandem` fresh on every action, so the next action runs the new code. |
| **Swift / menubar** (`menubar/`) | `./menubar/build.sh release install` → `/Applications/Commandem.app` | **Yes.** SwiftUI has no hot-reload; a build never restarts the running app, so use "Relaunch to update" to pick up the new bundle. |

The [`post-commit` hook](../scripts/git-hooks/post-commit) (installed once via
`make hooks`) rebuilds whichever artifact a commit changed, so the running app
never executes stale logic. `COMMANDEM_HOOK_DRYRUN=1` prints what it would build.

`open -g commandem://relaunch` is the scriptable twin of the "Relaunch to update"
button: same admission checks and chat pause. It writes
`diagnostics/relaunch-receipt.json` under the support directory, which the new
process completes with its pid and start time, so a script can confirm the
running app is the new bundle.

**Practical consequence:** the vast majority of work here is Go/CLI, which needs
**no restart** — keep the app open and it picks up new logic live. Only a
`menubar/` change needs a relaunch, so batch those and relaunch on your schedule.

## Commit message hook

`make hooks` also installs `scripts/git-hooks/commit-msg`, which enforces the
CLAUDE.md commit rules:

- Subject matches `<type>(<scope>): <subject>` with type `feat|fix|docs|test|chore|refactor|perf|build|ci|style|revert`
  (scope optional, `!` allowed), at most 72 characters.
- No `Co-Authored-By:` trailer.
- `wip:` / `wip(scope):` checkpoint subjects are allowed only off main, so agent
  workbench branches may checkpoint. `fixup!`, `squash!` and `amend!` are also
  off-main only.
- Landing merges use Conventional Commit subjects such as
  `chore(merge): land receipt checks`, at most 72 characters. Git's generated
  `Revert "..."` subjects are accepted.

A refusal names the broken rule and the offending subject, and prints a valid
example. There is no skip flag: fix the message (never `--no-verify`).

The `pre-push` hook additionally refuses a push to `main` when any outgoing
commit has a `wip` subject (so a checkpoint cannot reach GitHub inside a
merge), and prints the offending commit ids. `COMMANDEM_SKIP_ROADMAP_CHECK=1`
does not bypass it. Squash or reword the checkpoints on the branch first.
Tests: `test/e2e/commitmsg_test.go`.

The managed pre-commit hook checks the primary checkout's write window
before an ordinary commit. `make hooks` installs the same check for raw Git
merge commits and preserves an existing unrelated merge hook so you can
chain the check from it. Linked workbench commits are exempt. Run
`commandem window show PROJECT` to see the holder, reason, and expiry.
Use `commandem workbench land` for a guarded fast-forward because Git does
not call its merge-commit hook for a fast-forward.

The `web-dist-guard` pre-commit hook keeps `web/dist` in step with
`web/src`. It runs only when a commit stages `web/src/` or `web/package*.json`
(any other commit skips it at once). It rebuilds the bundle with
`go run ./web/gen` and byte-compares it to the staged `web/dist` files; on a
mismatch it refuses with "run go generate ./web/... and stage web/dist". The
generator reads the working tree, so stage what you built. It needs
`npm install` in `web/` once per checkout, so a fresh workbench must run it
before its first web commit (without it the hook refuses and shows the build
error). Skip, disclosed: `COMMANDEM_SKIP_WEB_DIST_CHECK=1 git commit ...`.
Tests: `test/e2e/web_dist_guard_test.go`.

The `pre-push` hook also verifies Mission trailers per outgoing commit (only
new commits, never history already on the remote): every `Mission: m-<id>`
must name a Mission that exists at that commit, and a commit that adds or edits
`.commandem/roadmap/missions/<id>.toml` must list `<id>` among its Mission
trailers (several files, several trailer lines). The refusal names the expected
id. A merge is judged by its own trailer only. Known limit: a commit that
touches no Mission file and cites an id that exists (the 9359319ff shape) cannot
be convicted deterministically and passes. Tests:
`test/e2e/prepush_mission_trailer_test.go`.

## Hook build concurrency

`make hooks` installs the tracked hook sources. The full Go push check,
commit-time package discovery, vet and contract checks, and CLI installer
builds use a package concurrency limit of four by default. Set
`COMMANDEM_GO_JOBS` to a positive integer to select another limit for a quiet
machine, for example `COMMANDEM_GO_JOBS=8 git push origin main`. A lower
`GOFLAGS` package limit is preserved. Invalid limits refuse before a hook check or installer compiler build starts.
The installer still inspects its toolchain and complete input set before build.
This changes resource use only: failures still block the hook, and a failed
push check never creates a tested-tree record.

**The push gate tests the pushed commit, not the live checkout
(2026-11-25).** `pre-push` exports each pushed commit to a throwaway shared
clone (detached at that exact sha, about 3 s), runs the pre-push stage there
and records a pass for the tree captured at export (`tested-tree.sh
record-export`, refused when the export is dirty or its tree differs). The skip
decision is `check-tree` on the pushed sha's tree alone. Merges or file writes
landing in the checkout mid-run no longer change what is tested or recorded;
the framework's "files were modified" check still runs, inside the export, where
it catches a hook or test that dirties the pushed tree. Tests:
`test/e2e/testedtree_test.go`.

The direct app builder defaults `COMMANDEM_SWIFT_JOBS` to four and rejects an
invalid value before SwiftPM starts. Existing focused commit checks, full
native gates and the delivery worker already use two jobs and keep that lower
limit. Source helpers may work in parallel; run heavy compilers and suites one
at a time through `commandem slot run` and use the Swift FIFO for native work.
These limits reduce concurrent compiler work; they do not guarantee that the
app cannot hang or establish the cause of a past hang.

A queued `slot run` never vanishes silently (Mission m-a7a462a7). Each job has a
record under the slot directory (`jobs/<id>.json`, 0600) that survives its
waiter: `commandem slot status` lists queued, running, finished and GONE jobs,
and `commandem slot status <id>` shows one (non-zero for a gone job or a failed
run). A waiter that receives SIGHUP, SIGTERM or SIGINT, loses its queue record
or cannot read the queue prints which gate held it, the load, how long it waited
and what to do, and exits non-zero (128 plus the signal for a signal). A waiter
killed outright (SIGKILL) cannot speak; the next `slot status` reads its record
as gone with the parent chain it was started under. Evidence for this design:
on 2026-12-03 a Codex lane ended its turn 22 s after queuing at position 7 and
the runtime failed the background command (exit -1) 57 ms later. To keep a job
alive when the session or turn that started it ends, start it detached with
`COMMANDEM_SLOT_DETACH=1 commandem slot run --label X -- <command>`: it returns
at once with a job id, runs in its own session (it ignores SIGHUP), writes its
output to `jobs/<id>.log` and records its exit code on the job.

**Where a detached job runs.** On macOS the job is handed to launchd
(`launchctl submit`, label `com.commandem.slotjob.<id>`, your own user domain,
no root), so it is a child of launchd and not of the lane: a harness that kills
the turn's whole process tree (not only its process group) cannot reach it. A
setsid child, by contrast, is still the launcher's child until the launcher
exits (a tree walk in that window killed it in 2 of 5 test runs). Elsewhere, and
if `launchctl submit` fails (it says so on stderr), the job falls back to a
setsid child with the weaker guarantee. `COMMANDEM_SLOT_NO_LAUNCHD=1` forces the
fallback (a test knob).

launchd gives a job its own minimal environment, so the caller's environment
and working directory travel in a 0600 file `jobs/<id>.env` (NUL-separated, so a
newline in a value is safe and no secret sits on a command line). Only its path
is on the command line, through `env(1)`. The job reads and deletes the file
first thing, restores the environment and directory, and removes its launchd
entry when it ends. A queued detached record has no pid until the job starts
and gets a minute of grace before it can read gone. `jobs/<id>.log` files are
pruned with their record after 24 hours.

The e2e slot lab (`test/e2e`) runs every case in a private HOME, support dir and
slot dir, removes the launchd jobs it created when the case ends, and the
survival test asserts the job adopted the private environment. Lesson: a test
that deliberately breaks environment forwarding must also point HOME and the
support dirs at a private directory for the whole process, so even the broken
variant cannot reach the real support dir (the first broken run leaked job
records into the real one).

## Do ongoing tasks survive rebuilds and restarts?

**Durable state — always.** Everything Commandem tracks is on disk with atomic
writes, schema versioning, and corruption quarantine: `agents.json` (the run
ledger), the queue, receipts, memory, roadmap, ack/snooze, monitor/health/links
state. Agent phase transitions commit to disk *before* claude spawns, and a
reconciler marks dead-pid runs failed. So the **record** of what's happening is
never lost across a rebuild or a restart.

**Running processes — depends on how they were launched:**

- **A Go rebuild never kills a running process.** Replacing `~/go/bin/commandem`
  leaves already-running `commandem`/`claude` processes on the old inode; they run
  to completion. New invocations get the new binary.
- **An app relaunch tears down in-app panes.** Chat sessions and terminal PTYs
  are stopped on app quit (by design, `stopAll`). Durable state and *detached*
  work are untouched.

**To make an agent run bulletproof across an app relaunch, detach it:**

```bash
commandem autopilot   <proj> "<goal>"        --yes --detach
commandem orchestrate <proj> --task ... --execute --yes --detach
commandem conduct     "<goal>" --all      --execute --yes --detach
```

> Superseded (2026-11-12): the surfaces are named Fleet, Bridge, Outpost, Crew, Squadron and Log, and screens follow Plan, Bridge, Review; "Command Center" is the old label.

`--detach` re-execs the run in its **own session** (setsid — no controlling
terminal, its own process group), decoupled from whatever launched it (a
terminal that closes *or* the menubar app quitting/relaunching). Output goes to
a log under `~/Library/Logs/`; the command prints the pid + log path. It
requires `--yes` (a backgrounded run can't show a confirmation prompt). The
menubar Command Center passes `--detach` automatically on its execute paths, so
fleets launched from the app already survive an app relaunch.

Monitor and stop detached runs the usual way — state is on disk, so these work
across restarts:

```bash
commandem queue --watch     # live run monitor
commandem kill --all        # the emergency brake (a stop sentinel the run polls)
```

For an always-on queue drainer independent of the app, install the launchd
runner: `commandem runner --install` (RunAtLoad, `KeepAlive=false`, kill-switch
safe).

## Claim-evidence rule and the acted ack

A lane report that says pushed, delivered or done quotes the output that
verifies it (push result, `announce --receipt` line, test exit code). The
announce lifecycle is staged, delivered, read, acted. Delivered and read are
observations of the receiver's process; only the receiver running
`commandem announce --ack <id> --evidence "<verifying output>"` moves a note to
acted. The ack is refused without evidence, the first ack wins, it is stored in
its own file (`announce_acks/<id>.json`, additive) and the final stdout line is
`acted <id> <rfc3339>`. A note with no ack never shows acted.

## Keep Spotlight out of build folders

Workbenches and build output churn many thousands of files, and macOS
re-indexes each change. Put an empty `.metadata_never_index` file in the
workbench parent folder and other heavy folders so Spotlight skips them. The
list of folders, the full switch-off, and what Commandem loses with indexing
off are in `docs/known-limitations.md`, "Spotlight and Finder indexing can
slow builds and the app".

## Landing: small branches, two landers, nightly suite (owner decision 2026-11-30)

Trigger: batches landed 1-3 hours apart, 9 of 11 Claude workbenches were
clogged with queued or stale branches, and Codex sat at 4% weekly use. The
operational rules live in the lane rules file; this is the policy.

- **Small branches land on their own.** A branch qualifies when it touches
  about 5 files or fewer, none reserved (`cmd/commandem/agentq.go`,
  `runner.go`, `autopilot.go`, `orchestrate.go`, `internal/agents/*`); has no
  Swift window-level change that needs a VM check (narrow Swift unit or
  snapshot tests are fine); has a passing done-receipt covering its changed
  packages and a targeted test seen red first; merges cleanly onto main; and
  passes `go build ./... && go vet ./...` plus its scoped tests on the merged
  tree. It then lands through the normal hooks under the write window,
  installs if Go changed, and pushes. `scripts/land-small.sh` checks the
  criteria deterministically (spec: `docs/specs/land-small.md`).
- **Two landing lanes.** The coordinator lands Swift and app batches. The side
  lane lands Go-only batches (no Swift, `menubar/`, `ios/` or reserved files).
  Only one write window is held at a time and holds are short; pushes
  serialize through the git shim pre-push lock. A lander never resolves a
  conflict in another lane's logic: the branch goes back to its lane, which
  rebases (backup ref first, never stash) and re-qualifies.
- **Full suite nightly.** `make test` moves off the per-batch path to a
  nightly run on main (`scripts/nightly-suite.sh`); a failure files a Lookout
  owner step. Until the job is scheduled the coordinator runs it once a night.
  The nightly also runs the ordinary Swift cohort (`scripts/nightly-swift.sh`,
  `make swift-test-full`, no app launch) and reports its own line,
  `nightly-swift: result=pass|fail|pass-by-memo|skipped`. A real pass records
  `last_green` in `<support>/nightly-swift.json`; `pass-by-memo` means a
  verified `swift-full` tested-tree memo (recorded by the VM batch) covers the
  tree, which makes that memo read by something; it never moves `last_green`.
  `COMMANDEM_PLANT_TEST_FAILURE=1` in the nightly must file a red owner step.
  `scripts/flaky-ledger.py` reads the per-test `*.test.jsonl` results: a test
  that failed and passed on the same commit is `flaky`; a failure is re-run once
  at `-p 1` and `passed-on-retry` is its own state, never green (exit 3);
  quarantine entries need an expiry date and an expired one is red. The nightly
  runs it on a failed Go run and adds its lines to the owner step. Server
  results share the same files; no separate server line yet.

## Scoped pre-push tests, full suite in the background (owner decision 2026-12-02)

Trigger: a push ran the whole `go test ./...` (15 to 20 minutes under load) for
changes that touch one package. Mission m-8440db10.

- **Scope.** `pre-push` runs `scripts/git-hooks/push-scope.py` on the exported
  tree. It diffs the pushed range against the remote ref, maps changed files to
  Go packages, and adds every package that imports them, directly or
  transitively, counting test-only importers (`TestImports`, `XTestImports`).
  `cmd/commandem` and `test/e2e` are excluded from the reverse-dependency
  closure (owner decision 2026-12-02: they are the slowest packages and import
  nearly everything). They join a scoped push only when a file inside
  `cmd/commandem` changed (both run, since e2e drives the built binary) or inside
  `test/e2e` (it alone). A changed file outside any package selects no Go test
  package; `menubar/`, `ios/`, `web/` and other shells select nothing.
- **Accepted risk.** An internal change that breaks only a `cmd/commandem` or
  e2e test (a golden, a verb's output, a site pin) passes the push and is caught
  by the background suite (every 3 landings) or nightly, with the commit range
  to bisect. A docs-only push runs zero Go test packages.
- **Always run.** `go-test-capped.sh` with `COMMANDEM_GO_TEST_SCOPE_FILE` first
  runs `go build ./...` and `go vet` on the changed packages, then tests the
  selected packages with the same serial-split rules (terminal tests stay
  `-p 1`). Docs checks stay in this fast layer even with zero packages:
  `scripts/verify_docs_freshness.py` for any `docs/` or `gallery/` change (blocking; `COMMANDEM_DOCS_FRESHNESS_ADVISORY=1`
  reports a red check without failing, disclosed on stderr), plus the
  CLI goldens, verb-doc and flag-placeholder tests and the site-pin tests when
  `docs/verb-index.md`, `gallery/reference*` or help goldens change. The roadmap
  binding and secret scan are unchanged.
- **Full suite still required** for `cmd/commandem/{agentq,runner,autopilot,
  orchestrate}.go`, `internal/agents/*`, `internal/policy/*`, `scripts/git-hooks/*`
  and its embedded copy, `.pre-commit-config.yaml`, `Makefile`, `go.mod`/`go.sum`,
  `COMMANDEM_FULL_SUITE=1`, and any doubt: a new branch, a remote commit not
  present locally, a failed diff or `go list`. The hook prints `pre-push: test
  scope: full: <reason>` or `scoped: n of m packages`.
- **Memo.** A scoped pass is recorded as `go-scoped-<hash of the scope>` by tree;
  a full pass as `go`. A full pass satisfies a scoped push of the same tree; a
  scoped pass never satisfies a full requirement.
  A receipt (`scripts/git-hooks/tested-tree.sh`) is written only after a pass,
  atomically at 0600, and records the environment it passed in: tree, toolchain,
  sha256 of the commandem binary, sha256 of the gate scripts, Go compiler and
  linker hashes, epoch, and a MAC over a per-clone key. A lookup skips the suite
  only when all of those match, the MAC verifies and the receipt is under
  `COMMANDEM_TESTED_TREE_MAX_AGE_SECS` old (default 7 days) and not future-dated.
  A forged, edited, stale or other-environment receipt runs the tests. Not a
  security boundary; it removes redundant work between honest runs.
- **Background full suite.** `post-commit` (which post-merge delegates to) counts
  each landing on the primary's `main`. On the Nth (`COMMANDEM_BACKGROUND_SUITE_EVERY`,
  default 3, 0 disables) `scripts/git-hooks/background-suite.sh` does NOT start a
  run: a daytime full suite loaded the machine (Mission m-a7a462a7). It records a
  `pending` marker (commit and time) in `<support>/prepush-full-suite.json`
  (counter, `pending`, `last_green`, `last_run`, written under a lock by temp file
  and rename) and the nightly run (`scripts/nightly-suite.sh`, hour read from
  `scripts/launchd/*nightly-suite.plist`) covers it. A recorded run clears the
  marker only when its commit contains the pending commit. Every count and
  deferral, and every hand-started `background-suite.sh run <sha>`, is appended to
  `<support>/background-suite/decisions.log` with its reason. A failure files an
  owner step on Mission m-8440db10 (`COMMANDEM_BACKGROUND_SUITE_MISSION`; falls
  back to the first `now` Mission) whose note gives the commits since the last
  green, the failing tests and the log path. Nightly runs record `last_green` too.
- **A push tests only what it pushes (owner 2026-12-10).** The pre-push hook no
  longer refuses a push to `main` because the full suite is stale. The pushed
  range is gated by its own scoped tests (the changed Go packages and their
  importers, the focused Swift classes), or by a recorded green of the exact
  tree; a red scoped test still refuses. A stale, failed or inconclusive full
  suite prints a WARNING in the hook, and shows as the `full suite (nightly)`
  check in `commandem health` (so on the Bridge). `COMMANDEM_SKIP_FRESH_GREEN_CHECK=1`
  still works and silences the warning, disclosed on stderr. The roadmap trailer
  and the wip allowlist checks are unchanged.
- **Unslotted heavy commands are refused under load.** The agent PATH shims for
  `go test`, `swift test|build` and `xcodebuild` route an unslotted run through
  `commandem slot run`; when the 1-minute load exceeds the slot threshold
  (`COMMANDEM_SLOT_MAX_LOAD`, default 2.5 x CPUs) they refuse instead with
  `commandem: refused: ... Run: commandem slot run --label X -- <cmd>`. A run
  inside a slot (`COMMANDEM_SLOT_HELD`) is never refused.
- **What scoping can miss.** Behavior that only a distant package's test
  exercises through a path the import graph does not show (a spawned binary,
  files read by name, `contract/` files) is caught by the nightly run (and a hand-run background suite), not by the
  push. A red background run names the commit range to bisect.

## The recommended loop

1. **Keep the app running.** Do Go/CLI work freely — it hot-swaps underneath.
2. **Batch `menubar/` changes** and relaunch when it suits you; nothing durable
   is lost by the relaunch.
3. **Run long agent work with `--detach`** (or the launchd runner) so it never
   depends on the app's lifecycle. Watch it with `commandem queue --watch`.
4. **`commandem kill` is the only brake** — nothing auto-resurrects a killed run.

## Moved from CLAUDE.md (2026-11-12)

> Moved verbatim from the root CLAUDE.md (original line ranges: 1,54 2762,3070). Unedited.

# Commandem

Personal command center for coordinating coding work and folder-scoped document work across multiple projects. Receives status from sources (its own registry, git, gh, claude sessions, VS Code), dispatches work back to them (open project in claude, VS Code, terminal). Local-first; Notion / Linear are optional sync targets at most.

Scope evolution (recorded honestly, not implicit): commandem no longer only *observes + dispatches* — `commandem brief` *writes* a delimited polaris-managed block (polaris-awareness + standing directives) into each registered project's `CLAUDE.md`. Deliberate, in-scope extension of the committed per-project contract model (`commandem.toml`/SPEC): idempotent, dry-run-first, user-invoked, your prose preserved byte-for-byte, refused on ambiguous markers. Not PM/non-coding creep — commandem owning more of the *coding* contract it already coordinates.

Sibling project: beacon (menubar app + alert system for long-running jobs). Beacon stays a sensor; commandem ingests its history (not its status stream, which was retired 2026-05).

See `docs/known-limitations.md` for a living catalog of structural gaps (best-effort guardrails, platform support, Anthropic account/billing surfaces this project cannot reach) -- read it before assuming a capability that sounds adjacent to a shipped one actually exists.

## Dev mode (off by default, not for normal use)

Dev mode switches on instruments that exist to find app lag and memory growth
(Mission m-25de40da, "App lag and memory: instruments before fixes"). It is
off by default and is not part of normal use or the public release. Turn it on
either way:

- **Setting:** `commandem prefs dev_mode true` (`prefs dev_mode false` turns it
  off; the key is additive and absent when off). The app reads it once at
  launch, so relaunch the app after changing it.
- **Environment:** `COMMANDEM_DEV=1` for one process (the CLI, or the app when
  launched with it). `ApplyEnv` exports the setting as `COMMANDEM_DEV`, so
  app-spawned children agree.

It turns on exactly these, and nothing else:

- the `commandem diag memory` and `commandem diag lag` verbs. Outside dev mode
  they are hidden from help and refused with `commandem: diag is dev mode
  only...` and exit 1;
- the app's "Capture Lag Sample" tray menu item (absent when off);
- the app's memory sampler (every 5 minutes to `diagnostics/memory.jsonl`) and
  its 250 ms main-thread stall log (`diagnostics/stalls.jsonl`). They do not
  start when off.

The helper is `support.DevMode()` in Go and `DevMode.enabled` in Swift
(`LagInstruments.swift`). Other dev-only candidates are a separate decision. The harness environment
variables (soak, snapshot, seeded demo and the probes) are a different thing:
they are test-only, ungated and do nothing unless set; see
[Test-only switches](testing.md#test-only-switches).

## Install

Commandem is a Go binary. No interpreter, no venv.

To use it, Download the Mac app (Apple silicon) from https://commandem.ai or https://github.com/CommandemAI/commandem/releases. The packaged app embeds the `commandem` CLI at `Contents/Helpers/commandem` and uses it itself; it does not put a `commandem` command on your `PATH` by itself. To run the CLI from a terminal, choose **Install Command-Line Tool…** in the app's Help menu (or run `commandem setup cli --install` from the embedded binary). It links a user-writable folder on your `PATH` (`/opt/homebrew/bin`, `/usr/local/bin`, else `~/.local/bin`) to the copy in the app, never needs administrator rights, and refuses to overwrite a `commandem` you put there yourself.

For contributors, build from source (clone the public repo, github.com/CommandemAI/commandem):

```bash
# Local development, version-stamped from `git describe` (preferred):
git clone https://github.com/CommandemAI/commandem.git
cd commandem
make install-native          # Go binary for this Mac -> ~/go/bin/commandem

# Plain `go install ./cmd/commandem` also works — it just has no ldflags
# stamp, so the version falls back to the embedded VCS revision
# (e.g. "dev+abc1234 (dirty)"). resolveVersion() makes both honest;
# the Makefile build is preferred because it reports a clean tag.
```

Version + update surface (no auto-update — notify only):

```bash
commandem version             # resolved version + go/os/arch
commandem version --check     # query GitHub tags; report if newer (no apply)
commandem update              # prints how to update: the Mac app updater or GitHub Releases
commandem update --restart-daemon   # accepted for old scripts; nothing to restart
```

`version --check` / the tag lookup go through the authenticated `gh`
CLI first (it reuses your sign-in and avoids the unauthenticated rate
limit), falling back to an unauthenticated API GET when `gh` is absent.

The language choice (Go, not Python) is deliberate: commandem is a hot-path CLI with sub-10ms cold-start, single-binary distribution, and native goroutines for the parallel source fan-out coming in phase 3. Beacon stays in Python because it's a daemon (cold-start paid once via launchd) and tied to `rumps` for its menubar — the language asymmetry is intentional and the two communicate via JSON (`beacon status --json`, `beacon projects --json`), not shared code.

## Apple silicon release verification

Run `make verify-install` before release: it checks installed app/CLI identity,
signing, and ARM64 support in the app bundle and every installed commandem-*
helper. `make verify-architectures` runs only the architecture audit. App
packaging also rejects Intel-only nested Mach-O files before installation.
The optional research helper is installed with `make install-sweep`, which
builds a Universal binary explicitly, independent of the Go toolchain host
architecture. Do not use an unqualified Intel-host build for distributed helpers.


## Packaging a release

A packaged app is a different artifact from a local build. `menubar/build.sh`
output has no `commandem` inside it (the app looks in `~/go/bin`,
`/opt/homebrew/bin`, `/usr/local/bin` and `~/.local/bin`), is signed without
the hardened runtime, and uses `--timestamp=none`. None of that changes for
local builds. Packaging runs on a finished app and never edits it.

Release packages are built from the curated public export tree, not from the
private checkout, so the shipped app's `CommandemGitCommit` names a commit that
exists in the public repo. Steps (owner machine, main HEAD committed):

0. `make beta-tree TREE=/tmp/commandem-release-tree SWIFT=resolve` stages the
   export (a fresh one-commit repo with `release/public-export.marker`). Run
   everything below from inside that directory, not the private checkout:
   `cd /tmp/commandem-release-tree`. Build number there is `BUILD_NUMBER_BASE`
   plus the export's commit count. Pass `PACKAGE_ARGS=--release` to `make
   package`: it refuses unless the tree is the export, has no uncommitted
   tracked changes, and the app's `CommandemGitCommit` equals the tree's HEAD.
   Developer builds and dry runs without `--release` are unchanged.
1. `./menubar/build.sh release` builds `menubar/.build/Commandem.app` (heavy:
   run it under `commandem slot run`; it does not install). Build it inside the
   export tree so it stamps the export's HEAD.
2. `make package PACKAGE_ARGS=--release` (add `--dry-run` to print every
   command and run none; `--release` is still checked then). It needs `COMMANDEM_APPCAST_URL` and
   `COMMANDEM_SPARKLE_PUBLIC_KEY` (see "Updates" below) and refuses, naming
   the variable, if either is missing. `scripts/package-app.sh` copies the app
   to `menubar/.build/package/stage`, builds a universal (arm64 + x86_64)
   `commandem`, embeds it at `Contents/Helpers/commandem`, writes `SUFeedURL`,
   `SUPublicEDKey` and `CFBundleVersion` into the staged Info.plist, signs
   inside-out (the CLI binary; Sparkle's XPC services, `Autoupdate` and
   `Updater.app`; `Sparkle.framework`; then the bundle) each with
   `--options runtime` and `--timestamp`, the bundle also with
   `menubar/Resources/Commandem.entitlements`, runs
   `codesign --verify --deep --strict` and `/usr/sbin/spctl -a -vv`, and writes
   `Commandem-<version>-b<build>-macos-<arch>.zip` plus a `.sha256`. `<arch>` is read
   from `lipo -archs` on the app executable (`Contents/MacOS/Commandem`): `arm64`
   for Apple silicon only, `universal` only when the executable holds both
   arm64 and x86_64; an executable without arm64 is refused. The embedded CLI
   and Sparkle are universal and do not change the name. The detected
   architectures are printed. The
   identity comes from `menubar/signing-identity.sh`
   (`COMMANDEM_CODESIGN_IDENTITY` or the keychain); ad-hoc is refused. `spctl`
   reports rejected until notarisation.
3. `COMMANDEM_NOTARIZE_APPROVED=1 COMMANDEM_NOTARY_PROFILE=<profile> make notarize`
   submits the zip with `notarytool`, staples the staged app, re-zips and
   rewrites the checksum. It refuses without the approval variable. The first real notarization needs the
   owner's explicit approval; run it with `PACKAGE_ARGS=--dry-run` first.

4. `make dmg DMG_ARGS=--dry-run` builds the release disk image from the
   stapled staged app: `Commandem.app` plus an `/Applications` symlink,
   `Commandem-<version>-b<build>-macos-<arch>.dmg` and a `.sha256` beside the
   ZIP. Dry run signs ad-hoc, never calls `notarytool` or `stapler`, and prints
   the identity selector, notary profile and artifact paths plus the "release
   artifacts" list (ZIP and DMG checksum lines). Release day:
   `COMMANDEM_NOTARIZE_APPROVED=1 COMMANDEM_NOTARY_PROFILE=<profile> make dmg DMG_ARGS=--notarize`
   signs with the Developer ID identity (`menubar/signing-identity.sh`),
   submits the DMG, staples and validates it, and rewrites the checksum. It
   refuses without the approval variable and the profile, before building.
   Sparkle's enclosure stays the ZIP: the appcast is unchanged and the DMG must
   not be copied into the appcast archive directory. Nothing is uploaded;
   publishing both files is a separate owner-approved step.

After notarizing, `make verify-package VERIFY_ARGS="--zip <the zip>"` is the
release gate: it unzips the shipped zip and fails unless the app is stapled
(`stapler validate`), Gatekeeper accepts it as Notarized Developer ID, the feed
URL is the configured release feed and the public key is the committed one.
For a release candidate, check the staged app before notarizing with
`VERIFY_ARGS='--pre-notarization --require-universal --app "<stage app>"'`.
Keep the output with the candidate's qualification evidence. The verifier
checks for both `arm64` and `x86_64` in the app executable itself. After
notarization, rerun the ZIP check against the exact archive that will ship.
An arm64 tester archive can provide install evidence for the tester build.
The release candidate needs its own universal ZIP and install evidence.
`make appcast` checks the generated item against the zip and embeds the
CHANGELOG "Release notes for the update prompt"; its default download prefix is
the exact per-tag URL. `scripts/release-version.sh --set-date YYYY-MM-DD`
stamps the CHANGELOG heading with the release date. `make release-script-test`
runs the packaging, verify, version, feed, export and appcast script tests (part
of `ci-local`).

For a standalone macOS CLI, run `make package-cli` with
`CLI_PACKAGE_ARGS="--commit <full release commit>"` after staging the signed
desktop app. The ZIP contains the same universal helper and the license.
Packaging checks both helper slices for Developer ID, hardened runtime, a
secure timestamp and the app's Team ID, then checks the packaged binary's
reported version. Keep `commandem-cli-<version>-b<build>-macos-universal.zip`
and its SHA-256 sidecar outside the Sparkle appcast directory.

The CLI ZIP has its own notarization submission. Rehearse through
`make notarize-cli` with the approved profile and
`CLI_NOTARIZE_ARGS="--zip <CLI ZIP> --dry-run"`. A real submission requires
the owner's approval and `COMMANDEM_NOTARIZE_APPROVED=1`. Standalone
updates are manual. Verify the sidecar before replacing the binary.

One-command rehearsal: `make beta-package` builds the app (under the Swift
build lock, `COMMANDEM_SWIFT_JOBS=4`, never installed), packages it with the
Developer ID identity if the keychain has one (else ad-hoc with a loud
warning, never notarizable) and runs `scripts/verify-package.sh` (embedded CLI,
hardened runtime on every code object, Team ID, timestamp, entitlement
allowlist, feed keys, license guard, deep/strict verify, spctl recorded). With
no feed variables it uses placeholders and writes to
`menubar/.build/beta-package-local-check`, which is not releasable. The
secure timestamp contacts Apple's timestamp server; nothing is notarized.

Entitlements are the minimum the hardened runtime needs for features that work
today: `device.audio-input` (dictation) and `automation.apple-events`
(Terminal automation, notification fallback). No `cs.*` exceptions: the only
embedded framework is Sparkle, re-signed with the app's own identity so library
validation accepts it. Sparkle needs no entitlements for a non-sandboxed app,
and none of the sandbox ones are used.

### Architecture: Apple silicon first

Owner decision, 2026-11-16: "Apple silicon only for now; rename the package to
say so; we can release an untested mac version too if time allows." The first
release is Apple silicon only, so `menubar/build.sh` output (arm64 executable)
packages as `...-macos-arm64.zip`. `generate_appcast` infers the architecture
from the archive's slices and writes
`<sparkle:hardwareRequirements>arm64</sparkle:hardwareRequirements>`
(`menubar/.build/checkouts/Sparkle/Sparkle/SUAppcastItem.h` and `SUConstants.h`;
`generate_appcast --help`: "infers the minimum system OS and hardware
requirements ... detecting which architecture slices are available"), so Intel
Macs are not offered it. `scripts/make-appcast.sh` warns if an arm64 archive's
appcast entry lacks that element; check the generated `appcast.xml` yourself.

Optional, only if time allows: an Intel-inclusive build. Nothing below is
implemented. `menubar/build.sh` would have to build the app executable for both
architectures (SwiftPM `--arch arm64 --arch x86_64`, which needs the output path
and the `.build/<config>` lookups, including Sparkle.framework's, revisited) and
`verify-architectures.py` is called with the default `--arch arm64` check only.
It roughly doubles compile time. Such a build has not run on Intel hardware: it
is UNTESTED there and its release notes must say so. The packaging script would
then name it `-macos-universal` by itself, since the name follows the binary.

### Build number floor (public export)

Sparkle orders updates by `CFBundleVersion`, which `scripts/release-version.sh
--build` (and so `package-app.sh`) sets to `git rev-list --count HEAD`. The
public repo is a fresh one-commit export, so that count restarts at 1 and would
sort below every build already installed. The scheme:

- `release/version.env` pins `BUILD_NUMBER_BASE` (10000; the private count was
  7,706 on 2026-11-24 and grows about 140 a day). Raise it, never lower it.
  `scripts/test_release_version.py` fails when the private count is within 500
  of the base.
- `scripts/release_public.py` adds `release/public-export.marker` to the export.
  The private repo has no such file.
- With the marker present, build number = `BUILD_NUMBER_BASE` + commit count
  (always above the private history). Without it, build number = commit count.
  Raise the base before a private count could reach it.
- `scripts/test_release_version.py` builds a one-commit temp repo and asserts
  the number beats the private count; it also asserts `LSMinimumSystemVersion`
  in `menubar/Resources/Info.plist` equals the `Package.swift` macOS platform.

### Updates (Sparkle 2)

Packaged builds check the appcast published as a GitHub Releases asset; developer builds never do.
The updater exists only when Info.plist has both `SUFeedURL` and
`SUPublicEDKey`; `menubar/build.sh` embeds the framework (the binary links it)
but never writes those keys, so a local build has no updater, no network check
and no "Check for Updates..." item. Automatic checks follow Sparkle's own
consent prompt; nothing here enables them silently.

Version scheme. Sparkle compares `CFBundleVersion`. `build.sh` stamps
`CFBundleShortVersionString` from the nearest tag (the 0.1.0 in
`menubar/Resources/Info.plist` is the fallback) and `CFBundleVersion` as
commits since that tag, which RESETS at every tag, so a developer build number
is not a valid Sparkle version. A package therefore overwrites `CFBundleVersion`
with a monotonic build number: `--build-number N`, else
`COMMANDEM_BUILD_NUMBER`, else `git rev-list --count HEAD` (trunk-based history,
so it only grows). Non-numeric, zero or zero-padded values are refused. The
developer stamp fields other tools read (`CommandemGitCommit` etc.) are not
touched.

Owner-only steps, in order (this tooling never does 3 to 6 for you):

1. Once: `menubar/.build/artifacts/sparkle/Sparkle/bin/generate_keys`. It stores
   the private EdDSA key in your login Keychain and prints the public key. The
   public key is committed as `release/sparkle-public-ed-key`. Never copy the
   private key anywhere. (`generate_keys -x file` exports it; do not.)
2. `export COMMANDEM_SPARKLE_PUBLIC_KEY=<printed public key>` and
   `export COMMANDEM_APPCAST_URL=https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml`
   (the feed Commandem ships; `scripts/beta-package.sh` defaults to it, while
   `make package` and `make appcast` still need the variable set). Upload the
   zip and `appcast.xml` as assets of the GitHub release; set
   `--download-url-prefix` to the release's asset URL for `make appcast`.
3. `./menubar/build.sh release`, `make package`, then, with approval,
   `COMMANDEM_NOTARIZE_APPROVED=1 COMMANDEM_NOTARY_PROFILE=<profile> make notarize`.
4. Copy the notarised zip into `menubar/.build/appcast/` (keep earlier
   releases there so the feed keeps its history), then
   `make appcast APPCAST_ARGS=--dry-run` and `make appcast`.
   `scripts/make-appcast.sh` runs Sparkle's `generate_appcast`, which signs
   with the Keychain key; the script never reads, prints or passes the key and
   uploads nothing.
5. Review `menubar/.build/appcast/appcast.xml`.
6. Upload the zip and `appcast.xml` as assets of the GitHub release (the feed
   URL in step 2 resolves to the latest release's `appcast.xml`). Uploading and
   publishing are separate, owner-approved actions outside this tooling.

Double prompt. In a packaged build Sparkle's install-and-relaunch is the update
path. `AppUpdateWatch` ignores the bundle-changed signal while Sparkle reports
it is installing (`UpdaterController.installInProgress`), so the developer
"Relaunch to update" banner does not announce the same change. Sparkle's
relaunch is postponed (`shouldPostponeRelaunchForUpdate`) until the same
admission check and chat pause as the developer "Relaunch to update" button
(`AppUpdateWatch.relaunchForUpdate`) completes; a declined or refused guard
leaves the relaunch postponed. Packaging also refuses a shallow clone when the
build number would come from `git rev-list --count`.

Developer builds embed `Sparkle.framework` (about 2.9 MB, 85 files, universal)
under `Contents/Frameworks` because the binary links it dynamically; there is no
way to skip it without a launch crash. It is re-signed by build.sh's existing
`codesign --force --deep --timestamp=none` step.

Not automated, and not yet true:

- CLI lookup. The app finds the CLI in its own bundle first
  (`Contents/Helpers/commandem`, `CLIInstaller.bundledCLI` in `CLIInstall.swift`,
  staged by `scripts/package-app.sh`), then in `~/go/bin`, `/opt/homebrew/bin`,
  `/usr/local/bin` and `~/.local/bin`. A developer build has no bundled helper
  and uses the existing locations.
- The update channel is wired (Sparkle, appcast on GitHub Releases, public key
  in `release/sparkle-public-ed-key`, private key in the owner's Keychain) but
  a full release has not been exercised end to end from a public tag: no
  published appcast, notarized archive or signed-helper launch has been run
  through a real update. "Relaunch to update" for a developer build still
  reacts to a replaced bundle on disk only. The Sparkle relaunch guard is
  tested with fakes only.
- Version numbers: the zip name uses `CFBundleShortVersionString` from
  `menubar/Resources/Info.plist` (currently 0.1.0) unless `--version` is given,
  plus `-b<build>` (see Updates).
- A hardened-runtime build has not been run through the app's features
  (dictation, Terminal automation, nested git/agents) on a clean Mac.
- Distribution (upload, a download page, a Gatekeeper check on a second Mac)
  is not part of this script.

## CLI conventions

The ~80-verb surface stays predictable because these rules hold; a new
verb should follow them (a CLI/UX review confirmed the surface is internally
consistent -- keep it that way). Recorded so the next author doesn't flip a
coin on a choice the surface already made:

- **Dry-run-first has two verbs, by irreversibility:** `--apply` = "write
  files" (brief, doctor, health); `--execute` = "spend LLM tokens"
  (brief-me, auto-triage, review, eval, eval-codebase). Both default to
  dry-run. *Dispatch-shaped* verbs (run, pull, sync) instead act on
  invocation with an opt-in `--dry-run` -- typing them IS the intent
  (`pull` mirrors `git pull`). Audit-shaped verbs are dry-run-first.
- **Project scoping is always a positional `<pattern>`** (exact -> unique
  prefix -> unique substring, case-insensitive, via the shared
  `resolveProject`). Never `--project`.
- **`--json` is always `--json`** (never `--format`), emits a top-level
  OBJECT with the payload under a named key (never a bare array, so a
  `schema_version`/metadata field stays additive), and on error prints a
  `commandem:` stderr line + non-zero exit with clean stdout. Existing
  `--json` shapes are FROZEN for back-compat (the menubar + user scripts
  parse them); the object-not-array rule is for NEW verbs.
- **Shared flag vocabulary:** `--watch` = re-poll a loop (kubectl sense),
  `--follow` = tail a file (`tail -f` sense); `--interval` = polling
  cadence, `--period` = lookback window; `--clear` = remove this state;
  `--yes` = skip a y/N prompt; `-n` = count limit, `-i` = case-insensitive.
  `--force` overloads (skip failing checks on the agent verbs vs overwrite
  on init/new) exactly like git's, unambiguous within each verb.
- **Sub-actions:** positional subcommands (`tag add|rm`, `group ls|...`)
  ONLY for registry-noun management; everything else uses mode flags
  (`archive --list`, `focus --status`). Don't add a third idiom.
- **Promptless destructive verbs are deliberate:** `kill` (the emergency
  brake must never block), `approve --all` (approve IS the confirmation
  step; `queue` is the review), `remove` (drops only the registry entry,
  re-addable). A new destructive verb prompts (`scan`-style y/N for
  bulk-reversible, literal-"yes" for irreversible like `backup --restore`)
  unless it fits one of those buckets.
- **Headless agent verbs default `--mode plan`** (no human in the loop);
  interactive `chat` defaults `--mode default`.
- Confusable names cross-reference in their `-h` (brief vs brief-me;
  doctor vs health vs monitor; run vs runner). `commandem -h` is grouped by
  category; `rm`->remove and `ls`->projects are aliases.

## Code style

- Go 1.25+ (the `go.mod` toolchain line is the source of truth), stdlib first (`flag`, `encoding/json`, `os/exec`, `errgroup` from `x/sync` when fan-out lands). Add a dep only when stdlib genuinely doesn't fit; cobra is the obvious candidate once subcommand count outgrows `flag`'s ergonomics.
- Errors flow up via `return ..., fmt.Errorf("context: %w", err)`; the CLI translates them to friendly stderr + exit code at the boundary.
- No em-dashes in user-facing strings; periods or "(detail)" instead.
- `gofmt -w` and `go vet ./...` run automatically via the pre-commit hook (see "Commit conventions" below). If you skip the hook, run them manually before committing.

## Commit conventions

Commandem and beacon both follow [Conventional Commits 1.0](https://www.conventionalcommits.org/en/v1.0.0/) on a trunk-based workflow. Conventions are deliberately shared across the two repos so commit history reads consistently.

**Format:** `<type>(<scope>): <subject>`. Subject in imperative mood, ≤ 72 chars.

**Types:** `feat`, `fix`, `perf`, `refactor`, `chore`, `docs`, `test`, `style`. Append `!` for breaking changes (`refactor!: rename foo to bar`) and include a `BREAKING CHANGE:` footer paragraph.

**Scopes** (shared vocabulary across commandem and beacon):

| scope    | use for |
|----------|---------|
| `cli`    | subcommand surface, flag handling, dispatch logic |
| `lang`   | language migration, toolchain, interpreter version |
| `admin`  | admin checks, ops scripts |
| `ui`     | visual presentation (output formatting, glyphs, color) |
| `ux`     | interaction flow, command surface ergonomics |
| `install`| install path, distribution, packaging |
| `claude` | Claude Code integration, CLAUDE.md, claude session handling |

Omit the scope for cross-cutting commits (`docs: add `ROADMAP` (internal, not in this repo), `chore: bump version`).

**Body:** wrap paragraphs at ~72 chars. Explain *why*, not *what* — the diff shows what.

**Footers:** `BREAKING CHANGE: <description>`, `Refs: <link>`. Do **not** add `Co-Authored-By: Claude...` trailers — commandem and beacon are single-author projects; AI-assistance is implicit in the workflow and doesn't go in the Git author field.

**Trunk-based workflow:**

- All work commits direct to `main`. Feature branches only for genuinely speculative spikes that may not land.
- No force-push to `main`. History is append-only once pushed.
- No `--no-verify` to skip pre-commit hooks. If a hook fails, fix the issue and create a new commit.
- Small, atomic commits per module/feature beat mega-commits — split when in doubt.

**Pre-commit enforcement:** run `pre-commit install` once after cloning. Hooks per repo (defined in `.pre-commit-config.yaml`):

- polaris: `gofmt` + `go vet` + the secret-scan gate (`commandem redact --check`) at commit; `go test ./...` at the pre-push stage
- beacon: `ruff --fix` + `ruff-format`

**Swift tests: focused at commit, full suite at the merge batch (owner
decision 2026-10-15).** `swift-test-menubar` used to run the FULL menubar
`swift test` (~3,300 tests, 10-20 min under load) on every commit touching
`menubar/*.swift` -- far past a commit-hook budget, and exactly the kind of
cost the stash-race note above already moved `go test ./...` off of. It now
runs `scripts/git-hooks/swift-test-focused.sh`, which always does a full
`swift build --build-tests` (a compile check -- catches a cross-module break
even when no test exercises the broken path). Workbench commits stop after
this build by default; COMMANDEM_COMMIT_TESTS=1 opts into focused tests, and
primary commits also continue with FOCUSED `swift test --filter` over: every changed test file's own XCTestCase classes; the test
classes whose file name starts with a changed source file's "stem" (its base
type name with one trailing generic suffix word -- View, Pane, Row, ... --
stripped, e.g. `RoadmapView.swift` -> stem `Roadmap` -> every `Roadmap*Tests`
class); and a small always-run smoke set (`WireVocabTests`,
`StreamArgumentsTests`, `RenderStormGuardTests` -- the wire-vocabulary
contract, the stream decode contract, and the hot-read render-discipline
regression gate -- plus, since 2026-10-21, `AgentCopyGuardTests` and
`ResetCompletenessTests`, two REPO-WIDE scanners that any file can break
regardless of its own stem/test coverage: no hardcoded selected-agent copy
anywhere under Sources/, and every live @AppStorage key classified for
Settings reset. A full `make swift-test-full` run on main found 15 real
findings across both that had shipped through several commits' focused,
stem-matched runs -- neither scanner's own file had changed, and no touched
file's stem matched either class, so the old 3-class set never caught them.
25 methods total, ~16s added by the two new classes' real-file/key scan.
An empty selection never means zero tests: the smoke set runs alone and the
hook says so explicitly. `COMMANDEM_FULL_SWIFT_TEST=1` is the named escape
hatch back to the complete native batch at commit time. Complete qualification
lives at the MERGE BATCH: run `make swift-test-batch-vm` once before landing,
not on every commit. Since the 2026-11-30 owner decision the full suite runs in
the Tart VM only: `make swift-test-batch` refuses on the host unless
`COMMANDEM_IN_VM=1` or the owner's `COMMANDEM_ALLOW_HOST_SWIFT_BATCH=1` is set
(docs/testing.md). Inside the VM it runs ordinary `swift-test-full` and mandatory `snapshot-test`
sequentially, retains both outcomes and fails on either. Ordinary full excludes
only the exact SnapshotTests class; similarly named/helper tests remain. The
existing `swift-full` tested-tree memo is recorded only after BOTH cohorts pass.
`menubar-test` stays a complete-batch alias for existing callers.

**Server-side CI (`.github/workflows/ci.yml`).** GitHub Actions runs the
SAME gates the local hooks run, on `macos-latest` -- `go build`, `go vet`,
`gofmt -l` (fails if any file is unformatted) and the tests through
`scripts/git-hooks/go-test-capped.sh` (private HOME, as `make test`) -- plus an
`ubuntu-latest` job that only builds and runs `GOOS=linux go vet ./...`, and `govulncheck ./...`
and a conservative `golangci-lint` (config in `.golangci.yml`, a curated
low-noise set that passes on the current tree).

**Trigger posture: PR + manual only, NOT per-push to main (owner decision
2026-09-05, "make CI more local for now").** On a solo, trunk-based repo that
pushes to `main` many times a day, a per-push run emailed a failure on every
commit. That is pure noise. (The suite exercises macOS-only behavior such as
the sandbox-exec run capture, so the test job runs on macOS; many tests fail
on Linux by design, so Linux only builds and vets.) So `on:` is `pull_request` + `workflow_dispatch`
only. The **local** pre-commit (gofmt/vet + secret scan) and pre-push
(`go test ./...`) hooks are the enforcement for main; server CI stays the
trust gate for EXTERNAL PRs, where it still runs automatically, plus a manual
"Run workflow" button. The pre-push stage also runs `windows-cross-check`
(`scripts/git-hooks/windows-cross-check.sh`, added 2026-12-02): `go build` and
`go vet ./...` for windows/amd64 and windows/arm64 through the build slot
(label `cross-check`) at the shared package cap, about 35 s on a warm cache. It
skips itself when `pre-push` finds no `.go`, `go.mod` or `go.sum` in the pushed
range (it exports `COMMANDEM_PUSH_GO_CHANGED=0`; unknown runs it), or with
`COMMANDEM_SKIP_CROSS_CHECK=1`. A failure names the GOOS/GOARCH, the tool and
the file:line errors. **`make ci-local` runs the ENTIRE server gate locally**
(build + fmt/vet + tests + `make cross-check` (windows and linux
cross-builds, added 2026-11-24) + govulncheck + golangci-lint, same pinned version +
config) -- added 2026-09-12 when the account hit 90% of its monthly Actions
minutes and CI was paused fleet-wide (Pathem's per-push macOS runs billed at
10x and were ~70% of the burn; its push trigger is dropped to this repo's
PR+manual posture, and the small repos' CI workflows are `gh workflow
disable`d). Its first run immediately caught 5 called stdlib vulns fixed by
the go1.26.6 toolchain bump -- run it before a release tag. Re-add the `push:` trigger at OSS launch (when a green
main badge is worth the noise) AND after the macOS-only tests are made to
skip cleanly on Linux (`testing.Short()` / build tags) so a re-enabled main
run is green, not red.

**Parallel sessions (a known, benign commit failure):** the pre-commit
framework stashes unstaged changes, runs the hooks, then diffs the tree;
that post-run diff is HOW it detects a formatter's fixes, so there is no
config-level way to turn it off without weakening the checks. If a
PARALLEL claude/editor session writes files while the hooks run, the
diff blames the hook ("files were modified by this hook" / a stash
-restore warning) and the commit fails even though every check passed
against the staged content. An immediate `git commit` retry is safe and
expected -- the staged bytes were already tested; only the mid-run
writes tripped the detector. Do not reach for `--no-verify`.

**Parallel agents commit from a WORKBENCH, and the primary checkout now
ENFORCES it (2026-09-16).** The stash race above has a worse sibling: pre-commit
stashes UNSTAGED tracked edits but leaves UNTRACKED new files in place, so the
build check tests a tree holding one agent's new file without the edits it
depends on -- and every committer's `swift test` fails on someone else's
half-finished work. That rejected three commits in one evening, with
`commandem workbench` already documented as the answer and unused. Instruction
did not hold, so the gate does: `scripts/git-hooks/workbench-gate.sh` (the
first pre-commit hook) REFUSES a commit from the primary checkout while
untracked source files sit beside it, names them, and prints the workbench
commands. A linked worktree is exempt (its stray files are its own agent's),
a clean primary commits as before, and `COMMANDEM_ALLOW_PRIMARY_COMMIT=1` is
the named escape hatch. With two or more agents on this repo: `commandem
workbench new <agent> Commandem` once, commit there, `land` per logical unit.

**Git stashes are shared across worktrees (observed 2026-10-05).** Give an
owned stash a unique note and restore its exact commit ID, rather than using
bare `git stash pop` or assuming `stash@{0}` still names it. Concurrent pushes
can change the top entry between a stash and a rebase: that race applied a UI
lane's pending changes into a documentation workbench. Both originals were
preserved and only byte-verified duplicate files were removed. Inspect the
owned paths after restoring, and never drop another lane's stash.

**Post-commit auto-install:** run `make hooks` once after cloning
(commandem only). It installs `scripts/git-hooks/post-commit`, which
rebuilds + installs the artifact a commit changed so the running app
never executes stale logic: a Go change (`cmd/`/`internal/`/`go.mod`)
triggers `make install-native` (the menubar execs `~/go/bin/commandem`,
which a bare commit does NOT refresh); a `menubar/` change triggers a
background `./menubar/build.sh release install`. `make install-native`
builds only `go env GOARCH` -- this Mac's own arch -- instead of plain
`make install`'s universal arm64+amd64 build, since a committer's
machine only ever runs its own slice locally (measured ~7-19s saved per
commit, 2026-10-20); `make install` itself stays universal and is what
distribution / `make verify-install` still use. This closes the gap
where a "fixed + committed" change silently kept running the old binary
in the app. Workbench (`agent/*`) commits do NOT install (2026-10-13: an uncleared
workbench candidate reached the owner's app that way) but DO still capture a
cross-project memory lesson (free, deterministic; only the install is
skipped) -- deduped by `git patch-id` rather than SHA, because `land`'s
rebase gives the same patch a new SHA when it reaches main, and SHA-keyed
dedup would record it twice. `make hooks` also installs a `post-merge`
hook, so `commandem workbench land`'s ff-merge into main in the primary
checkout installs (and captures memory for) the WHOLE landed range
(`COMMANDEM_HOOK_RANGE=ORIG_HEAD..HEAD`), not just its own HEAD. Install
only from main HEAD: `make install`/`make install-native`/`./menubar/build.sh
... install` all refuse to run from a linked worktree
(`COMMANDEM_INSTALL_FROM_WORKTREE=1` is the logged override) so a workbench's
stray install can no longer silently revert work already on main. A plain `git pull` on main (merge)
triggers post-merge and installs; `git pull --rebase` does not (no merge
happens). `commandem workbench land` relays the merge's own output
(including the installer's) to its own stdout, so a failed install is
visible in `land`'s output, not only an easy-to-miss macOS notification.
**Causal note:** git redirects a hook's OWN stdout to the invoking
process's STDERR (confirmed empirically: a trivial post-commit's `echo`
landed in `git commit 2>file`, not `git commit >file`) -- so capturing
just `git merge`'s stdout (what every other git-plumbing call site in
`internal/workbench/git.go` wants) silently drops every hook line while
still looking like it worked, because the merge's own porcelain text
("Fast-forward"/"Updating...") IS on stdout. `Land`'s merge step uses
`exec.Cmd.CombinedOutput()` specifically because of this.
`COMMANDEM_HOOK_DRYRUN=1` prints what it would build; it skips mid-rebase/
merge. `scripts/git-hooks/native-hold.sh` (`make native-hold HOLDER=x` /
`make native-release`) pauses the menubar/Swift build worker for a board-
declared native gate (e.g. a full Swift test run) that an unrelated
commit's auto-install could otherwise race mid-gate; held, a request is
still durably queued, never silently dropped, and never auto-releases. The
pre-commit framework manages only the pre-commit hook, so the two never
collide.

**Long-lived Go verbs self-exit on binary replacement (roadmap Mission
m-95821360, `internal/binwatch` + `cmd/commandem/binarywatch.go`).** The
post-commit install above refreshes `~/go/bin/commandem` on disk, but a
process that was ALREADY RUNNING from that path (the menubar's `commandem
stream` child, the launchd-installed `commandem daemon`/`commandem notify`/
`commandem slack --watch`, a long-running `commandem web`/`commandem node`)
keeps executing the OLD code until something restarts it -- found
2026-10-20 when both `daemon` and `web --allow-dispatch` were caught serving
six days of stale code after repeated installs. Each of those verbs now
polls its own `os.Executable()` path (`binwatch.Watcher`, an `os.SameFile`
identity check, never holding an fd, so it sees through an atomic
rename-into-place the same way AppUpdateWatch above sees through
build.sh's bundle swap) and exits cleanly the moment it detects a
replacement, naming the reason on stderr; the matching launchd
job's `KeepAlive=true` (or, for `commandem node`, the operator's own
systemd/Docker supervision) brings the new binary up with no gap a human
has to notice. `web`/`node`/`daemon --web` grant the shutdown an extended
grace window (`webBinarySwapShutdownGrace`, 150s) instead of the plain
3s signal-triggered one, so an in-flight `/api/chat` NDJSON turn is not
cut off by this self-maintenance exit the way a Ctrl-C would be allowed
to. `commandem runner` is DELIBERATELY excluded: its launchd job is
`KeepAlive=false` by design (see "How the agent runtime works") so that
`commandem kill` is never silently undone by a respawn, and self-exiting
here would quietly stop an unattended run rather than just move it onto
new code. `COMMANDEM_NO_BINARY_WATCH=1` opts every wired verb out at once
(stream's own earlier `COMMANDEM_STREAM_NO_BINARY_WATCH` still works too,
back-compat); `COMMANDEM_BINARY_WATCH_INTERVAL` overrides the re-stat
cadence (stream's `COMMANDEM_STREAM_BINARY_WATCH_INTERVAL` likewise).

**Inventory follow-up (Mission m-95821360, 2026-10-21): every launchd-
installable job classified by its `internal/launchd` spec, not by guess.**
The original task's honest scope note called `vulns --install` "the same
exposure" without checking its actual spec shape; it isn't. The dividing
line is `agentSpec.KeepAlive` vs `StartInterval` in `internal/launchd/
launchd.go`: a `KeepAlive=true` job is a supervised long-lived LOOP that
keeps running the binary it was started with until something kills it
(the real exposure); a `StartInterval>0` job is a one-shot process that
EXITS after each run and gets re-spawned fresh by launchd/systemd every
interval -- it execs the CURRENT on-disk binary on its very next
scheduled run with no watchdog needed, the same way a cron job always
picks up today's script. Full inventory of every verb that calls into
`internal/launchd`:

- `daemon`, `notify`, and `slack --watch` (reuses `notify`'s loop) --
  `KeepAlive=true`. Already wired (this section).
- `triggers --install` (`launchd.AutomationsInstall`/`automationsSpec`) --
  `KeepAlive=true`, the SAME long-lived-loop shape, missed by the original
  task's scope (daemon/web/node/notify only) and left as a named follow-up.
  Now wired: `runTriggerWatcher` (`cmd/commandem/triggers.go`) calls
  `startBinaryWatch` right after its `signal.NotifyContext` setup, identical
  to `notify`'s pattern. `TestTriggersExitsOnBinarySwap` /
  `TestTriggersBinaryWatchOptOut` (`test/e2e/triggers_binary_watch_test.go`)
  prove it the same way `TestNotifyExitsOnBinarySwap` does.
- `vulns --install`, `links --install`, `claude-check --install`,
  `clis --install`, `roadmap --poll-install` -- all `KeepAlive=false` with
  `StartInterval>0` (one-shot-per-interval). NOT wired, and correctly so:
  each invocation is a fresh process exec'd by launchd/systemd, so it
  already runs on the current binary every time with no watchdog possible
  or needed (there is no long-lived process to notice a swap mid-run).
  The original note calling `vulns --install` the "same exposure" as
  `triggers` was imprecise; this correction is the record.
- `runner --install` (`launchd.RunnerInstall`/`runnerSpec`) --
  `KeepAlive=false`, no `StartInterval` (RunAtLoad-only). Deliberately
  EXCLUDED, unchanged from the original rationale above: self-exiting would
  quietly stop an unattended run rather than move it onto new code, a worse
  outcome than the stale-binary problem this exists to fix.

**Push-audit detector (2026-10-20, `internal/pushaudit`).** The pre-push
hook's audit line (see "PUSH AUDIT" in scripts/git-hooks/pre-push) now also
records the exact refs it pushed (`refs=<local_sha>:<remote_ref>` pairs;
stdin is read once into a variable so both that line and the existing
roadmap-binding loop below it consume the same saved copy). `commandem
doctor`'s non-failing `push_audit` signal (`--json`, like the idle-workbench
row) cross-checks that log against `git reflog show origin/main`: an
advance not tagged "update by push" and not covered by any recorded push
(an exact match, or a later push whose tip has it as an ancestor) is
flagged as not pushed from this machine. A reflog entry older than the
audit log's first line predates the instrument and is counted as ignored,
never silently treated as clean; a project with no audit log at all is
simply absent from `push_audit`, which is its own disclosed "not watched
yet" state, not a false "clean".



**Merge-batch reruns: failures only, then ONE full pass on the final tree
(2026-11-12).** After a failed full run a batch may rerun only what failed:
`make swift-test-rerun-failed LOG=<previous full-run log>`
(`scripts/swift-rerun-failed.sh`, failed XCTest classes only) and a failing Go
package with `go test <pkg>`. That is triage, not the gate: the batch must
finish with ONE complete pass (`make swift-test-batch`, and the full Go suite) on
the final tree, with nothing changed after it. A green rerun of the failed
classes says nothing about the classes it skipped. A full Go pass is recorded
by tree hash (`make test-go-recorded`, `scripts/git-hooks/tested-tree.sh`) and
`pre-push` then skips its Go tests only for that exact, clean tree
(`COMMANDEM_FORCE_TESTS=1` forces the run; any doubt runs the tests). Hook
durations go to `<git common dir>/commandem-hook/hook-timing.log`. Reading a
full Swift log: XCTest's "N failures (0 unexpected)" counts thrown exceptions
only, so "0 unexpected" does NOT mean the failures are expected; exit 2 means
at least one assertion failed (batch13: two real assertion failures in
CursorImportReviewTests, not a harness fault).

**Workbench commits are compile-only (owner decision 2026-11-12).** In a
linked worktree (`git rev-parse --git-dir` differs from `--git-common-dir`)
the hook runs only `swift build --build-tests` (through the build slot) and
prints one line saying tests were skipped because this is a workbench; the
primary checkout still runs the focused tests. The merge batch runs the
preflight of the touched test classes and one clean full pass on the final
tree. `COMMANDEM_COMMIT_TESTS=1` forces the focused tests in a workbench;
`COMMANDEM_FULL_SWIFT_TEST=1` forces the complete mandatory batch. The hook prints
`swift-test-focused: mode=compile-only|focused|full` on every run.

### Update-path test (local, before anything is published)

On the host `make update-path-test` refuses (it launches the throwaway app; owner override
`COMMANDEM_ALLOW_HOST_APP_LAUNCH=1`). Run `make update-path-test-vm` instead: same positive and
negative check in the Tart VM, with the good feed signed by a throwaway key (no keychain in the
guest). The description below is what the check does.

`make update-path-test` (`scripts/update-path-test.sh`; `UPDATE_PATH_ARGS="--app PATH"`
to point at a built app, default `menubar/.build/Commandem.app`) proves the
chain with no network beyond 127.0.0.1: it packages the app twice (ad hoc,
build numbers 1000001 and 1000002, the committed public key), runs
`scripts/make-appcast.sh` for B (signed by the Keychain `commandem` key; a
Keychain dialog may appear), serves it on a random loopback port, installs A in
a work directory, and lets it auto-update (Sparkle downloads, verifies the
EdDSA signature, installs when A quits). PASS means the installed build number
became 1000002. The negative control re-signs the same archive with a
throwaway key FILE (never the Keychain) and edits only the appcast signature;
PASS means the build stayed at 1000001 after the archive was fetched.

- Isolation: test bundle id `com.scarcrux.commandem.updatetest` (its own
  defaults domain, deleted at exit), private `HOME` and `COMMANDEM_SUPPORT_DIR`,
  never `/Applications`, never the owner's running app. Sparkle relaunches B
  through LaunchServices (no private env), so the script kills it at once.
- Feed: the app accepts only an https `SUFeedURL` in Info.plist and a
  self-signed https cert cannot be trusted without editing the login
  keychain's trust settings. The plist keeps an https placeholder; the test
  domain's `SUFeedURL` default (which Sparkle prefers) points at
  `http://127.0.0.1:PORT` (ATS exempts IP literals). Not covered: https
  transport, the real host, notarization/Gatekeeper on the downloaded archive,
  and clicking the menu item (the test uses automatic mode, which is the same
  updater and verification path).
- Evidence 2026-11-18: positive PASS (1000001 to 1000002), negative PASS with
  the bad archive downloaded and not installed.
