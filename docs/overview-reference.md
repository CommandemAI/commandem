# Overview reference: platforms, architecture, CLI tour, safety model, stack

Moved out of the README for the 1.0.0 beta. The verb-by-verb catalog is [verb-index.md](verb-index.md).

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
[known limitations](known-limitations.md). Cross-compilation does **not** prove runtime behavior,
the full Ubuntu CI suite, paired devices or a provider's native sandbox.
Provider-native isolation differs by agent/transport; do not transfer one
provider's safety claims to another. See [known limitations](known-limitations.md).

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
> **[docs/cli-reference.md](cli-reference.md)**, which is generated from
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

**Run capture.** On macOS, a worktree run's files are captured by a confined step with no network, then imported as checked data; if the capture cannot reproduce what your own `git add -A` would, it refuses with a reason and keeps the worktree. On Linux and Windows the capture is refused unless you set `COMMANDEM_UNCONFINED_CAPTURE=1`. Details and the open gaps are in [known limitations](known-limitations.md#guardrails-and-sandboxing) (entry "Run capture").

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
  - **gemini**, watched desktop/`--approve` chats use Gemini 0.59's ACP permission transport and Commandem's shared Once / Conversation / Project / All projects grants. Commandem wraps ACP in its own seatbelt because Gemini's `-s` wrapper waits for stdin EOF and cannot start a persistent ACP connection: writes are confined to the workspace + Gemini state, and egress is forced through a Google-API-only proxy. Non-watched headless turns retain Gemini's native `-s` sandbox. `--mode plan` → `--approval-mode plan`.
  - **local**, watched chats advertise only four OpenAI-compatible function schemas: project-confined read, search, exact edit, and shell-through-gate. The local server cannot execute them; Commandem canonicalizes paths against symlink escapes, applies shared policy and grants, then executes an approved call itself. Plan and unwatched turns advertise no tools. Reads/searches are confined and automatic; default mode asks before edits and every shell command.
  - **Opt out** with `--mode bypassPermissions` (codex `danger-full-access`, Gemini bare `--yolo`, or the local executor following the selected autonomy tier), the deliberate escape hatch, disclosed on stderr like `autopilot --allow-web`. The posture is logged every run.
- **Bounded same-project execution.** Cross-process locking keeps unattended work single-flight. Human-watched chats in one project may run concurrently with no fixed cap, whether they occupy separate panes or provider slots in one pane (a human supervises each one). Each pane/provider slot owns its runtime, session selection, live-session pointer, and transcript; switching the Agent picker swaps slots without stopping the other agent. Any chat/unattended overlap is still denied (single-flight), and `COMMANDEM_MAX_AGENTS_PER_PROJECT` can set an explicit cap. Concurrent watched chats share the same working tree, so coordinate edits between them.
- **Quota-gated.** `RunnerShouldPause` holds the loop off during Claude quota overage. `--budget-runs` and `--max-budget-usd` are independent backstops.
- **Kill switch.** `commandem kill` SIGTERMs in-flight workers and drops a cross-process stop sentinel. A wedged loop still halts.
- **Memory watchdog.** Per-worker RSS monitoring (configurable limit). Three consecutive over-limit readings trigger SIGTERM.

## Stack

| Layer | Tech |
|-------|------|
| CLI + core | Go version/toolchain in [go.mod](../go.mod), cobra, bubbletea |
| macOS app | Swift, SwiftUI, SwiftPM and the selected Xcode SDK |
| State | JSON/JSONL files (local, atomic writes) |
| Tests | Go tests/e2e, Swift Testing/XCTest and opt-in visual checks |
| Protocol | NDJSON (stream), JSON-RPC 2.0 (MCP) |

No external database or container runtime is required for the CLI. Optional
web/control servers, local inference and Docker-based research have their own
readiness and privacy requirements. Source size and test totals change;
stale hand-maintained counts are not release evidence.

