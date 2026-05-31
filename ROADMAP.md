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

When in doubt, reread CLAUDE.md "Scope boundary" section.
