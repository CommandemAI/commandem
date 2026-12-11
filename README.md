# Commandem

Command 'em all

Commandem is a local-first command center for coding work across many
projects. It sits above your agents (Claude, Codex, Antigravity, Gemini, local
models and more), shows what needs you across every project, dispatches work
under one set of rules, and keeps the evidence of what each agent did. A run is
only called verified when its check was seen to fail on the unchanged code and
pass on the agent's work. Anything less is labeled as less.

Beta 1.0.0-beta.2. Site: [commandem.ai](https://commandem.ai). Community:
[Discord](https://commandem.ai/discord).

![Overview: window capture of Commandem with example data (cost figures hidden)](docs/img/command-center.png)

## What it does

- **Attention across projects.** `commandem status` answers "what needs me
  right now?" across every registered project: git state, CI checks, pull
  requests, agent sessions, running processes and health probes, grouped by
  how urgently they need you.
- **Many agents, one set of rules.** Chat with, queue work for, or run
  unattended any supported agent under one guardrail floor, one policy engine
  and one audit log. The floor is editable and every lift of a limit is
  disclosed when a run starts.
- **Receipts and verified checks.** Queued work and chat can carry a check. A
  finished run records what ran and says whether the work is verified, failed
  or unverified. `commandem debrief <run-id>` joins a run's receipt, branch,
  check and Mission in one read-only report.
- **Workbenches.** A small pool of reusable git worktrees per provider
  (`commandem workbench take|ls|land|rm|prune`), so concurrent agents never
  edit the same checkout.
- **Squadrons.** A temporary group of agent lanes working one job, recorded
  and shown on the Bridge (`commandem squadron new|join|ls|show|stop|close`).
- **Probes.** What Commandem does on its own to keep a chat moving: continue
  after a restart, recover a stuck turn, nudge an idle chat, resume after a
  usage limit resets, and retry transient errors. Probes are capped per chat
  and are visible in the chat. They are an app feature and have no CLI verb.
- **MCP and ACP servers.** `commandem mcp` exposes status, search, recall and
  dispatch as tools to any MCP client. `commandem acp serve` runs Commandem as
  an ACP agent for editors such as Zed and JetBrains.
- **Cross-project memory.** `commandem recall "flaky retry"` finds how you
  solved something before, in any repo.

The app follows Plan, then Bridge, then Review: Missions hold the spec, tasks,
agent work and evidence; the Bridge is the live screen for running work and
health; Review is where you check results.

## Install

Download the Mac app (Apple silicon, macOS 14 or later) as a disk image from
[commandem.ai](https://commandem.ai) or
[GitHub Releases](https://github.com/CommandemAI/commandem/releases), drag it
to Applications, then choose **Install command-line tool** in the app menu to
put `commandem` on your `PATH`. The CLI also ships inside the app at
`Contents/Helpers/commandem` if you prefer to link it yourself. Updates arrive
in the app through Sparkle.

Contributors build from source:

```bash
git clone https://github.com/CommandemAI/commandem.git
cd commandem
make install-native    # Go binary -> ~/go/bin/commandem
make hooks             # once: installs the repository's git hooks
```

The macOS app builds separately with a full Xcode toolchain
(`./menubar/build.sh release install`). See [CONTRIBUTING.md](CONTRIBUTING.md).
Commandem never needs root.

## Five-minute quick start

```bash
# 1. Check the tools Commandem drives (claude, git, gh, go) and their auth.
commandem doctor --deps

# 2. Register your projects. Preview first, then register; each project's
#    check command is detected from its build tooling.
commandem scan --dry-run
commandem scan --path ~/Code --yes
# ...or register every project you have used Claude Code in:
commandem import --apply

# 3. See what needs you.
commandem status

# 4. Queue a task. Nothing runs until you start the runner, and it is
#    plan-only unless you opt in.
commandem enqueue my-project "add tests for the auth module"
commandem queue          # review what is staged
commandem runner         # drain the queue

# 5. Or run one goal unattended with a check you name. The run happens in a
#    throwaway git worktree and is not accepted until the check passes.
commandem autopilot my-project "fix the flaky retry test" \
  --worktree --verify "go test ./..."
```

Then open the app: pick a project, pick an agent and chat. The command deny
list is best effort; the real boundary for unattended work is
`autopilot --sandbox` or an agent's own sandbox, and a gate is only as good as
the check, so review the diff.

## Supported agents

| Agent | Status | Basis |
| --- | --- | --- |
| Claude, Codex | Supported | Deterministic adapter tests, [capability matrix](gallery/capabilities.html) |
| Antigravity | Supported, with limits (no native archive browser, named Profiles, turn-level usage meter or Incognito) | Matrix; [adapter assessment](docs/antigravity-adapter-assessment.md) |
| Gemini | API-key provider, a separate agent from Antigravity (Google moved personal accounts to Antigravity); not live-rechecked since recent fixes | Matrix; ACP adapter (`internal/agents/geminiacp.go`) |
| Local models (OpenAI-compatible servers) | Supported for chat; tools only in watched turns, not unattended | [Capability matrix](gallery/capabilities.html) |
| Goose | Supported with limits (resume-per-turn chat; no approvals, archive history, Profiles or Incognito); not live-rechecked since recent fixes | Matrix (`goose / cli-resume-per-turn`); `internal/agentspec/spec.go` |
| Grok (Grok Build) | Supported, with limits (Default mode with approval cards only, no Plan or Accept edits mode, no autopilot or steering; the sign-in check is file-presence based); not in the review matrix | `internal/agents/grokacp.go`; [known limitations](docs/known-limitations.md) |
| Muse (Meta Muse Code) | Preview (experimental), not in the review matrix; tested only against a fake host, never a signed-in account | `cmd/commandem/muse_account.go` |
| ACP presets: OpenCode, Copilot, Cursor | Preview, not in the review matrix; no verified account status | [ACP agents](docs/acp-agents.md) |
| Custom ACP agents (`commandem acp add`) | Declared profiles; Commandem does not verify their claims | [ACP agents](docs/acp-agents.md) |

Antigravity is Google's current agent CLI (`agy`); Gemini means Google's
`gemini` terminal agent (API key only), a separate agent. Each agent's isolation differs,
so one agent's safety claims do not carry over to another. See the
[capability matrix](gallery/capabilities.html) and [ACP agents](docs/acp-agents.md).

## What it looks like

| | |
|:-:|:-:|
| ![Overview: attention, active and idle counts, the projects that need you and why](docs/img/overview.png) | ![Project detail: chat with the project's agent, check status inline, and tabs for code, shell, activity and roadmap](docs/img/project-detail.png) |
| ![Roadmap board: Missions grouped into Campaigns with task checklists](docs/img/roadmap-board.png) | ![Guided new project: pick a starter and Commandem scaffolds the conventions](docs/img/guided-new.png) |

## Privacy

Local-first. No Commandem account is required, and there is no telemetry, no
analytics and no hosted relay by default. The only network calls Commandem
itself makes are the packaged app's update check (automatic only after you agree
when the app asks; "Check for Updates" works any time), `commandem version
--check` (asks GitHub for release tags when you run it), and the marketplace
registry at `registry.commandem.app` (contacted when you open Discover, search
or install; set your own registry URL to change it). Your registry, chat transcripts, memory, receipts and agent state
live on your disk (`~/Library/Application Support/commandem/`) and tool
execution happens on your hardware.

What leaves your machine is whatever you send to a model. Commandem talks to
the provider you configured directly, with your own credentials, under that
provider's terms. `commandem privacy show|scan|evaluate` checks project
context and a provider's data-use posture first; a provider it cannot read
reports as unknown, never as safe. Details, including consumer-account data-use
settings, are in [docs/privacy.md](docs/privacy.md).

## Known limitations of the beta

The full, dated list is [docs/known-limitations.md](docs/known-limitations.md).
The ones that matter most today:

- **"Verified" is narrow.** Only operation lanes and chat checks can read
  verified today, because only they have a base run on record. Autopilot,
  runner and queued receipts show at most "Check passed, not shown to
  discriminate". A check that also passes on unchanged code proves little.
- **Sandbox is your choice.** Unattended runs are only as safe as the sandbox
  you pick. The tool deny list is best effort and a wrapped command can slip
  it.
- **macOS first.** The app is Apple silicon, macOS 14 or later. Linux and
  Windows command-line builds exist but are not certified; Windows has no run
  capture and many process and service surfaces return explicit errors.
- **Provider quirks.** Claude accounts with weekly-only limits behave
  differently, and some Gemini accounts are rejected by Google as ineligible
  for the consumer sign-in path.
- **Preview agents.** Muse and the OpenCode, Copilot and Cursor ACP presets
  can change as those tools change.
- **Flaky animation tests.** Some animation tests fail intermittently in full
  local runs.

## More documentation

| Topic | File |
| --- | --- |
| Every verb, one line each | [docs/verb-index.md](docs/verb-index.md) |
| CLI tour, architecture, platforms, safety model, stack | [docs/overview-reference.md](docs/overview-reference.md) |
| Agent runtime, guardrails, autopilot | [docs/agent-runtime.md](docs/agent-runtime.md) |
| Token tiering, measured evidence, the render-freeze rule | [docs/measured-evidence.md](docs/measured-evidence.md) |
| Privacy in full | [docs/privacy.md](docs/privacy.md) |
| Testing | [docs/testing.md](docs/testing.md) |
| Architecture decisions | Kept in the maintainers' internal notes |
| Changelog | [CHANGELOG.md](CHANGELOG.md) |

## Community

- Chat: [Discord](https://commandem.ai/discord)
- Questions and ideas: [GitHub Discussions](https://github.com/CommandemAI/commandem/discussions)
- Bugs: [GitHub Issues](https://github.com/CommandemAI/commandem/issues)
- Security reports: security@commandem.ai (see [SECURITY.md](SECURITY.md))

## License

Commandem is licensed under the [Apache License 2.0](LICENSE). See [NOTICE](NOTICE) for
attribution and [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md) for dependencies.
Contributions are accepted under the same license with a DCO sign-off (see
[CONTRIBUTING.md](CONTRIBUTING.md)). Commandem™ and the Commandem logo are
trademarks of Scarcrux LLC; see [TRADEMARK.md](TRADEMARK.md).
