# Polaris roadmap

Living document. The cobra command tree in `cmd/polaris/cobracmd.go`
is the authoritative command list (75+ verbs); this doc tracks
direction, not inventory.

## Current state (v1.0.0, 2026-05-29)

Polaris is a Go single-binary CLI (22K LOC, 27 packages) plus a
native macOS menubar + window app (Swift/SwiftUI, 11K LOC). 278
commits, 944 tests (643 Go + 301 Swift), all passing.

**Core loop:** parallel source fan-out (git/gh/claude/vscode) ->
attention rules engine -> bucketed status -> dispatch back to tools.
Event-driven git watching (~1s latency), file-backed snapshot cache
(5s TTL), structured logging, daemon consolidation.

**Surfaces:** CLI, interactive TUI, macOS menubar + window, mobile
web dashboard (PWA), MCP server (JSON-RPC 2.0), Raycast extension,
macOS Shortcuts (App Intents), Slack webhook, Linear sync.

**Agent runtime:** queue + runner with safety guardrails (plan-only
default, non-overridable tool denylist, quota-gated, kill switch,
memory watchdog). AI features (brief-me, auto-triage, review) are
credit-gated (dry-run default, --execute to call Claude).

**Developer tools:** cross-project git (diff/pull/stash/bisect),
time tracking, cost tracking, weekly digest, changelog generation,
dependency graph, project templates, notes, backup/restore, PR
review queue, health audit, HTTP monitoring, shell completions,
custom attention rules, project tags, archival, focus timer,
multi-machine sync (iCloud), plugin system.

## Next (v1.1)

High-value items that don't require external dependencies or API
stabilization. Ordered by impact.

1. **Smarter attention decay.** Projects that stay in attention for
   >24h without interaction should auto-snooze with a "stale
   attention" tag. Prevents the bucket from becoming noise.

2. **Project groups in the menubar.** Group sidebar projects by tag
   (work/personal/client) with collapsible sections. The tags
   infrastructure exists; the UI doesn't use it yet.

3. **Digest email/push.** `polaris digest --send` delivering the
   weekly summary via email (SMTP) or push notification (ntfy.sh).
   Currently digest is CLI-only.

4. **Focus integration with notifications.** When `polaris focus` is
   active, suppress Slack/notify/menubar notifications for
   non-focused projects. The focus.json state exists; the
   notification paths don't check it yet.

5. **Plugin marketplace / examples.** Ship 3-5 example plugins
   (polaris-deploy, polaris-lint-all, polaris-pr-create) as
   `examples/plugins/` to demonstrate the plugin system.

6. **Offline mode.** When network sources (gh, claude) are
   unreachable, gracefully degrade to git-only state without error
   spam. The cache helps; explicit offline detection would be better.

## Later (v1.2+)

Larger efforts that need design discussion or external triggers.

7. **Screen time integration.** Correlate macOS per-app usage
   (VS Code, Terminal) with project focus via the DeviceActivity
   framework. Simpler alternative: use the existing VS Code focus
   data + focus.json sessions as a proxy. Build when the existing
   time tracking proves insufficient.

8. **Team dashboard.** Shared web view where team members push their
   polaris state to a central server. "Who's working on what, what's
   blocked, who has PRs waiting." Requires a server component
   (breaks local-first). Build as a separate service consuming
   `polaris status --json` via the webhook receiver or scheduled push.

9. **Agent file family propagation.** `polaris brief` already writes
   CLAUDE.md managed blocks. Extending to propagate `.claude/agents/`
   personas and MCP server configs across projects is the same shape.
   Gated on: (a) format stabilization (VS Code's agent customization
   keys still ship Preview-flagged), (b) actual adoption in tracked
   projects.

10. **VS Code Agents window integration.** If VS Code ships a
    documented Agents-window API or extension point, evaluate a
    polaris observer/dispatcher integration (never reimplementation,
    never undocumented-format reverse-engineering). Until then, the
    existing `vscode` focus source is sufficient.

11. **Cross-machine registry sync.** `polaris sync-state` handles
    preferences/notes/history via iCloud. The registry (projects/)
    is machine-specific (different working_dir paths). A registry
    merge that maps paths per-machine would enable true multi-machine
    project awareness.

12. **Homebrew tap.** `brew install scarcrux/tap/polaris` for
    non-Go users. A tap is just a GitHub repo with a Formula
    pointing at the release binary. Build when user demand justifies
    maintaining the tap.

