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
commandem scan             # register them; each project's check command is auto-detected
commandem status           # what needs you right now, across every project
```

Or register one repo: `commandem add <path>` (the repo needs a `commandem.toml`).
Every later command takes the project as a positional pattern, for example
`commandem status my-project`.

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
commandem enqueue my-project "add a test for the retry path" --verify "go test ./..."
commandem queue                      # staged, in-flight and finished runs
commandem runner                     # drains the queue; plan-only unless you opt in
```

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

In the app, the Review area lists finished work with what checked it. A run
with no check reads unverified, and a check that failed reads failed. The run's
branch is the thing to review and merge. Commandem does not push anything.

## Next

- `commandem --help` and `docs/cli-reference.md` list every verb.
- `docs/known-limitations.md` is the honest list of what does not work yet,
  including the sandbox and run-capture gaps.
