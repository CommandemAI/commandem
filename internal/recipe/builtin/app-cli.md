+++
title   = "Command-Line Tool"
tags  = ["cli", "tool"]
stack = "go"
level = "intermediate"
+++
<!-- Starter: a command-line tool (fast, scriptable, predictable). -->
Build a production-quality CLI TOOL for **{{project}}** (`{{cwd}}`).

The brief from the user (what it does, primary workflows): {{input}}

## Opinions that apply to this project type
- Go, stdlib-first: flag/os/exec until the verb count genuinely outgrows
  them (cobra at ~6+ subcommands, not before). Single static binary,
  sub-10ms cold start.
- Scriptable by contract: --json on every read surface (a top-level OBJECT,
  never a bare array), clean stdout (diagnostics to stderr with a
  'toolname:' prefix), meaningful exit codes (0 ok, 1 failure, 2 usage).
- Dry-run-first for anything destructive; --yes to skip confirmation;
  never prompt when stdout is not a TTY.
- Helpful -h on every verb with one realistic example each.
- Golden tests for output formats; the help text is part of the contract.
- Respect NO_COLOR, pipe correctly, and never emit ANSI codes into a
  non-TTY.

## The Commandem quality bar (non-negotiable, set this up FIRST)

- Trunk-based git with Conventional Commits; small atomic commits as you go,
  never one mega-commit at the end.
- Pre-commit hooks from the start: formatter + linter + the test suite.
- A real test suite that runs locally with one command (document it in the
  README); "it compiles" is not a test.
- A `.gitignore` covering build output, env files, and editor litter BEFORE
  the first commit; never commit a secret or an API key (use env vars and
  ship a `.env.example`).
- A README with: what this is, how to run it, how to test it, how to deploy
  it -- written for a stranger.
- Output accessibility: respect NO_COLOR, never rely on color alone to
  convey meaning, and keep stdout parseable (a screen reader / a pipe both
  read it fine).
- Prefer the platform: stdlib-first, a single static binary, no dependency
  unless it earns its keep. Every dependency is a liability.
- Performance is the budget here (this is a CLI, not a web page -- no
  Lighthouse): sub-10ms cold start, stream large output instead of buffering
  it, and bounded memory on big inputs.
- If a `commandem.toml` exists, finish by making `commandem health` pass.
