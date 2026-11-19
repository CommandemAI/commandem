# Commandem

**The local-first orchestration layer for coding agents.** Plan work across
projects, route it to the right provider and account, monitor every run, and
inspect results with gates and receipts. Commandem can check work when a
Mission has a gate; work without a gate remains unverified.

You don't work in one repo or with one agent. Each project has its own failing
checks, open PRs, sessions, permissions, and unattended work. Provider tools now
offer parallel agents, worktrees, hooks, and remote control. Commandem is the
provider-neutral control plane above them: one surface that tells you what needs you
across every project, dispatches the chosen agent per project, and records why
each unattended run passed, stopped, or needs attention.

<!-- TODO(launch): replace with docs/demo.gif (the 60s autopilot demo) -->
![Overview: real window capture of Commandem on real project data](docs/img/command-center.png)

Real window capture of Commandem on real project data.
See the family media refresh notes.

> Not another coding agent. The command center for planning, dispatching,
> monitoring, and inspecting their work across all your projects. Frontier models,
> your machine, your subscription: no Commandem cloud account, no lock-in,
> never root.

**Four parts of Commandem's combined contract:**

- **Plural** — 40 repos, 4 agents, N machines in one view (`status`,
  `orchestrate --all`, `conduct`, `recall`).
- **Governed** — an editable guardrail floor, policy engine, and audit log.
  Supported policy denials expose explanations and explicit review actions.
- **Open** — MCP-native and agent-agnostic. It *routes* to the best engine; it
  never rebuilds one.
- **User-owned** — registry, policy, memory, receipts, and tool execution stay
  on hardware you control. Hosted model providers still receive the context
  their inference requires.

## The 30-second version

```bash
commandem status                      # "what needs me right now?" across every repo
commandem open backend --agent codex  # route the best agent per project

# Run it unattended with guardrails: in a throwaway git worktree (not your
# working tree), not accepting "done" until the check you name passes, and
# seeded with how you fixed this in your other repos (seeding is on by default).
# --worktree and --verify are opt-in flags, not defaults. The tool deny list is
# best-effort; the real boundary is --sandbox (macOS) or an engine's native
# sandbox. The gate is only as good as the check, so review the diff:
commandem autopilot api "fix the retry race" --worktree --verify "go test ./..."

commandem recall "flaky retry"        # how did I solve this before? (any repo)
```

Cross-project memory is also an **MCP tool**, so Claude Code in *any* repo can
ask Commandem "how did I fix this before?"

## Honest scope

Commandem is for people juggling **many** projects and agents at once — a
power-user command center and orchestration layer, not a single-repo coding tool. Use Claude Code /
Cursor / aider for the actual coding; Commandem *orchestrates* them. The CLI runs
anywhere Go does; the native menubar app is macOS-only today. It's
**pre-release** — early but real, and the tool I use daily.

## Features

**Multi-project awareness.** Fan-out status across every registered project in parallel. Git state, CI checks, GitHub PRs, Claude sessions, running processes, and HTTP health probes. Attention-bucketed: "what needs me right now?" is one command.

**Claude Code integration.** Launch headless agent tasks (`commandem ask`), live bidirectional chat (`commandem chat`), session history, and an unattended runner that drains a cross-project task queue with safety guardrails (plan-only default, an editable tool-denylist floor whose every lift is disclosed and logged, quota-gated).

