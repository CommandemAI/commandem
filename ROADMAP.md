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

**P2. Worktree isolation for the unattended runtime. FIRST CUT SHIPPED.**
`runner` / `autopilot` / `ask --execute` mutate the live working dir -- the
denylist is a best-effort floor, not a sandbox. The `internal/worktree`
package (Create / Commit / Diff / Stat / Remove / Discard, tested against a
real temp repo, incl. an isolation-holds assertion) runs the agent in a
throwaway `git worktree` on a fresh branch; the changes land on the branch,
which is left for review (`autopilot --worktree`: commit -> print
review/merge/discard). The local-first sandbox; the right-sized answer vs the
k8s sandboxes (agenttier / centaur / scion). Borrowed from agentbox /
parallel-code / Orca / crystal / vibe-tree / Fusion.
*Remaining:* wire it into `runner --auto-execute` + `ask --execute`, an
auto-merge convenience (clean-tree fast-path), and a menubar review/merge
surface (pairs with the existing diff pane). *The safety floor everything
unattended sits on.*

**P3. Verification-gated completion. SHIPPED (autopilot).** autopilot used to
stop on `AUTOPILOT_DONE` -- trusting the model's word. Add a `Verify` hook to
the pure loop (`autopilot --verify "<cmd>"`): when the model emits the
sentinel, the check runs; pass -> Reason "verified" + stop; fail -> the
(truncated) check output is fed back as the next prompt and the loop keeps
working, bounded by the turn/budget caps (a model that never passes can't loop
forever). `Outcome.VerifyFails` counts rejected "done"s. Runs in the run dir,
so it composes with `--worktree` -- the tests verify the *isolated branch*
before it's accepted. The quality bar the strong loop-runners share, borrowed
from kodo (architect + tester veto), Loki Mode ("completion council that can
veto done"), Bernstein ("verifies with tests"), AI-Agents-Orchestrator
(PM-gated completion). *Remaining:* a reviewer-agent gate (not just a shell
check) and wiring into the runner.

**P4. Cross-project memory. FIRST CUT SHIPPED.** The moat. `internal/memory`
is an append-only JSONL store (`memory.jsonl`) of lessons -- decisions /
mistakes / patterns / fixes -- recorded per project but RETRIEVABLE ACROSS
projects, the thing AI-Agents-Orchestrator's architecture *deliberately
forbids* ("multi-project isolation without cross-contamination"). `polaris
remember <pat> "<lesson>"` records; `polaris recall "<query>"` searches every
project (`recall` is always cross-project -- the moat -- so it takes no
`--project`, honoring the positional-scope convention). Retrieval is
deliberately lightweight (distinct-term overlap + a recency boost, no
embeddings/graph), per "start simple, grow only if retrieval quality demands
it." `memory.Search(query, project, limit)` keeps a project arg for P5's
per-project seeding. Tested incl. the cross-project-ranking assertion.
*Remaining:* auto-capture (record a lesson from a verified autopilot run / a
commit), and `.polarisignore` so seeded context can't leak secrets (a P5
dependency).

**P5. Session seeding + memory import. FIRST CUT SHIPPED.** Two halves, both
in: (a) `autopilot --seed` injects the relevant cross-project lessons
(`buildMemorySeed` -> `memory.Search` on the goal) into the turn-1 prompt --
*"you hit this same race in beacon; here's the fix"* -- agent-agnostic (it's
context injection at launch, not protocol-level). (b) `remember <pat> --import`
bootstraps the memory FROM your real history: it mines the project's existing
claude sessions (`claude.Sessions` + `claude.Transcript`) and runs an LLM
extraction pass (dry-run lists sessions / no spend; `--execute` calls the
model + stores the lessons), so the store isn't empty on day one. *Remaining:*
the state-aware half of seeding (failing checks / open PR injected alongside
the memory), default-on seeding once proven, seeding `open --agent` (needs
per-agent injection), and `.polarisignore` so neither seeding nor import can
surface a secret.

**P6. Run monitor + receipts. FIRST CUT SHIPPED.** `polaris queue --watch`
re-renders the agent queue every 2s until Ctrl-C -- the live run monitor, so
the overnight loop is watchable (each line enriched with elapsed + output
tokens). `internal/agents/receipt.go` persists a per-run **receipt** to
`receipts.jsonl` (capped): autopilot writes one on completion (reason, turns,
cost, duration, verify-fails, and the worktree branch + diffstat to review);
`polaris queue --receipts` lists them. Closes the loop -- P2/P3 produce
isolated, verified runs, and P6 makes them watchable + auditable. Borrowed
from kodo (live table + cost), agenttrace (cost/latency/failures), MartinLoop
("rollback evidence" -> the branch + diffstat), Dex ("inspectable run
receipts"). *Remaining:* wire receipts for the runner too (autopilot done),
the real-$ vs Max-quota cost split, and a menubar review surface.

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
