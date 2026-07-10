# Polaris

**Mission control for running coding agents across many repos.**

You don't work in one repo. You've got eight — each with its own failing
checks, open PRs, half-finished Claude sessions, and now agents to run. Every
tool out there is single-repo: great *inside* a project, blind *across* them.
Polaris is the layer above: one surface that tells you what needs you across
every project, dispatches the right agent per project, and runs them
unattended — isolated, tested, and informed by what you learned in every other
repo.

<!-- TODO(launch): replace with docs/demo.gif (the 60s autopilot demo) -->
![Mission Control: plan a goal across the fleet, watch the conductor dispatch isolated worktree agents, review attention items, pending tool approvals, and agent branches awaiting merge](docs/img/mission-control.png)

> Not another coding agent. The command center that runs them — across all your
> projects at once.

## The 30-second version

```bash
polaris status                      # "what needs me right now?" across every repo
polaris open backend --agent codex  # route the best agent per project

# Run it unattended, safely: in a throwaway git worktree (never your working
# tree), refusing to accept "done" until tests pass, and seeded with how you
# fixed this in your other repos (seeding is on by default):
polaris autopilot api "fix the retry race" --worktree --verify "go test ./..."

polaris recall "flaky retry"        # how did I solve this before? (any repo)
```

Cross-project memory is also an **MCP tool**, so Claude Code in *any* repo can
ask Polaris "how did I fix this before?"

## Honest scope

Polaris is for people juggling **many** projects and agents at once — a
power-user command center, not a single-repo coding tool. Use Claude Code /
Cursor / aider for the actual coding; Polaris *orchestrates* them. The CLI runs
anywhere Go does; the native menubar app is macOS-only today. It's **v0.x** —
early but real, and the tool I use daily.

## Features

**Multi-project awareness.** Fan-out status across every registered project in parallel. Git state, CI checks, GitHub PRs, Claude sessions, running processes, and HTTP health probes. Attention-bucketed: "what needs me right now?" is one command.

**Claude Code integration.** Launch headless agent tasks (`polaris ask`), live bidirectional chat (`polaris chat`), session history, and an unattended runner that drains a cross-project task queue with safety guardrails (plan-only default, non-overridable tool denylist, quota-gated).

**Native macOS app.** SwiftUI menubar + window shell consuming the CLI's NDJSON stream. Sidebar with attention/active/idle buckets, per-project detail with a real interactive terminal (PTY, multiple sessions, persists across switches), files, diff, search, a full Claude chat, and agent tabs. No Electron, no web server.

**Themeable + accessible.** App-wide appearance (Light / Dark / Auto), accent color, and one-click theme presets. A dedicated Accessibility section with high-contrast presets and color-blind-safe (Okabe-Ito) palettes — including a toggle that remaps the green/red status colors so pass/fail stays distinguishable for red-green CVD.

**Chat that matches Claude.** The in-app chat is a thin proxy over the `claude` CLI with the conveniences you expect: image attach (drag/paste), `@`-file mentions, inline `/`-command autocomplete, interrupt, fork, edit-and-rewind, regenerate, markdown + code rendering, and Markdown export.

**MCP server.** `polaris mcp` exposes project status, search, health, and dispatch as tools over JSON-RPC 2.0 stdio, so AI agents (Claude Code, VS Code Copilot, custom pipelines) can query and act on your project portfolio.

**Dispatch, not just status.** Open any project in Claude, VS Code, or Terminal with one command. Run/stop project commands. Enqueue agent tasks. The CLI answers "what should I do next?" and then does it.

## What it looks like