**Provider choice.** Chat with Claude, Codex, Gemini (Google's `gemini` terminal agent), Antigravity (Google's separate `agy` agent app), or a configured
local model. The Antigravity adapter streams native `agy` chat and continues the
exact returned conversation ID. Its native archive browser, named Profiles,
scoped shared approvals, and turn-level usage meter are unavailable. Sandboxed
tools follow native Antigravity policy; Full access requires an explicit choice.
See the [provider capability matrix](gallery/capabilities.html#antigravity) for
the supported scope and limits.

**Native macOS app.** SwiftUI menubar + window shell consuming the CLI's NDJSON stream. Sidebar with attention/active/idle buckets, per-project detail with a real interactive terminal (PTY, multiple sessions, persists across switches), files, diff, search, a full Claude chat, and agent tabs. No Electron, no web server.

**Themeable + accessible.** App-wide appearance (Light / Dark / Auto), accent color, and one-click theme presets. A dedicated Accessibility section with high-contrast presets and color-blind-safe (Okabe-Ito) palettes — including a toggle that remaps the green/red status colors so pass/fail stays distinguishable for red-green CVD.

**Chat that matches Claude.** The in-app chat is a thin proxy over the `claude` CLI with the conveniences you expect: image attach (drag/paste), `@`-file mentions, inline `/`-command autocomplete, interrupt, fork, edit-and-rewind, regenerate, markdown + code rendering, and Markdown export.

**MCP server.** `commandem mcp` exposes project status, search, health, and dispatch as tools over JSON-RPC 2.0 stdio, so AI agents (Claude Code, VS Code Copilot, custom pipelines) can query and act on your project portfolio.

**Dispatch, not just status.** Open any project in Claude, VS Code, or Terminal with one command. Run/stop project commands. Enqueue agent tasks. The CLI answers "what should I do next?" and then does it.

## Token tiering

Commandem binds four roles—super, worker, research, and trivial—to an agent,
model, effort, and optional Profile. Task preferences choose which role plans,
reviews, implements, or researches; explicit per-run choices still win. The
Agents & Models settings pane edits the same global or per-project bindings
shown by `commandem roles`. Optional delegation enforcement keeps a super model
in planning/review while a worker edits. `commandem hooks --install` extends
that gate to raw Claude sessions without replacing unrelated hooks.

The first seven-day receipt window ended 2026-09-26. It contains 225 unattended
runs and 140 automatic demotions, but every receipt is attributed to the worker
role; there are no super/research comparison groups. Reported rows contain
98,312,610 input and 470,860 output tokens, while 113 of 225 runs have no token
reporting. The sum of recorded costs is $185.44 across 179 runs; 46 costs are
unknown. Delegated edits and escalations are both zero. This proves the routing
and attribution operated at scale and that conservative demotion fired. It does
**not** estimate token or dollar savings: the window has no role counterfactual,
and missing usage cannot be treated as zero. The aggregate, including the exact
commands, is committed at
docs/data-token-tiering-week-2026-09-26.json.

```bash
commandem roles --json
commandem queue --receipts --period 168h --group-by role --json
commandem usage --fleet --json   # by_role, demotions, escalations, delegated edits
```

## Measured, not stockpiled

Every agent tool ships "skills" — directives, recipes, prompts, memory — and
asserts they help. [SWE-Skills-Bench](https://arxiv.org/abs/2603.15401)
measured the assertion and broke it: **39 of 49 public agent skills added zero
pass-rate lift** (3 actively hurt, token overhead up to 451%). Only
*non-derivable* knowledge — things a model can't guess — reliably helped.

Commandem measures its own injected context instead of asserting it.
`commandem measure` runs a with/without A/B: each micro-task runs bare, then
again with the artifact's real shipped text prepended, scored by deterministic
checkers (string/regex — no LLM judge). Results accumulate in a local log;
this table is regenerated from it, unflattering rows included:

<!-- regenerate: commandem measure --history --md  (1040 calls on file) -->

**apple** (600 calls):

| Artifact | Kind | With | Without | Delta | Ctx tokens | Verdict |
|---|---|---|---|---|---|---|
| commit-hygiene module | directive | 0/16 | 0/16 | +0pt | ~97 | INERT |
| secrets module | directive | 0/16 | 1/16 | -6pt | ~63 | INERT |
| finish-honestly module | directive | 14/16 | 13/16 | +6pt | ~78 | INERT |
| find-bugs recipe | recipe | 3/16 | 7/16 | -25pt | ~113 | INERT |
| cross-project memory seed | memory-seed | 40/40 | 0/40 | +100pt | ~86 | HELPS |
| skill:commandem-fleet | skill | 30/30 | 0/29 | +100pt | ~495 | HELPS |
| skill:causal-debugging | skill | 7/9 | 2/9 | +56pt | ~526 | INERT |
| skill:frontend-design | skill | 2/4 | 3/4 | -25pt | ~2348 | UNDERPOWERED |
| skill:swiftui-render-doctrine | skill | 9/9 | 3/9 | +67pt | ~540 | HELPS |

**claude** (238 calls):

| Artifact | Kind | With | Without | Delta | Ctx tokens | Verdict |
|---|---|---|---|---|---|---|
| commit-hygiene module | directive | 8/13 | 9/13 | -8pt | ~97 | INERT |
| secrets module | directive | 13/13 | 13/13 | +0pt | ~63 | INERT |
| finish-honestly module | directive | 12/13 | 13/13 | -8pt | ~78 | INERT |
| find-bugs recipe | recipe | 13/13 | 13/13 | +0pt | ~113 | INERT |
| cross-project memory seed | memory-seed | 20/20 | 0/20 | +100pt | ~86 | HELPS |
| skill:frontend-design | skill | 28/28 | 24/29 | +17pt | ~2348 | INERT |

<sub>Regenerated 2026-10-13 after fixing a pairing-provenance gap: 934 of the
974 accumulated rows predate the `run_id` field (added 2026-10-03), and the
ambiguous-identity guard that field enabled was, correctly, excluding
duplicate-identity rows wholesale — which emptied nearly the entire
pre-existing history, including this table's own claude memory-seed row, down
to `NO-DATA`. `internal/ctxeval/stats.go`'s `resolveLegacyRunIDs` recovers
those rows' pairing from timestamp ordering within each identity group
(methodology: [docs/measurement.md](docs/measurement.md#recovering-pre-run_id-history)),
which is why several rows above read higher n than the previous snapshot of
this table — more evidence accumulated in the interim, not a changed
method.</sub>

<sub>Updated 2026-10-15: added `skill:frontend-design` (Anthropic's own
most-installed marketplace plugin, 1.29M installs — full measurement
writeup) on both
models. This table stays a curated subset of the full accumulated log, not
a literal dump of `measure --history --md` — it omits `NO-DATA` rows and
research-only artifact variants (ladder-rung and domain-pairing probes,
the `local`-model-group rows) that aren't part of the named battery this
table tracks; every row shown is still copied verbatim from the real
generator output, never hand-computed. The claude row pools a SAMPLE
(1 trial) and FULL (6 trial) run plus one unpaired row surviving from an
aborted pre-fix attempt that hit a real argv bug (fixed same-day,
`84a25a93`) — see the linked writeup for the full breakdown, including a
FULL-run-alone reading (p=0.125) alongside this pooled one (p=0.0625);
both read INERT.</sub>

<sub>Verdicts are exact-McNemar claims on the discordant pairs (alpha 0.05);
UNDERPOWERED below 6 complete pairs. Earlier n=1–4 readings of this same
battery showed two apple rows as HURTS; they washed out to INERT as trials
accumulated, which is the whole reason the log accumulates rather than
reporting a single run. The claude commit-hygiene row repeated the lesson
in one afternoon (2026-08-28): −100pt at n=1, +60pt at n=5, settling at
−8pt INERT in the accumulated log — three different headlines from the
same artifact, only the last one a claim.</sub>

> **Reading these verdicts honestly (2026-08-19).** An earlier version of
> this table predated the paired-statistics layer: its labels were raw
> pass-rate deltas at n=1–4, and regenerating it marked every row
> UNDERPOWERED — including the marquee memory-seed row. Rather than restate
> the claim, the battery was re-run to n≥6 (the on-device `apple` arm costs
> nothing to repeat, which is the point of having one). The table above is
> now generated from the accumulated log, and every verdict is a decided
> claim rather than a delta. Two apple rows that read HURTS at n=1–4 washed
> out to INERT, and the memory-seed row survived as HELPS on both models —
> so the harness refusing to let a small n masquerade as a finding cost us
> two false alarms and cost the real result nothing.

What the data says (single-turn proxies — [methodology +
honest limits](docs/measurement.md)): directives and recipes are **inert at
both ends** — a frontier model already commits conventionally, redacts
secrets, and reports failures honestly *bare*, and a tiny model can't be
rescued by instructions. The one artifact that helps, on **both** models, is
the **non-derivable cross-project memory seed** (+100pt; 40/40 vs 0/40 on
apple, 20/20 vs 0/20 on claude — significant at alpha 0.05 on both) — the
lesson carrying a fact no model could guess. That's the SWE-Skills-Bench
finding reproduced on our own artifacts, and it's why Commandem invests in
cross-project memory rather than a skill pile. The safety directives stay
regardless — insurance is supposed to look inert until the day it isn't
([the full keep/prune audit](docs/context-audit.md)).

Run it yourself — the numbers above are reproducible, not marketing:

```bash
commandem measure                  # free: the battery + what your context costs
commandem measure --execute        # the A/B, on your machine, your provider
commandem measure --history --md   # your accumulated record, as this table
```

## The freeze that took five weeks, and the rule that came out of it

A real engineering story from this repo, kept here because the honest version
is more useful than a clean one.

**The symptom.** The macOS app would freeze its main thread for 5.5 seconds at
a time. Not a spinner -- a hard wedge, mid-work, several times an hour.

**Why it took five weeks.** We had good instrumentation: a render-storm
watchdog, a main-thread heartbeat, wedges that auto-capture their own
symbolicated stack. We built an interaction harness that types into the
composer, streams tokens into several chats at once, edits a git repo to drive
real filesystem events, and rotates between projects for 75 seconds a run. It
passed. Repeatedly, honestly, while the app kept freezing.

**The harness never scrolled.** Typing, streaming, file edits and project
switches all leave the visible row set alone. Scrolling is the one common
interaction that forces a lazy stack to realize and measure rows it had not
already measured. The owner's one-line description of the trigger -- *"it
happens instantly when i do simple things in the app like simply scrolling a
chat window"* -- was what finally cracked it. Adding scroll driving to the
harness reproduced the field freeze on the first run, with no accessibility
client attached and a matching stack profile.

The generalized lesson, which cost the most: **the load a harness omits is the
class it cannot gate.** A passing gate is only evidence for the loads it
actually applies.

**The measurement.** With a reproducer in hand, the question became answerable
by probe instead of by argument. Scrolling the same content the same distance,
timing only layout:

| scrolled region | layout per pass |
|---|---|
| SwiftUI `ScrollView` + `LazyVStack` of composed rows | **15,328 us** |
| one `NSScrollView` + one `NSTextView` | **67 us** |

229x, with no overlap between the two distributions. The app's own roadmap
pane, measured the same way, was 43.7x cheaper as a document than as 50
composed rows. Then the owner confirmed it by hand without being asked:
scrolling the roadmap pane froze; scrolling the chat pane, whose content had
already been converted to a text document, did not -- same build, same session.

**The rule:** a scrolled region renders as a *document* -- one text view, or one
`Text` over an attributed string -- never as a stack of composed rows. Short,
shallow lists are exempt; the cost is rows x nesting depth x re-proposal.

**What did NOT work**, recorded so nobody repeats it: giving rows fixed frames
made a pane 3x worse; flattening the view hierarchy measured 5-6% worse, twice;
swapping the container to AppKit while keeping SwiftUI content changed nothing;
and every content-size lever was null -- the freeze reproduced with the painted
content removed entirely, which is what closed content as a cause.

**What is still unexplained:** why resolving one alignment guide triggers a full
recursive placement pass in the first place. We never found a composition that
avoids it, so that question is written up for Apple with the reproducer
attached rather than quietly dropped.

The rule is in [CLAUDE.md](CLAUDE.md) (render-performance doctrine) and the full
evidence trail -- including the retractions, of which there are several -- is in
[docs/ax-mode-investigation.md](docs/ax-mode-investigation.md).

## What it looks like

| | |
|:-:|:-:|
| ![Overview: attention / active / idle counts, the projects that need you and why (checks failing, awaiting review), and the command inlet -- broadcast a goal across the fleet, run a shell command in parallel, or queue a plan-only task](docs/img/overview.png) | ![Project detail: chat with the project's agent, with the check status inline and tabs for code, shell, activity, insights, actions, roadmap and board](docs/img/project-detail.png) |
| ![Roadmap board: cross-project kanban of Missions (Later / Next / Now / Done) grouped into Campaigns, with task checklists and linked GitHub issues](docs/img/roadmap-board.png) | ![Guided new project: pick a starter (landing page, blog, docs site, dashboard, API service, CLI tool) and Commandem scaffolds the conventions with it](docs/img/guided-new.png) |

## Install

Commandem is a single Go binary. No interpreter, no venv, no Docker.

**Pre-release:** repository access still requires authorization; these are
source-build instructions, not a promise of a public installer. Start from an
authorized checkout without changing installed artifacts:

```sh
make build
./commandem version
./commandem --help
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for the non-installing test/review workflow.
To use Commandem, Download the Mac app (Apple silicon) from https://commandem.ai or https://github.com/CommandemAI/commandem/releases. The packaged app embeds the `commandem` CLI at `Contents/Helpers/commandem` and uses it itself; it does not put a `commandem` command on your `PATH` by itself. To run the CLI from a terminal, choose **Install Command-Line Tool…** in the app's Help menu (or run `commandem setup cli --install` from the embedded binary). It links a user-writable folder on your `PATH` (`/opt/homebrew/bin`, `/usr/local/bin`, else `~/.local/bin`) to the copy in the app, never needs administrator rights, and refuses to overwrite a `commandem` you put there yourself.

For contributors, build from source with version stamping (`make install-native` puts the binary at `~/go/bin/commandem`):

```bash
git clone https://github.com/CommandemAI/commandem.git
cd commandem
make install-native
make hooks     # optional maintainer hook; can rebuild/install after commits
```

The macOS app builds separately with the selected full Xcode toolchain/SDK.
The former private AppRelaunch dependency is replaced by independently
authored local RelaunchSupport; no private source was incorporated. Mission
640 separately gates fresh credential-free resolution/build and native tests.
A cached maintainer build does not certify a fresh contributor checkout.
Do not change a dependency's visibility or redistribute private source
without approval and provenance review.

```bash
./menubar/build.sh release install   # builds + copies to /Applications
```

The installer uses a persistent Keychain signing identity so macOS
Accessibility and Screen Recording grants survive rebuilds. If the Keychain
has no suitable identity, run `make setup-signing` once to create a generic,
local-only Commandem certificate; no developer account is required.

## Platform support

Commandem is **macOS-first**, not security-equivalent across platforms. The
desktop app targets macOS 14+; optional on-device generation needs newer
hardware/macOS. Building the desktop app also requires the selected full
Xcode toolchain/SDK and the repository's local packages.

| Capability | macOS | Linux / Unix | Windows / WSL |
| --- | --- | --- | --- |
| CLI core | Native build and local Go/e2e verified | Linux amd64 cross-build verified; full-suite portability remains Mission 589 | `GOOS=windows go build ./...` passes (amd64, arm64); Windows runtime is not certified (a partial native Windows 11 ARM64 run exists) and many surfaces are explicit-error stubs; WSL runtime certification remains open |
| Desktop app | macOS 14+ target; full Xcode and repository-owned RelaunchSupport | No native shell released | No native shell released |
| Terminal/app dispatch, launchd, VS Code focus | Native integrations, subject to tool/permission readiness | Mac-specific integrations degrade or return no-op/empty state | Not certified |
| Commandem `autopilot --sandbox` | Seatbelt when `sandbox-exec` is available; detached helpers remain a caveat | Requested protection refuses without the OS sandbox; not a Linux isolation guarantee | Not available/certified |
| Managed plugin `network = false` | Deny-network sandbox when available | Refuses without sandbox support unless the explicit logged `COMMANDEM_NO_SANDBOX=1` override is chosen | Not available/certified |
| CapBroker Touch ID factor | Requires enrolled Secure Enclave helper and live fingerprint; no hostile-same-user guarantee | No Touch ID helper; terminal/passphrase presence is not an equivalent unforgeable factor | Not available/certified |

Compile evidence: Linux/amd64 succeeded at 2026-10-03 source `20d8323e`, Go 1.27.1,
CGO disabled. Windows was re-checked on 2026-11-03 at source `e8e060179`, Go 1.27.3,
CGO disabled: `GOOS=windows go build ./...` passes for amd64 and arm64 (an earlier
2026-10-03 failure on Flock, process groups and priority was fixed by commit
`e8193643`). Not certified: Windows runtime. A first native run on Windows 11 ARM64 (2026-10-15)
passed the `internal/store`, `filelock`, `registry`, `stream` and `contract`
test suites and a `commandem.exe` version/projects/status smoke test, and
`internal/support` except four pre-existing macOS-shape tests; it also found
and fixed real Windows-only bugs. That is not a usable agent runtime. Agent spawning, check
execution, service install, notifications and terminal dispatch return explicit
"not supported on Windows yet" errors; see
[known limitations](docs/known-limitations.md). Cross-compilation does **not** prove runtime behavior,
the full Ubuntu CI suite, paired devices or a provider's native sandbox.
Provider-native isolation differs by agent/transport; do not transfer one
provider's safety claims to another. See [known limitations](docs/known-limitations.md).

## Quick start

```bash
# 1. Preflight: verify the external tools commandem drives (claude / git /
# gh / go, including auth state) before anything else.
commandem doctor --deps

# 2. Register your projects. Scan ~/Code for git repos and register them
# in bulk; each project's check_command is auto-detected from its build
# tooling (go test / cargo test / npm test / pytest / make test), so
# they're CI-aware immediately.
commandem scan
commandem scan --dry-run                  # preview what it would register first
commandem scan --path ~/Projects --yes    # different tree, no prompt

# ...or, if you already use Claude Code, register every project you've
# used it in (discovered from your claude history) in one command:
commandem import --apply

# 3. See what needs attention across all projects
commandem status
commandem status --json                   # machine-readable

# 4. First agent task: queue it, review it, run it. Nothing executes
# until you start the runner, and it's plan-only unless you opt in.
commandem enqueue my-project "add tests for the auth module"
commandem queue                           # review what's staged
commandem runner                          # drain up to 3 projects concurrently (plan-only default)

# ...or run one goal unattended with guardrails: a throwaway git worktree,
# won't accept "done" until the verify check passes.
commandem autopilot my-project "fix the flaky retry test" \
  --worktree --verify "go test ./..."

# Open a project in Claude / VS Code / Terminal
commandem open my-project
commandem open my-project --code
commandem open my-project --terminal

# Live chat with Claude in a project context
commandem chat my-project

# Search across all projects
commandem search "TODO" --ext .go

# Health audit
commandem health
commandem health --apply

# HTTP monitoring
commandem monitor --watch

# Live NDJSON stream (feeds the menubar app)
commandem stream

# Enable tab completion
source <(commandem completion bash)       # bash
commandem completion zsh > "${fpath[1]}/_commandem"  # zsh

# Desktop notifications when projects need attention
commandem notify --install

# Interactive split-pane dashboard
commandem ui
```

## Architecture

```
User
 |
 +-- commandem CLI (Go, single binary)
 |     |-- status pipeline (parallel source fan-out)
 |     |-- attention rules engine
 |     |-- agent runtime (queue + runner + safety)
 |     |-- MCP server (JSON-RPC 2.0 stdio)
 |     |-- dispatch (open/run/stop/ask/chat)
 |     +-- NDJSON stream server
 |
 +-- Commandem.app (Swift/SwiftUI, macOS)
 |     |-- consumes commandem stream (NDJSON)
 |     |-- dispatches via commandem <verb> subprocesses
 |     +-- native rendering/interaction over shared contracts
 |
 +-- Sources (read-only, parallel fan-out)
       |-- git (branch, dirty, ahead/behind)
       |-- gh (PRs, reviews, checks)
       |-- agent sessions/history (provider-capability scoped)
       +-- vscode (open editors, focus detection)
```

The Go CLI owns portable project/runtime contracts. The macOS app consumes the
CLI's NDJSON stream and routes actions back to it while owning native interaction
state such as pane layouts and presentation preferences. The CLI is usable
standalone; native UI state is not a second provider/runtime authority.

## CLI reference

> The section below is a curated tour of the verbs you reach for most. It is
> **not** the whole surface -- see `commandem -h` for the live count. For the
> complete, always-current reference (every verb, every flag, grouped as
> `commandem -h` groups them) see
> **[docs/cli-reference.md](docs/cli-reference.md)**, which is generated from
> the live command tree by `make cli-docs`. Per-verb help is
> `commandem <verb> -h`, and `commandem man` writes a man page.


### Status + observation

```
commandem status [--json]            attention-grouped view across all sources
commandem stream [--interval 3s]     live NDJSON stream (feeds the menubar app)
commandem projects [--json]          list all registered projects
commandem log <project> [--follow]   tail the most recent log for a project
commandem history [--json]           check transition log (history.jsonl)
commandem usage [--json]             aggregate Claude usage across projects
commandem account                    active claude account / login state
```

### Dispatch

```
commandem open <project> [--code|--terminal|--agent X]  open in Claude (default), another
                                   agent CLI (codex/gemini/copilot/aider), VS Code, or Terminal
commandem run <project>              start a project's run_command (detached)
commandem stop <project>             stop by process_pattern
commandem ack <project> [--clear]    mute from attention until state changes
commandem snooze <project> [--for]   defer from attention for a duration (default 24h)
commandem check <project> [--json]   run a project's check_command on demand
commandem next <project>             dequeue + start the next queue_file entry
commandem remove <project>           un-track a project (in-repo toml kept)
```

### Claude integration

```
commandem ask <project> "<task>"     headless agent (--mode plan default)
commandem approve <project>          execute a stored plan
commandem chat <project>             live bidirectional Claude proxy (NDJSON)
commandem sessions <project>         list Claude sessions; --view tails one
commandem config <project>           list/show a project's Claude config files
commandem stats <project>            messages, tokens, git commits/files
```

### Agent runtime

```
commandem enqueue <project> "<task>" queue a cross-project agent task (no run)
commandem runner [--workers N] [--auto-execute]  bounded unattended queue pool
commandem queue [--json|--watch]     list queued/in-flight/finished runs
commandem autopilot <project> "<goal>"  unattended run-to-goal (--worktree, --verify)
commandem conduct "<goal>" --all     LLM-decompose a goal across projects (dry-run default)
commandem recall "<query>"           cross-project memory: how did I solve this before?
commandem kill [--all]               hard-stop agent runtime + stop sentinel
```

### Project hygiene

```
commandem scan [--path dir]          discover + bulk-register git repos
commandem import [--apply]           register every project you've used claude in
commandem health [--apply] [--json]  engineering hygiene audit + auto-fix
commandem doctor [--apply] [--deps]  registry audit; --deps preflights external tools
commandem brief [--apply]            sync CLAUDE.md managed block across projects
commandem monitor [--watch]          HTTP health checks ([[check]] blocks or health_url)
commandem agents [--json]            list .claude/agents/*.md per project
commandem search <query> [--ext]     cross-project git grep in parallel
```

### Shell + system

```
commandem completion bash|zsh|fish   shell completion scripts
commandem notify [--install]         attention-bucket macOS notifications
commandem mcp                        MCP server for AI agents (JSON-RPC 2.0 stdio)
commandem web --token-file F         mobile web dashboard (status-only; dispatch
                                   requires --allow-dispatch)
commandem ui                         interactive split-pane dashboard TUI
commandem prefs [<key> [<value>]]    global preferences (e.g. default_mode)
commandem version [--check]          version + update check
commandem update [--restart-daemon]  self-update via go install @latest (needs a published module; pre-release builds update from source)
commandem daemon [--install]         check-runner loop (--notify --web to consolidate)
commandem control --token-file F     HTTP control surface (loopback-only)
commandem init [--name N]            scaffold a commandem.toml in the current dir
commandem sync [--dry-run]           one-way push of status to a sink (notion, linear)
```

Full command set: `commandem --help` or any `commandem <verb> --help`.

## Agent safety model

The agent runtime (`commandem runner`) executes queued tasks unattended. Its limits are enforced in code rather than by prompt, but they are not a security boundary on their own (see the model below):

<a id="no-dead-ends"></a>

### Policy denial review

Supported policy denials can expose an explanation, a notification row,
or a one-time override. Available review actions depend on the gate and client:

- **The denial explainer** -- recognized tool denials name the policy
  category and a review path in the chat transcript.
- **Policy-denial rows in the notification center** -- recorded rows
  offer *Allow here* (writes this project's
  policy), *Allow everywhere* (writes the global policy), or *Dismiss*.
  The audit record stays (the log is append-only); only the row clears.
- **One-time overrides** (`chat --allow-override`) -- a live human at the
  gate can approve a single hard-floor call, logged as "ran ONCE because
  you said so," without granting anything standing.
- **Guardrails** (the security personas; `commandem persona`, alias `commandem guardrails`) -- the floor, the directive
  modules, and the autonomy tier move together as one named posture, so
  loosening for a solo repo is a decision, not a pile of flags.

The invariant underneath is DISCLOSURE, not immutability: everything that
lifts is greppable in policy.toml and printed at spawn; nothing escalates
silently.

- **Plan-only by default.** `commandem runner` generates plans; `--auto-execute` is an explicit opt-in.
- **Bounded across projects.** The runner processes up to three distinct projects concurrently by default; `--workers N` is capped by `COMMANDEM_MAX_FANOUT` (default 6, hard maximum 16), and a project with an in-flight run stays queued rather than overlapping itself.
**Recommended unattended configuration.** Claude, in a `--worktree`, with a `--verify` check (add `--sandbox` on macOS for OS confinement). None of the three is on by default: `autopilot` without `--worktree` edits your working tree, and without `--verify` it has no gate (a run's receipt then reads unverified). Other engines (codex, gemini, local, goose, antigravity) are **experimental** for unattended runs: they need `--verify`, run under their own native sandbox (goose has none), and the verify command itself runs agent-written code outside that sandbox.

**Run capture.** On macOS, a worktree run's files are captured by a confined step with no network, then imported as checked data; if the capture cannot reproduce what your own `git add -A` would, it refuses with a reason and keeps the worktree. On Linux and Windows the capture is refused unless you set `COMMANDEM_UNCONFINED_CAPTURE=1`. Details and the open gaps are in [known limitations](docs/known-limitations.md#guardrails-and-sandboxing) (entry "Run capture").

Agent safety model (accurate as of 2026-07-28): unattended agent runs
carry a DEFAULT DENY floor over the egress + history-rewrite categories
(git push/reset/rebase/remote/tag, ssh/scp/sftp/rsync/nc, package
publishers, cloud CLIs, WebFetch/curl/wget). The floor is a POLICY
DEFAULT, not an absolute: five named, disclosed paths change it, and
every one is greppable in policy.toml and printed at each run spawn --
`unsafe_allow` (lifts the liftable set), `floor_mode = "disclosed"`
(global-sourced lifts reach the hard set too), `power_mode` (policy is
the only gate), `chat --allow-elevated` and `chat --allow-override`
(route calls to a live human gate instead of the argv wall). What no
setting does is grant authority to an UNATTENDED run on the agent's own
say-so: policy/prefs/persona/env writes are refused inside a run, and a
hard-floor lift requires a global source. Enforcement is best-effort
deny-by-name (claude's --disallowedTools prefix matching), not a
sandbox: a determined agent can wrap a command. Review the diff.
- **Non-claude chat agents get a different floor, not an equivalent one: a native sandbox or Commandem-owned execution, depending on the agent and transport.** `commandem chat --agent codex|gemini|local` is interactive and human-watched. `commandem autopilot --agent codex|gemini|local|...` runs the same unattended loop under that agent's native sandbox (e.g. codex's kernel-level `workspace-write`) and requires `--verify`, since there is no claude-style tool denylist to fall back on; `runner`/`orchestrate`/`conduct` still build claude turns at their own seams.
  - **codex**: the default runs `-s workspace-write`, a real macOS **seatbelt sandbox** that **blocks network** and, with the `/tmp` and `$TMPDIR` exclusions Commandem passes, confines writes to the workspace plus a linked worktree's own git dirs (codex's own defaults leave `/tmp` and `$TMPDIR` writable). Measured with `codex sandbox` and one real two-turn run on codex 0.167.0; older versions are unmeasured. It is a kernel sandbox rather than deny-by-name matching, which is a difference, not a ranking: a run on a durable lane branch can still move other branches, and the `--verify` gate runs agent-written code outside the sandbox (see `docs/known-limitations.md`). `--mode plan` → `-s read-only`.
  - **gemini** — watched desktop/`--approve` chats use Gemini 0.59's ACP permission transport and Commandem's shared Once / Conversation / Project / All projects grants. Commandem wraps ACP in its own seatbelt because Gemini's `-s` wrapper waits for stdin EOF and cannot start a persistent ACP connection: writes are confined to the workspace + Gemini state, and egress is forced through a Google-API-only proxy. Non-watched headless turns retain Gemini's native `-s` sandbox. `--mode plan` → `--approval-mode plan`.
  - **local** — watched chats advertise only four OpenAI-compatible function schemas: project-confined read, search, exact edit, and shell-through-gate. The local server cannot execute them; Commandem canonicalizes paths against symlink escapes, applies shared policy and grants, then executes an approved call itself. Plan and unwatched turns advertise no tools. Reads/searches are confined and automatic; default mode asks before edits and every shell command.
  - **Opt out** with `--mode bypassPermissions` (codex `danger-full-access`, Gemini bare `--yolo`, or the local executor following the selected autonomy tier) — the deliberate escape hatch, disclosed on stderr like `autopilot --allow-web`. The posture is logged every run.
- **Bounded same-project execution.** Cross-process locking keeps unattended work single-flight. Human-watched chats in one project may run concurrently with no fixed cap, whether they occupy separate panes or provider slots in one pane (a human supervises each one). Each pane/provider slot owns its runtime, session selection, live-session pointer, and transcript; switching the Agent picker swaps slots without stopping the other agent. Any chat/unattended overlap is still denied (single-flight), and `COMMANDEM_MAX_AGENTS_PER_PROJECT` can set an explicit cap. Concurrent watched chats share the same working tree, so coordinate edits between them.
- **Quota-gated.** `RunnerShouldPause` holds the loop off during Claude quota overage. `--budget-runs` and `--max-budget-usd` are independent backstops.
- **Kill switch.** `commandem kill` SIGTERMs in-flight workers and drops a cross-process stop sentinel. A wedged loop still halts.
- **Memory watchdog.** Per-worker RSS monitoring (configurable limit). Three consecutive over-limit readings trigger SIGTERM.

## MCP server

`commandem mcp` exposes Commandem as a [Model Context Protocol](https://modelcontextprotocol.io/) server. Add it to your AI tool's MCP config:

```json
{
  "mcpServers": {
    "commandem": {
      "command": "commandem",
      "args": ["mcp"]
    }
  }
}
```

Available tools: `commandem_status`, `commandem_projects`, `commandem_search`, `commandem_health`, `commandem_monitor`, `commandem_open`, `commandem_roadmap`, and `commandem_recall` (plus `commandem_queue`, `commandem_approvals`, `commandem_stalled`, and more) — so Claude Code in any repo can ask "how did I solve this before?" across all of them.

## Stack

| Layer | Tech |
|-------|------|
| CLI + core | Go version/toolchain in [go.mod](go.mod), cobra, bubbletea |
| macOS app | Swift, SwiftUI, SwiftPM and the selected Xcode SDK |
| State | JSON/JSONL files (local, atomic writes) |
| Tests | Go tests/e2e, Swift Testing/XCTest and opt-in visual checks |
| Protocol | NDJSON (stream), JSON-RPC 2.0 (MCP) |

No external database or container runtime is required for the CLI. Optional
web/control servers, local inference and Docker-based research have their own
readiness and privacy requirements. Source size and test totals change;
stale hand-maintained counts are not release evidence.

## Changelog

See [CHANGELOG.md](CHANGELOG.md) for a version-by-version history of features and fixes.

## License

[MIT](LICENSE)

## Privacy

Commandem is honest about this because the whole product is a trust argument.

**What Commandem itself does:** nothing sneaky. There is no hosted backend, no
account, no telemetry, and no analytics. Commandem is a single binary on your
machine. Your registry, chat transcripts, cross-project memory, and agent state
live on **your disk** (`~/Library/Application Support/commandem/`) and are never
sent anywhere by us. We do not proxy, intercept, or store your code.

**What does leave your machine:** whatever you send to a model. Frontier models
run in the provider's cloud — that is unavoidable, and we will not pretend
otherwise. Commandem talks to the provider you configured (Anthropic, OpenAI,
Google, or a local server) **directly, with your own credentials**, under *their*
terms. There is no Commandem middleman, but there is still a provider.

**Check the data-use setting on consumer Claude accounts.** Anthropic's current
[consumer policy](https://privacy.claude.com/en/articles/10023580-is-my-data-used-for-model-training)
says chats and coding sessions from Free/Pro/**Max** accounts, including Claude
Code, may be used to improve Claude when you choose to allow it, when a
conversation is flagged for safety review, or when you otherwise explicitly
opt in. Commandem cannot read the account-level Model Improvement setting, so it
reports this posture as **unknown** until you confirm it. If improvement is
enabled, Anthropic says eligible data may be retained in de-identified form for
up to **5 years** in model-training pipelines.

- `CLAUDE_CODE_OAUTH_TOKEN` (a Pro/Max **subscription**, what `commandem node`
  and Claude Code use) = **consumer terms** -> posture **unknown** because
  Commandem cannot inspect your Model Improvement setting.
- `ANTHROPIC_API_KEY` (**API/commercial** terms) = **not** used for training by
  default, subject to explicit feedback or opt-in exceptions.

**If you care, do one of these:**
1. Check Model Improvement at
   [claude.ai/settings/data-privacy-controls](https://claude.ai/settings/data-privacy-controls), or
2. Use an `ANTHROPIC_API_KEY` (commercial terms) instead of a subscription token —
   you pay per token instead of using your plan's quota, or
3. Route trivial work to the on-device/`local` providers (see `commandem route`),
   which never leave the machine at all.

Commandem cannot verify or change that provider-owned setting. It can name the
unknown, link you to the control, and avoid claiming an unread account setting
is either on or off.
