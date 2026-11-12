# Dev workflow: running Commandem while developing it

Two things happen at once in this repo: you **run** Commandem (the menubar app as
your command center) and you **develop** it (commits that rebuild it). This doc
is the contract for how those coexist — what hot-swaps under a running app, what
forces a relaunch, and what survives either.

## What a change forces

| Change | Rebuild (post-commit hook does this) | App relaunch? |
|---|---|---|
| **Go / CLI** (`cmd/`, `internal/`, `go.mod`) | `make install` → universal `~/go/bin/polaris` | **No.** The menubar execs `~/go/bin/polaris` fresh on every action, so the next action runs the new code. |
| **Swift / menubar** (`menubar/`) | `./menubar/build.sh release install` → new `Polaris.app` | **Yes.** SwiftUI has no hot-reload; quit + reopen to pick up the new bundle. |

The [`post-commit` hook](../scripts/git-hooks/post-commit) (installed once via
`make hooks`) rebuilds whichever artifact a commit changed, so the running app
never executes stale logic. `POLARIS_HOOK_DRYRUN=1` prints what it would build.

**Practical consequence:** the vast majority of work here is Go/CLI, which needs
**no restart** — keep the app open and it picks up new logic live. Only a
`menubar/` change needs a relaunch, so batch those and relaunch on your schedule.

## Do ongoing tasks survive rebuilds and restarts?

**Durable state — always.** Everything Commandem tracks is on disk with atomic
writes, schema versioning, and corruption quarantine: `agents.json` (the run
ledger), the queue, receipts, memory, roadmap, ack/snooze, monitor/health/links
state. Agent phase transitions commit to disk *before* claude spawns, and a
reconciler marks dead-pid runs failed. So the **record** of what's happening is
never lost across a rebuild or a restart.

**Running processes — depends on how they were launched:**

- **A Go rebuild never kills a running process.** Replacing `~/go/bin/polaris`
  leaves already-running `polaris`/`claude` processes on the old inode; they run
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

## Keep Spotlight out of build folders

Workbenches and build output churn many thousands of files, and macOS
re-indexes each change. Put an empty `.metadata_never_index` file in the
workbench parent folder and other heavy folders so Spotlight skips them. The
list of folders, the full switch-off, and what Commandem loses with indexing
off are in `docs/known-limitations.md`, "Spotlight and Finder indexing can
slow builds and the app".

## The recommended loop

1. **Keep the app running.** Do Go/CLI work freely — it hot-swaps underneath.
2. **Batch `menubar/` changes** and relaunch when it suits you; nothing durable
   is lost by the relaunch.
3. **Run long agent work with `--detach`** (or the launchd runner) so it never
   depends on the app's lifecycle. Watch it with `commandem queue --watch`.
4. **`commandem kill` is the only brake** — nothing auto-resurrects a killed run.