| | |
|:-:|:-:|
| ![Overview: attention / active / idle counts, the projects that need you with why (checks failing, awaiting review), and quick actions](docs/img/overview.png) | ![Project detail: chat with the project's agent, with an agent plan awaiting approval and tabs for code, activity, insights, actions, and roadmap](docs/img/project-detail.png) |
| ![Command Center: run a shell command across projects in parallel, queue a plan-only task to a group, or broadcast one goal across the fleet as isolated worktree agents](docs/img/command-center.png) | ![Roadmap board: cross-project kanban of roadmap phases (Later / Next / Now / Done) with task checklists and linked GitHub issues](docs/img/roadmap-board.png) |

![Guided new project: pick a starter (landing page, blog, docs site, dashboard, API service, CLI tool) and Polaris scaffolds the conventions with it](docs/img/guided-new.png)

## Install

Polaris is a single Go binary. No interpreter, no venv, no Docker.

```bash
go install github.com/example-org/private-repo/cmd/polaris@latest
```

For local development with version stamping:

```bash
git clone https://github.com/example-org/private-repo.git
cd polaris
make install
make hooks     # optional: git hook that rebuilds/installs after each commit
```

The macOS menubar app builds separately (Swift, no Xcode required):

```bash
./menubar/build.sh release install   # builds + copies to /Applications
```

## Platform support

Polaris is **macOS-first**. The full experience (the menubar app, plus the
dispatch / notification / launchd / VS Code / statusline verbs) is
macOS 14+ (the menubar app requires macOS 14; the CLI itself runs on
older macOS too).

- **macOS 14+** — everything.
- **Linux** — the CLI core cross-compiles and runs: `status`, the registry
  verbs, `search`, `health`, `stream`, the agent runtime, and the
  read-only servers. The macOS-only verbs (`open`, `notify`, the launchd
  `--install` flows, the VS Code source, `statusline`) degrade rather than
  drive their integrations; the menubar app is macOS-only.
- **Windows** — not supported (the durability layer uses `syscall.Flock`
  and POSIX process groups, which don't compile on Windows).

## Quick start

```bash
# 1. Preflight: verify the external tools polaris drives (claude / git /
# gh / go, including auth state) before anything else.
polaris doctor --deps

# 2. Register your projects. Scan ~/Code for git repos and register them
# in bulk; each project's check_command is auto-detected from its build
# tooling (go test / cargo test / npm test / pytest / make test), so
# they're CI-aware immediately.
polaris scan
polaris scan --dry-run                  # preview what it would register first
polaris scan --path ~/Projects --yes    # different tree, no prompt

# ...or, if you already use Claude Code, register every project you've
# used it in (discovered from your claude history) in one command:
polaris import --apply

# 3. See what needs attention across all projects
polaris status
polaris status --json                   # machine-readable

# 4. First agent task: queue it, review it, run it. Nothing executes
# until you start the runner, and it's plan-only unless you opt in.
polaris enqueue my-project "add tests for the auth module"
polaris queue                           # review what's staged
polaris runner                          # drain the queue (plan-only default)

# ...or run one goal unattended with guardrails: isolated git worktree,
# won't accept "done" until the verify check passes.
polaris autopilot my-project "fix the flaky retry test" \
  --worktree --verify "go test ./..."

# Open a project in Claude / VS Code / Terminal
polaris open my-project
polaris open my-project --code
polaris open my-project --terminal

# Live chat with Claude in a project context
polaris chat my-project

# Search across all projects
polaris search "TODO" --ext .go

# Health audit
polaris health
polaris health --apply

# HTTP monitoring
polaris monitor --watch

# Live NDJSON stream (feeds the menubar app)
polaris stream

# Enable tab completion
source <(polaris completion bash)       # bash
polaris completion zsh > "${fpath[1]}/_polaris"  # zsh

# Desktop notifications when projects need attention
polaris notify --install

# Interactive split-pane dashboard
polaris ui
```

## Architecture

```
User
 |
 +-- polaris CLI (Go, single binary)
 |     |-- status pipeline (parallel source fan-out)
 |     |-- attention rules engine
 |     |-- agent runtime (queue + runner + safety)
 |     |-- MCP server (JSON-RPC 2.0 stdio)
 |     |-- dispatch (open/run/stop/ask/chat)
 |     +-- NDJSON stream server
 |
 +-- Polaris.app (Swift/SwiftUI, macOS menubar)
 |     |-- consumes polaris stream (NDJSON)
 |     |-- dispatches via polaris <verb> subprocesses
 |     +-- no business logic (pure rendering shell)
 |
 +-- Sources (read-only, parallel fan-out)
       |-- git (branch, dirty, ahead/behind)
       |-- gh (PRs, reviews, checks)
       |-- claude (sessions, activity, waiting-input)
       +-- vscode (open editors, focus detection)
```

The Go CLI owns all business logic. The macOS app is a thin SwiftUI shell that consumes the CLI's NDJSON stream for display and shells back to `polaris <verb>` for actions. This separation means the CLI is fully usable standalone, and the app can be rebuilt (or replaced) without touching the core.

## CLI reference

### Status + observation

```
polaris status [--json]            attention-grouped view across all sources
polaris stream [--interval 3s]     live NDJSON stream (feeds the menubar app)
polaris projects [--json]          list all registered projects
polaris log <project> [--follow]   tail the most recent log for a project
polaris history [--json]           check transition log (history.jsonl)
polaris usage [--json]             aggregate Claude usage across projects
polaris account                    active claude account / login state
```

### Dispatch

```
polaris open <project> [--code|--terminal|--agent X]  open in Claude (default), another
                                   agent CLI (codex/gemini/copilot/aider), VS Code, or Terminal
polaris run <project>              start a project's run_command (detached)
polaris stop <project>             stop by process_pattern
polaris ack <project> [--clear]    mute from attention until state changes
polaris snooze <project> [--for]   defer from attention for a duration (default 24h)
polaris check <project> [--json]   run a project's check_command on demand
polaris next <project>             dequeue + start the next queue_file entry
polaris remove <project>           un-track a project (in-repo toml kept)
```

### Claude integration

```
polaris ask <project> "<task>"     headless agent (--mode plan default)
polaris approve <project>          execute a stored plan
polaris chat <project>             live bidirectional Claude proxy (NDJSON)
polaris sessions <project>         list Claude sessions; --view tails one
polaris config <project>           list/show a project's Claude config files
polaris stats <project>            messages, tokens, git commits/files
```

### Agent runtime

```
polaris enqueue <project> "<task>" queue a cross-project agent task (no run)
polaris runner [--auto-execute]    opt-in unattended loop draining the queue
polaris queue [--json|--watch]     list queued/in-flight/finished runs
polaris autopilot <project> "<goal>"  unattended run-to-goal (--worktree, --verify)
polaris conduct "<goal>" --all     LLM-decompose a goal across projects (dry-run default)
polaris recall "<query>"           cross-project memory: how did I solve this before?
polaris kill [--all]               hard-stop agent runtime + stop sentinel
```

### Project hygiene

```
polaris scan [--path dir]          discover + bulk-register git repos
polaris import [--apply]           register every project you've used claude in
polaris health [--apply] [--json]  engineering hygiene audit + auto-fix
polaris doctor [--apply] [--deps]  registry audit; --deps preflights external tools
polaris brief [--apply]            sync CLAUDE.md managed block across projects
polaris monitor [--watch]          HTTP health checks ([[check]] blocks or health_url)
polaris agents [--json]            list .claude/agents/*.md per project
polaris search <query> [--ext]     cross-project git grep in parallel
```

### Shell + system

```
polaris completion bash|zsh|fish   shell completion scripts
polaris notify [--install]         attention-bucket macOS notifications
polaris mcp                        MCP server for AI agents (JSON-RPC 2.0 stdio)
polaris web --token-file F         mobile web dashboard (status-only; dispatch
                                   requires --allow-dispatch)
polaris ui                         interactive split-pane dashboard TUI
polaris prefs [<key> [<value>]]    global preferences (e.g. default_mode)
polaris version [--check]          version + update check
polaris update [--restart-daemon]  self-update via go install @latest
polaris daemon [--install]         check-runner loop (--notify --web to consolidate)
polaris control --token-file F     HTTP control surface (loopback-only)
polaris init [--name N]            scaffold a polaris.toml in the current dir
polaris sync [--dry-run]           one-way push of status to a sink (notion, linear)
```

Full command set: `polaris --help` or any `polaris <verb> --help`.

## Agent safety model

The agent runtime (`polaris runner`) executes queued tasks unattended. Safety is structural, not advisory:

- **Plan-only by default.** `polaris runner` generates plans; `--auto-execute` is an explicit opt-in.
- **Non-overridable denylist floor (claude runs).** Every *claude* run, every mode denies the egress + history category: `git push`/`reset`/`rebase`/`filter-branch`/`remote`/`tag`, the network clients (gh/curl/wget/rsync/scp/ssh/nc), package publishers, cloud CLIs, and WebFetch. The agent can edit, add, remove, and commit; you review the diff and push. Honest scope: it's a best-effort deny-by-name floor, not a sandbox. It is enforced via claude's `--disallowedTools`, so it is **claude-specific** — see the non-claude carve-out below. One named exception exists: `autopilot --allow-web` lifts only the web-fetch subset for that run — opt-in, confirmed, and logged.
- **Non-claude chat agents get an equivalent floor via their own sandbox.** `polaris chat --agent codex|gemini` proxies a codex/gemini session (interactive, human-watched only — the unattended runner/autopilot stays claude-only). claude's `--disallowedTools` floor does not port to those CLIs, so polaris maps the permission mode to each agent's **native sandbox** instead — the guardrail floor is on by default across all three agents:
  - **codex** — the default runs `-s workspace-write`, a real macOS **seatbelt sandbox** that confines writes to the workspace and **blocks network** (verified). This is arguably *stronger* than claude's deny-by-name floor (a kernel sandbox, not name-matching). `--mode plan` → `-s read-only`.
  - **gemini** — the default runs `-s` (gemini's sandbox) with auto-approve *inside* it, so egress is confined but the agent stays useful. Best-effort: it depends on gemini's sandbox being available. `--mode plan` → `--approval-mode plan`.
  - **Opt out** with `--mode bypassPermissions` (codex `danger-full-access` / gemini bare `--yolo`, no sandbox) — the deliberate "I want everything" escape hatch, disclosed on stderr like `autopilot --allow-web`. The posture is logged every run.
- **Single-flight execution.** Cross-process `flock` serializes runner work against interactive `chat` and `ask`. No parallel agent races.
- **Quota-gated.** `RunnerShouldPause` holds the loop off during Claude quota overage. `--budget-runs` and `--max-budget-usd` are independent backstops.
- **Kill switch.** `polaris kill` SIGTERMs in-flight workers and drops a cross-process stop sentinel. A wedged loop still halts.
- **Memory watchdog.** Per-worker RSS monitoring (configurable limit). Three consecutive over-limit readings trigger SIGTERM.

## MCP server

`polaris mcp` exposes Polaris as a [Model Context Protocol](https://modelcontextprotocol.io/) server. Add it to your AI tool's MCP config:

```json
{
  "mcpServers": {
    "polaris": {
      "command": "polaris",
      "args": ["mcp"]
    }
  }
}
```

Available tools: `polaris_status`, `polaris_projects`, `polaris_search`, `polaris_health`, `polaris_monitor`, `polaris_open`, `polaris_manifest`, and `polaris_recall` — so Claude Code in any repo can ask "how did I solve this before?" across all of them.

## Stack

| Layer | Tech | LOC |
|-------|------|-----|
| CLI + core | Go 1.25, cobra, bubbletea | ~48K |
| macOS app | Swift, SwiftUI, SwiftPM | ~24K |
| State | JSON/JSONL files (local, atomic writes) | - |
| Tests | go test + Swift Testing | 1,400+ |
| Protocol | NDJSON (stream), JSON-RPC 2.0 (MCP) | - |

750+ commits. 44 internal packages. No external database, no web server, no Docker.

## Changelog

See [CHANGELOG.md](CHANGELOG.md) for a version-by-version history of features and fixes.

## License

[MIT](LICENSE)
