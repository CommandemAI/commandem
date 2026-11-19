# First-run guide

About ten minutes, from a checkout to one queued job with a check and a receipt.
Commandem is not public yet: these steps build from a source checkout you have
been given access to. Everything runs on your Mac; nothing needs root.

## 1. Install

You need Go, git, and the agent CLI you plan to use (for example `claude`).

```bash
make install-native        # CLI for this Mac -> ~/go/bin/commandem
commandem doctor --deps    # checks claude / git / gh / go and their auth state
```

Make sure `~/go/bin` is on your `PATH`. To also build the macOS app, you need
the full Xcode toolchain:

```bash
./menubar/build.sh release install   # -> /Applications/Commandem.app
```

A build never restarts a running app. The app offers "Relaunch to update".
Linux and Windows builds exist, but they are not certified and run capture is
refused there (see the README's platform table).

## 2. Register your first project

```bash
commandem scan --dry-run   # preview which git repos under ~/Code it would add
commandem scan --yes       # register them without the y/N prompt
commandem status           # what needs you right now, across every project
```

`scan` looks in `~/Code` by default and fails if that folder does not exist.
Point it elsewhere with `--path <dir>` (it looks two levels deep; `--depth`
changes that). A scanned project's check command is auto-detected when the repo
has a recognizable one; the dry run says how many it found.

To register one repo instead, create its manifest, then add it:

```bash
commandem init <path>      # writes <path>/commandem.toml (all modes commented out)
commandem add <path>       # registers it, observe-only until you pick a mode
```

`add` refuses a repo with no `commandem.toml`, so run `init` first. Every later
command takes the project as a positional pattern, for example
`commandem status my-project`. With nothing running yet, `status` reports the
project as idle, and says gh data is unavailable if `gh` is not logged in.

## 3. First chat

Chat is the main way to work. Open the Commandem app, pick the project in the
sidebar, and use its chat tab. Choose the agent in the picker (Claude, Codex,
Gemini, Antigravity, or a local model). Nothing is queued: you watch the agent
and approve its tool calls as they come.

`commandem chat <project>` is the same session as a line-delimited JSON stream,
meant for scripts and the app, not for typing into.

## 4. First queued job with a check

A queued job runs later, under your rules. The check is the command that must
pass before the work counts as done. Without one, the receipt says
"unverified".

```bash
commandem enqueue my-project "add a test for the retry path" \
  --verify "go test ./..." --no-mission
commandem queue                      # staged, in-flight and finished runs
commandem runner                     # drains the queue; plan-only unless you opt in
```

`enqueue` asks for `--mission <id>` (to link the run to a roadmap Mission) or
`--no-mission`. Without either it warns and proceeds, and the run shows as "not
linked". Nothing runs until the runner does. `runner` keeps running until you
stop it, and it needs a signed-in agent CLI to produce a plan.

The runner writes a plan and waits for you. Read it, then run it:

```bash
commandem approve --run <run-id>    # id from `commandem queue`; or --all for every awaiting run
```

`runner --auto-execute` skips the approval step and is an explicit opt-in.

Choose the safety level on purpose. The tool deny list is best-effort: a wrapped
command can slip past it. The real boundary is `autopilot --sandbox` on macOS or
an engine's native sandbox. For one goal unattended, the recommended shape is:

```bash
commandem autopilot my-project "fix the flaky retry test" \
  --worktree --verify "go test ./..." --sandbox
```

`--worktree` keeps the edits off your working tree on a fresh branch. A check is
only as good as the check you wrote: if it also passes on the unchanged code,
a pass proves little. Review the branch diff before you merge it.

## 5. Where the evidence shows

```bash
commandem queue --receipts           # finished runs: cost, duration, reason, branch
commandem debrief <run-id>           # what was asked, how it ended, which check ran
commandem evidence <run-id>          # one run's receipt, diffstat and policy decisions as JSON
```

Before any run finishes, `queue --receipts` says "no run receipts yet". `debrief`
and `evidence` also work on a run that is still queued: the debrief reads
"unverified" and "evidence: incomplete", which is the honest state until a
check has run.

In the app, the Review area lists finished work with what checked it. A run
with no check reads unverified, and a check that failed reads failed. The run's
branch is the thing to review and merge. Commandem does not push anything.

## What this guide was checked against

Steps 1 (CLI half), 2, and the `enqueue`, `queue`, `debrief` and `evidence`
commands in steps 4 and 5 were run end to end in a scratch home with a sample
repo, and `test/e2e/first_run_guide_test.go` replays them on every e2e run.
These steps need a signed-in agent (and so a paid or real provider) and were
not run by that check: the app chat in step 3, `runner`, `approve`, `autopilot`,
and a receipt with a real check result.

## Next

- `commandem --help` and `docs/cli-reference.md` list every verb.
- `docs/known-limitations.md` is the honest list of what does not work yet,
  including the sandbox and run-capture gaps.