## v2 — the cross-project conductor (meta-analysis, 2026-06)

A competitive read across five sources -- Tembo's [15-tool CLI
comparison](https://www.tembo.io/blog/coding-cli-tools-comparison),
[awesome-agent-orchestrators](https://github.com/andyrewlee/awesome-agent-orchestrators)
(100+), [awesome-cli-coding-agents](https://github.com/bradAGI/awesome-cli-coding-agents),
[kodo](https://github.com/ikamensh/kodo), and
[AI-Agents-Orchestrator](https://github.com/hoangsonww/AI-Agents-Orchestrator)
-- produced one convergent finding: **everyone is single-repo, and
cross-project triage + unattended scheduling is unoccupied.** Two of the
most complete projects (kodo, AI-Agents-Orchestrator) name "single
repository, no cross-project attention/triage" and "no autonomous
scheduler" as their *own* limitations. Those are polaris's two structural
advantages (the registry + attention layer; the runner/autopilot/launchd).

**The thesis: don't compete on agent ENGINE, compete on the APPROACH around
it.** polaris embeds the actual `claude` CLI (and, via P1, codex/gemini), so
it has no engine deficit -- it runs the same best-in-class agents as Warp and
Cursor. The differentiation is the conductor layer: cross-project, unattended,
verification-gated, memory-informed. The one-line product:

> The overnight cross-project conductor -- drains your agent queue while you
> sleep, each task isolated, verified, and informed by what you learned in
> every other repo; you wake to a triaged diff.

Each piece below is borrowable from a proven project; the *combination*,
pointed across projects, is what none of them can assemble without first
becoming polaris. Ordered by dependency (each builds on the prior).

**P1. Multi-agent dispatch (`--agent`). SHIPPED.** Generalized "the agent"
from hardcoded-claude to a routed, per-project choice: the `internal/agentcli`
registry (claude / codex / gemini / copilot / aider, detected via LookPath
like the `eval` providers); `polaris open <pat> --agent codex`;
`open --list-agents`; an optional `agent = "codex"` field in `polaris.toml`
(threaded through ProjectConfig -> project.Project.AgentCLI) so dispatch routes
per project (resolution: flag -> toml -> claude default; an unknown name fails
loudly, never silently runs the wrong agent). `actions.OpenAgent` launches the
native CLI in a Terminal TTY (claude keeps its Polaris.app routing). Makes
"command center over best-in-class agents" literally true. The in-app chat +
the unattended runtime stay Claude-protocol-bound (this is interactive
dispatch only). Borrowed the dispatch-the-native-CLI pattern from agentsmesh /
parallel-code / bernstein / Warp / AI-Agents-Orchestrator.

**P2. Worktree isolation for the unattended runtime.** `runner` / `autopilot`
/ `ask --execute` currently mutate the live working dir -- the denylist is a
best-effort floor, not a sandbox (CLAUDE.md is honest about this). Run each in
a throwaway `git worktree`, capture the diff, and surface it for review ->
merge / discard (pairs with the existing diff pane + staging). The local-first
sandbox; the right-sized answer vs the k8s sandboxes (agenttier / centaur /
scion). Borrow: agentbox / parallel-code / Orca / crystal / vibe-tree /
Fusion. *The safety floor everything unattended sits on.*

**P3. Verification-gated completion.** autopilot/runner stop on
`AUTOPILOT_DONE` / `--until` / budget / turns -- i.e. they trust the agent's
word. Add a gate: tests must pass (and, optionally, a reviewer agent signs
off) before `DONE` is accepted; a failed gate routes work back with the
failure. This is the quality bar the strong loop-runners share. Depends on P2
(verify against the isolated diff). Borrow: kodo (architect + tester veto),
Loki Mode ("completion council that can veto done"), Bernstein ("verifies with
tests"), AI-Agents-Orchestrator (PM-gated completion).

**P4. Cross-project memory graph.** The moat. Record per-project
decisions / mistakes / patterns / fixes, and surface the relevant ones
*across* projects. AI-Agents-Orchestrator's best feature is a per-project
memory graph that it *deliberately isolates* ("multi-project isolation without
cross-contamination") -- the cross-project version is the one its architecture
forbids and ours is built for. Start lightweight (an append-only per-project
record + retrieval), grow toward a graph only if retrieval quality demands it.
*The deepest moat-builder; its own effort.*

**P5. State-aware + cross-project session seeding.** Because polaris launches
the agent (P1), it can inject context no bare CLI has: this project's failing
checks / open PR / last run outcome, plus relevant cross-project memory (P4)
-- *"you hit this same race in beacon; here's the fix."* Agent-agnostic (it's
context injection at launch, not protocol-level), so it works for claude /
codex / gemini alike. The state-aware half ships before P4; the memory half
depends on it.

**P6. Run monitor + receipts.** A live run-monitor view (`polaris queue
--watch` / a TUI table of turns, decisions, verification status) so unattended
runs are watchable, and a per-run receipt (files touched, diff, cost, latency,
failures -- with kodo's real-$ vs subscription-quota split, which matters on
Max 20x). Borrow: kodo (live table + cost split), agenttrace (cost / cache /
failures / latency), MartinLoop ("rollback evidence"), Dex ("inspectable run
receipts").

**Supporting borrows (slot in alongside):**

- **`.polarisignore` for sensitive files** (borrow: DvalinCode's
  `.dvalincodeignore`). Privacy-relevant on its own, and *load-bearing* for
  P5 -- it stops secrets in project A bleeding into project B's seeded
  session.
- **Cloud -> local fallback.** Route to the `local` provider when a cloud
  agent fails (borrow: AI-Agents-Orchestrator). Cheap now that the `local`
  provider exists.
- **Issue / failing-check -> agent task** (borrow: sortie). Turn a GitHub
  issue or a red check into an `enqueue`d task -- feeds the existing
  attention -> dispatch loop.
- **Vim keybindings** in the composer / TUI (borrow: Smelt). Minor, cheap,
  power-user catnip.

**Already shipped this cycle (not on the list):** the multi-provider `eval`
layer + `local` provider + `eval --check` switch-safety; the real interactive
terminal (multi-session, persistent); app-wide theming + accessibility;
Claude-chat parity (interrupt / fork / rewind / regenerate / export / @-file +
inline-/ completion). The CLI/chat-surface borrows from the meta-analysis
(TUI, slash commands, session resume, streaming, cost, headless/JSON, MCP,
plugins) were already present -- P1-P6 are where the genuine gaps are.

## Watching (external landscape)

Not work items; revisit triggers.

- **VS Code Agents window** -- closed ecosystem today (no API, no
  extension point). Watch for a documented surface. See prior
  roadmap analysis for full comparison table.

- **Claude Agent SDK (Go)** -- if Anthropic ships a Go SDK for
  headless agents, evaluate replacing the `claude` CLI subprocess
  approach. Current subprocess model inherits all CLI safety; an SDK
  would need to reimplement the denylist/quota/lock semantics.

- **Apple Intelligence / Shortcuts evolution** -- the App Intents
  integration works today. If Apple ships richer intents (e.g.,
  background refresh, widgets, Focus mode integration), extend.

## Anti-goals (don't drift here)

- No general PM / task tracking (no kanban, no calendar, no email).
- No bidirectional sync (Linear/Notion are one-way out only).
- No non-coding work coordination.
- No SaaS / hosted service (local-first by construction).
- No reverse-engineering of undocumented formats.
- Beacon stays a sensor; polaris does not rebuild its alerter role.

Agent-orchestration guardrails (from the v2 meta-analysis):

- **Dispatch, don't reimplement.** Shell each provider's native agentic CLI
  (claude / codex / gemini); never reimplement a provider's stream protocol or
  tool-use loop. The interactive chat + the unattended runtime stay
  Claude-protocol-bound by design (claude stream-json + the PreToolUse hook).
- **No agent swarms.** No agent-to-agent messaging, mailboxes, or
  shogun/karo hierarchies (hcom / shire / multi-agent-shogun). polaris
  coordinates *human* work across projects; an autonomous self-messaging
  swarm is a different, hairier product.
- **No benchmark-chasing.** Don't compete on SWE-bench / agent-engine quality
  -- polaris rents the best engines. The fight is the approach (cross-project,
  unattended, verified, memory-informed), not the model.
- **No enterprise infra.** No Kubernetes / Prometheus / hosted control plane
  (AI-Agents-Orchestrator's lane). Local-first is the differentiator, not a
  limitation to "fix".
- **The agent run-monitor is not a kanban.** P6's run view shows agent-run
  status (queued / running / awaiting-review / done); it is not a task
  tracker for human todos (that's the PM anti-goal above).

When in doubt, reread CLAUDE.md "Scope boundary" section.
