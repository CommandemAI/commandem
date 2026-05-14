# polaris

Personal command center for coordinating coding work across multiple projects.

Receives status from your tools (git, gh, beacon job state, claude sessions) and dispatches work back (open project in claude, in VS Code, in terminal). Single CLI surface so you stop juggling five VS Code windows to keep track of what's going on where.

## Why

When you have N projects in flight, the question "what needs my attention right now?" lives in N different places: `git status` per repo, `gh pr list` per repo, beacon's menubar icons, your editor windows, your terminal scrollback. Polaris puts that picture in one CLI so you can answer the question in one place — and then dispatch a claude session, an editor, or a terminal into whichever project needs work.

## Design principles

- **Local first.** State lives in `~/Library/Application Support/polaris/` (JSONL / SQLite). No service accounts required to use it.
- **Optional sync, not core sync.** Notion / Linear / etc. are optional one-way targets, not the system of record.
- **Composes with existing tools.** `git`, `gh`, `claude`, `code`, beacon — polaris is a coordinator, not a replacement.

## Status

Pre-alpha scaffolding. The package installs and the `polaris` shim resolves; subcommands are stubs.

## Install

Polaris is a Go binary. Single-file install; no interpreter, no venv.

```bash
# One-time
go install github.com/example-org/private-repo/cmd/polaris@latest

# Or for local development
cd ~/Documents/Shared/polaris
go install ./cmd/polaris
# `polaris` is on $PATH if $GOBIN (typically ~/go/bin) is in your PATH.
```
