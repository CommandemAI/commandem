# Nightly Swift batch on main, with a red result in the attention view

Status: PROPOSAL. Nothing in this note is built.

## Why

Main went red with 23 failing Swift tests that nobody saw for days. The full
native batch (`make swift-test-batch`: the ordinary cohort and the snapshot
cohort) is run only once per merge batch, by whoever lands (docs/dev-workflow.md),
and the commit hook runs a focused subset. Lanes that land small units each pass
their focused tests and still break each other's guard and vocabulary tests. The
cost was found out by accident when one branch was compared to clean main.

Goal: a green or red verdict for the whole Swift suite on main at least once a
day, shown where the owner already looks (the attention view), with no new
service and no change to how lanes land.

## What already exists (reused)

- `commandem daemon` (launchd agent, `daemon --install`) runs the periodic
  scheduler (internal/checks). A project in Mode A has a `check_command` that
  prints a JSON array `[{"name","ok","msg"}]` and exits 0 only if every entry is
  ok. Results land in the check store and `rules.Bucket` puts a project with
  failing checks into **attention**; `daemon --notify`, ack and snooze already
  work for it.
- `scripts/native-qualification/with-awake-display.py` wakes the display and
  holds it, which the snapshot cohort needs; it changes no persistent setting.
- `swiftlock.sh` serializes native builds machine-wide, so a nightly run waits
  behind lane builds instead of competing with them.

## Constraints found (why the obvious routes fail)

1. The scheduler kills a check after `DefaultCheckTimeout` (5 minutes). There is
   no per-project override (the comment mentions a `check_timeout` but no config
   field exists). The batch takes about 15 minutes for the ordinary cohort plus
   the snapshot cohort plus the build.
2. The repository's own `check_command` (`go build ./... && go vet ./...`) is
   also what `op integrate` runs as the full suite. Folding the Swift verdict into
   it would make integrate refuse every landing while main is red, including the
   landing that fixes main.
3. The snapshot cohort needs a real, awake display.
4. Primary-checkout rule: nothing here may edit files in the primary checkout.

## Proposal (cheapest, no Go change)

Split "run it" from "show it".

### 1. The runner: `scripts/nightly-swift-batch.sh`

- Runs from launchd (`StartCalendarInterval`, one fixed local time, chosen by the
  owner; a missed run fires at wake) in a dedicated detached worktree at
  `origin/main` (fetch, `git switch --detach`), never in the primary checkout.
  Exits at once with "unchanged" when main's HEAD equals the last recorded green
  run.
- Takes the Swift lock (`swiftlock.sh`), then runs `make swift-test-batch` with a
  private HOME, `COMMANDEM_HOME`, `COMMANDEM_SUPPORT_DIR`, `CLAUDE_CONFIG_DIR`
  unset, and the `with-awake-display.py` wrapper the Makefile already applies.
- Parses the log into one small JSON file,
  `<support>/nightly/swift-batch.json` (0600, `store.WriteAtomic`, schema 1,
  additive): `ts`, `main_sha`, `full_exit`, `snapshot_exit`, `tests`, `skipped`,
  `failures`, `failing[]` (class.method only, no message text), `duration_s`,
  `flaky[]`.
- Flake handling: when the first pass fails, re-run only the failing classes once.
  Methods that then pass are recorded under `flaky` and do not make the result
  red; methods that still fail are red. This keeps one order-dependent test from
  paging the owner, and still names it.
- Writes only test identifiers and counts. No transcript, prompt or path content.

### 2. The display: a tiny registered project, `Commandem-main-health`

- A manifest-only directory (`deploy/main-health/commandem.toml`) registered with
  `commandem add`, Mode A, `check_interval_minutes = 60`, `check_command =
  scripts/nightly-swift-batch-status.sh`.
- The status script is a fast reader (well under the 5 minute timeout). It prints
  two checks and never runs a test:
  - `swift-test-batch`: ok when the last result is green or flaky-only; otherwise
    `msg` = "3 failing on main@abc1234 (2026-11-24 03:12): ChatXTests.testY, ...".
  - `swift-test-batch-fresh`: ok when the last result is under 36 hours old; a
    dead launchd job or an unwritten file shows up as a failing check, not as
    silence.
- Result: a red main appears as a failing-check row for that project in the
  attention view, notifies through the existing watcher, and can be acked or
  snoozed like any failing check.

Why a separate project: it keeps the integrate gate independent (constraint 2),
needs no per-project timeout (constraint 1), and a stale or missing result is
itself visible.

### Cost

About half a day: two scripts, one plist, one manifest directory, a short section
in docs/dev-workflow.md. No Go, no Swift, no new verb.

## Tests (red first when built)

- Parser tests over recorded batch logs: green, red, flaky-only, truncated log,
  build failure (no test lines at all must be red, never "0 failures").
- Status-script tests: fresh green, stale, red, missing file, schema newer than
  known (reads as unknown, never as green).
- An e2e case: register the health project in a private HOME, write a red result
  file, and see `commandem status` put it in attention; flip to green and see it
  leave. The red case must be seen failing before the reader exists.

## Options not recommended

- Add a per-project `check_timeout_minutes` and run the batch inside the
  scheduler: a Go change, holds a daemon slot for half an hour, and runs outside
  the Swift lock and the display wrapper.
- Hosted CI on a GitHub macOS runner: costs money, cannot be trusted for the
  snapshot renderer, and orchestration and tool execution stay on hardware the
  owner controls.
- A reminder (`commandem reminders`): one-shot, not state; it would not clear when
  main turns green.

## Optional extras

- Run `swift test --parallel` once a week as an order-dependence probe: it runs
  test classes in separate processes, so tests that leak process-global state
  (the Bridge clock override found in ReviewDocTests) fail there first.
- Trigger the same runner after a land that touched `menubar/`, so the window
  between a bad land and the verdict shrinks from a day to one batch.

## Open choices for the owner

1. The run time, and whether waking the display at that time is acceptable (the
   alternative is an ordinary-cohort-only nightly and the snapshot cohort at a
   time the Mac is in use).
2. Whether a flaky-only result should show as a quiet note or stay invisible.
