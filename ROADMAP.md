# Commandem roadmap

Living document. The cobra command tree in `cmd/polaris/cobracmd.go`
is the authoritative command list (75+ verbs); this doc tracks
direction, not inventory.

## Current state (2026-07-02)

Commandem is a Go single-binary CLI (22K+ LOC, 27 packages) plus a
native macOS menubar + window app (Swift/SwiftUI, 11K LOC) and a
native iOS app (SwiftUI, v0.1). 430+ commits, 950+ tests, all passing.

**Core loop:** parallel source fan-out (git/gh/claude/vscode) ->
attention rules engine -> bucketed status -> dispatch back to tools.
Event-driven git watching (~1s latency), file-backed snapshot cache
(5s TTL), structured logging, daemon consolidation.

**Surfaces:** CLI, interactive TUI, macOS menubar + window, native
iOS app, installable PWA (mobile web dashboard), Web Push notifications
(no Apple Developer account required), MCP server (JSON-RPC 2.0),
Raycast extension, macOS Shortcuts (App Intents), Slack webhook,
Linear sync.

**Agent runtime:** queue + runner with safety guardrails (plan-only
default, non-overridable tool denylist, quota-gated, kill switch,
memory watchdog). AI features (brief-me, auto-triage, review) are
credit-gated (dry-run default, --execute to call Claude).

**On-device LLM:** Apple MLX provider for suggest/commit/testgap --
free, private, no quota. Falls back to local -> cloud when the
on-device model is unavailable.

**Developer tools:** cross-project git (diff/pull/stash/bisect),
time tracking, cost tracking, weekly digest, changelog generation,
dependency graph, project templates, notes, backup/restore, PR
review queue, health audit, HTTP monitoring, shell completions,
custom attention rules, project tags, archival, focus timer,
multi-machine sync (iCloud), plugin system.

**PM layer:** phase due dates + overdue flagging per project; roadmap
tab defaults in the second pane; per-project + per-pane tab persistence
across relaunches.

## Polish pass -- website + app (active, 2026-07-12)

A grounded polish sweep from a full audit of both surfaces. Verdict: both are
already well-built (the site is self-contained + mostly a11y-correct; the Mac
app has a real `AppTheme`/`StatusPalette`/`Motion`/`Space` system most panes
honor). These are the specific gaps, not a rebuild. Effort: (S)mall/(M)edium/(L)arge.

**NOW -- correctness & brand leaks -- SHIPPED (2026-07-12)**
_All four done: the polaris.toml->commandem.toml rename completed across visible
strings + create + detection paths (Go + Swift); the repo's own manifest renamed
(name "Commandem", commandem_check.sh) + registry re-registered; ~/Code softened
on the website CTA + the app Scan button; website copy nits fixed._

- **`polaris.toml` leak in the app** -- the detail banner, Monitor, Roadmap, and
  Add-Project panes still say "polaris.toml", and AddProjectDialog *scaffolds*
  the legacy filename. Fix strings -> `commandem.toml`, scaffold via
  `registry.ManifestName`. (S)
- **This repo's own manifest is stale** -- root `polaris.toml` (name = "Polaris",
  `polaris_check.sh`); rename to `commandem.toml` + `name = "Commandem"`, and fix
  the stale registry entry (it pointed at a dead pre-rename repo dir). (S)
- **`~/Code` framed as the standard** -- soften to "your projects folder" in the
  website CTA + the app's Scan button; keep `~/Code` as the CLI zero-config
  default. (S)
- **Website copy** -- em-dash in `<title>`/OG meta (literal `--` renders in the
  tab); reconcile the 4-vs-5 agent list; un-hardcode "Fifteen recipes". (S)

**NOW -- website accessibility & mobile -- SHIPPED** (incl. WebP: 880KB -> 164KB)

- **Light-mode accent fails WCAG AA** (#3b6ef5 ~= 4.1:1) -> darken to ~#2b57d4. (S)
- **Install pill clips under 360px** -- add max-width + inner scroll. (S)
- Gallery: define `--ok` per-theme (dark badge contrast); add a `<main>`
  landmark; give mobile nav a path to Recipes (the 760px rule hides it). (S-M)
- Convert the ~790KB of 2x PNGs to WebP/AVIF (~50% lighter). (M)

**NOW -- data-integrity bug (found WHILE capturing this roadmap) -- FIXED**

- **`commandem roadmap --add/--set` duplicated the entire roadmap on every
  edit.** The managed-block markers were renamed `polaris` -> `commandem`, but
  existing manifests still carry the legacy `# >>> polaris roadmap >>>` markers.
  `WritePhases` searched only for the *commandem* marker, didn't find it,
  APPENDED a fresh block instead of replacing, and `LoadManifest` then read
  `[[phase]]` from BOTH blocks -- so each add re-wrote the whole set again
  (observed 36 -> 258 from 6 adds). Every project with a pre-rename manifest was
  a landmine. FIXED (`internal/registry/manifest.go`): `stripManagedBlock` now
  recognizes + strips the legacy markers too, migrating the block to the
  commandem marker on first write; regression test in `phases_test.go`. (M)

**NEXT -- accessibility: color-blind-safe everywhere -- SHIPPED (Mac 11 files routed through StatusPalette; iOS gained a StatusPalette + toggle)**

- Mac: route diff add/remove + monitor-down + connection dots through
  `StatusPalette`; `DiscoverView` maps a severity string straight to `.red`. (M-L)
- iOS: add a shared status-color helper mirroring `StatusPalette` -- the phone
  has no color-blind-safe option at all. (M)

**NEXT -- brand personality: the mascot -- SHIPPED the core** (.worried/.proud now wired from run state; dead licensed bear removed; iOS mascot (AppKit->UIKit port) still open; waitingInput now has its own .curious face)

- **`.worried` (failed run) + `.proud` (verified-green) are drawn but never
  trigger** -- `BearMood` has no failed/verified case; wire them from run state
  so the documented "sad on failure / proud on verify" personality appears. (M)
- Give `waitingInput` a distinct expression (restore the "?" nuance). (S)
- iOS: add the robot mascot to the phone nav header. (M)
- Delete the dead *licensed* polar-bear asset + fix stale MascotFace comments. (S)

**NEXT -- renamed/moved-project resolution -- SHIPPED (the in-app "Locate..." repoint)**

- **Today:** `commandem doctor` flags a stale `working_dir` and tries to
  auto-suggest the new location by basename/prefix match
  (`COMMANDEM_PROJECT_PREFIXES`). It CANNOT resolve a full rename (e.g.
  `<old-name>-polaris` -> `scarcrux-commandem`, where the base word changed), and
  there is NO in-app repoint UI, so a stale project just sits broken.
- **Build:** flag renamed/missing projects in the app, and offer an interactive
  "Locate..." menu -- **Browse...** (NSOpenPanel folder picker) + a **Paste
  path...** option -- writing the corrected `working_dir` back to the registry. (M)

**LATER -- consistency tail**

- Empty states: ActivityFeed + RoadmapView + 4 panes -> `ContentUnavailableCompat`. (M)
- Snap the 49 off-scale `padding(10)` sites to `Space` tokens. (S)
- Website minor: apple-touch-icon, robots.txt, `color-scheme` meta. (`03-detail.png`
  was dropped -- Mission m-914cd4b5, 2026-10-21: unreferenced from any
  gallery/*.html page and its only render path showed a permanent
  "Connecting..." state with no source capture left to regenerate it from.) (S)

**LATER -- iOS brand parity**

- **iOS mascot (decided: PORT, not pre-render).** `MascotFace.draw()` is ~95%
  cross-platform Core Graphics; only the wrapper is AppKit (`NSImage(size:flipped:)`
  -> `UIGraphicsImageRenderer`, `NSColor` -> `UIColor`, the `cgContext` accessor).
  Extract it into ONE shared, `#if canImport(UIKit)`-typealiased file compiled
  into BOTH the menubar + ios targets (single source of truth -- avoids a third,
  binary, drift-prone copy the way a pre-render would). Then iOS gets the same
  mood-keyed faces the Mac Dock wears. The one real gotcha: AppKit's
  `flipped:false` context is y-up but `UIGraphicsImageRenderer` is y-down, so the
  y-up geometry needs a single flip transform on iOS. A few hours, mostly
  mechanical. (M) [Pre-render was rejected: only wins for a static one-face brand
  mark, and re-committing PNGs on every geometry tweak invites silent drift.]
- iOS theme system: accent/appearance picker + spacing tokens + reduce-motion
  gate, to bring the phone to Mac parity. (L)

## v1.1 -- shipped

All six planned items shipped. Also shipped several unplanned items
this cycle (noted below).

1. **Smarter attention decay.** Auto-snooze projects that stay in
   attention >24h without interaction. Configurable via
   `commandem prefs set attention_decay_hours`. Done.

2. **Project groups in the menubar.** Tag-based sidebar grouping
   with collapsible sections. The Status/Tags toggle is in the
   sidebar picker. Done.

3. **Digest email/push.** `commandem digest --send ntfy|email`
   delivers the weekly summary via SMTP or ntfy.sh. Done.

4. **Focus integration with notifications.** Non-focused project
   notifications suppressed when `commandem focus` is active. Done.

5. **Plugin marketplace / examples.** Five example plugins shipped
   in `examples/plugins/`: polaris-deploy, polaris-lint-all,
   polaris-pr-create, polaris-clean, polaris-standup. Done.

6. **Offline mode.** Graceful gh/claude degradation when unreachable.
   Stale cache served; clean "offline" footer. Done.

**Also shipped this cycle (not on the v1.1 list):**

- **Native iOS app.** SwiftUI client of the HTTP API (v0.1): status,
  attention buckets, per-project detail, dispatch.
- **Web Push notifications.** Attention alerts to the phone; no Apple
  Developer account required. VAPID keys; subscription management.
- **Installable PWA.** Mobile web dashboard is now installable
  (iOS 16.4+ and Android).
- **On-device LLM.** Apple MLX generation provider for suggest /
  commit / testgap. Free, private, no quota. Auto-falls-back to
  local -> cloud.
- **Chat message suggestions.** `commandem suggest` proposes the next
  chat message from tracked conversation history.
- **PM phase dates.** Phase due dates + overdue flagging per project;
  roadmap tab as the default second pane.
- **UI persistence.** Per-project, per-pane tab selection and
  second-pane session persist across relaunches.
- **Open with Pathem.** The project row context menu gains an "Open
  with Pathem" item that opens the working_dir in the Pathem file
  manager, shown only when Pathem is installed (detected by bundle id
  `com.scarcrux.pathem` via LaunchServices). Backed by `commandem open
  <project> --pathem` (a new sibling of `--code` / `--terminal`, launched
  by bundle id so it resolves wherever Pathem lives).

## Later (v1.2+)

Larger efforts that need design discussion or external triggers.

7. **Screen time integration.** Correlate macOS per-app usage
   (VS Code, Terminal) with project focus via the DeviceActivity
   framework. Simpler alternative: use the existing VS Code focus
   data + focus.json sessions as a proxy. Build when the existing
   time tracking proves insufficient.

8. **Team dashboard.** Shared web view where team members push their
   commandem state to a central server. "Who's working on what, what's
   blocked, who has PRs waiting." Requires a server component
   (breaks local-first). Build as a separate service consuming
   `commandem status --json` via the webhook receiver or scheduled push.

9. **Agent file family propagation.** `commandem brief` already writes
   CLAUDE.md managed blocks. Extending to propagate `.claude/agents/`
   personas and MCP server configs across projects is the same shape.
   Gated on: (a) format stabilization (VS Code's agent customization
   keys still ship Preview-flagged), (b) actual adoption in tracked
   projects.

10. **VS Code Agents window integration.** If VS Code ships a
    documented Agents-window API or extension point, evaluate a
    commandem observer/dispatcher integration (never reimplementation,
    never undocumented-format reverse-engineering). Until then, the
    existing `vscode` focus source is sufficient.

11. **Cross-machine registry sync.** `commandem sync-state` handles
    preferences/notes/history via iCloud. The registry (projects/)
    is machine-specific (different working_dir paths). A registry
    merge that maps paths per-machine would enable true multi-machine
    project awareness.

12. **Homebrew tap.** `brew install scarcrux/tap/polaris` for
    non-Go users. A tap is just a GitHub repo with a Formula
    pointing at the release binary. Build when user demand justifies
    maintaining the tap.

## Next milestone (v2 completion)

The v2 P1-P6 items each have a first cut shipped but several have
meaningful remaining work. Recommended execution order (each item
unblocks or improves the next):

1. **`.polarisignore`. DONE.** Gates sensitive paths out of the coderag
   index and session-import ingestion. Patterns without `/` match the
   basename anywhere in the tree (gitignore semantics); patterns with `/`
   are anchored to the root. Enforced in `coderag.gather()` and
   `importFromSessions()`. P4 auto-capture and P5 default-on seeding are
   now safe to enable.

2. **P2: wire `--worktree` into `runner` and `ask`. DONE.** Both verbs
   now accept `--worktree`; each run is isolated in a throwaway git
   branch, same as autopilot. `AgentRun.WorktreeBranch` persists the
   branch name so `commandem queue` can show the review target. Failure
   paths call `wt.Discard()` rather than leaking branches.

3. **P4: auto-capture. DONE.** `autoCapture` fires when an autopilot run
   completes with `out.Reason == "verified"` (no LLM call; template-based
   lesson from goal + verify cmd + last model text). `commandem post-commit`
   new verb captures a lesson from the most recent git commit (CWD-to-registry
   match; `--install` wires a `.git/hooks/post-commit` script). Source tags:
   `"autopilot"` and `"commit:<sha>"` respectively.

4. **P5: state-aware seeding. DONE.** `buildStateSeed` reads failing health
   findings (health.json, no re-run) and open PRs (snapshot cache, no gh call)
   for the target project. Combined seed: state + cross-project memory + goal.
   `autopilot --seed` flipped to default true; `ask` gains `--seed` (default
   true). A run with nothing notable produces no prefix change.

5. **P3: wire `--verify` into the runner. DONE.** `runner --verify <cmd>`
   is a global gate: after every auto-executed task, the check runs in the
   run dir; non-zero marks the run Failed. `enqueue --verify` stores a
   per-task `VerifyCmd` (takes precedence over the global flag). Embedded
   in the launchd plist on `--install`. Reviewer-agent gate deferred.

6. **P6: runner receipts. DONE.** `AppendReceipt` fires after every
   auto-executed task -- reason "done" / "error" / "verify-failed",
   duration, and branch+diffstat when `--worktree` is set. Also fixed the
   P2 `WorktreeBranch` bug (was storing diffstat instead of branch name).
   `agents.Execute/Plan/Run` now thread real cost from `runClaudeTurn` up
   through the call chain; `printReceipts` shows "Max plan" when cost is
   zero (no API-key session). `ReceiptsView` in the menubar app lists all
   finished receipts with project, reason (color-coded), cost, duration,
   and branch; wired via palette, ellipsis menu, and `.sheet`.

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
scheduler" as their *own* limitations. Those are commandem's two structural
advantages (the registry + attention layer; the runner/autopilot/launchd).

**The thesis: don't compete on agent ENGINE, compete on the APPROACH around
it.** commandem embeds the actual `claude` CLI (and, via P1, codex/gemini), so
it has no engine deficit -- it runs the same best-in-class agents as Warp and
Cursor. The differentiation is the conductor layer: cross-project, unattended,
verification-gated, memory-informed. The one-line product:

> The overnight cross-project conductor -- drains your agent queue while you
> sleep, each task isolated, verified, and informed by what you learned in
> every other repo; you wake to a triaged diff.

Each piece below is borrowable from a proven project; the *combination*,
pointed across projects, is what none of them can assemble without first
becoming commandem. Ordered by dependency (each builds on the prior).

**P1. Multi-agent dispatch (`--agent`). SHIPPED.** Generalized "the agent"
from hardcoded-claude to a routed, per-project choice: the `internal/agentcli`
registry (claude / codex / gemini / copilot / aider, detected via LookPath
like the `eval` providers); `commandem open <pat> --agent codex`;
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
*Remaining:* none. Auto-merge (`autopilot --auto-merge`) and menubar merge
controls (`BranchReviewDialog` Merge/Discard buttons) shipped.
*The safety floor everything unattended sits on.*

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
(PM-gated completion). *Remaining:* none. Reviewer-agent gate shipped as `autopilot
--reviewer-prompt`: a second LLM pass after the model signals done; must reply
YES or the rejection is fed back and the loop continues (bounded by caps).

**P4. Cross-project memory. FIRST CUT SHIPPED.** The moat. `internal/memory`
is an append-only JSONL store (`memory.jsonl`) of lessons -- decisions /
mistakes / patterns / fixes -- recorded per project but RETRIEVABLE ACROSS
projects, the thing AI-Agents-Orchestrator's architecture *deliberately
forbids* ("multi-project isolation without cross-contamination"). `commandem
remember <pat> "<lesson>"` records; `commandem recall "<query>"` searches every
project (`recall` is always cross-project -- the moat -- so it takes no
`--project`, honoring the positional-scope convention). Retrieval is
deliberately lightweight (distinct-term overlap + a recency boost, no
embeddings/graph), per "start simple, grow only if retrieval quality demands
it." `memory.Search(query, project, limit)` keeps a project arg for P5's
per-project seeding. Tested incl. the cross-project-ranking assertion.
*Remaining:* none. Auto-capture (autopilot verified + commit hook) shipped in P4.

**P5. Session seeding + memory import. FIRST CUT SHIPPED.** Two halves, both
in: (a) `autopilot --seed` injects the relevant cross-project lessons
(`buildMemorySeed` -> `memory.Search` on the goal) into the turn-1 prompt --
*"you hit this same race in beacon; here's the fix"* -- agent-agnostic (it's
context injection at launch, not protocol-level). (b) `remember <pat> --import`
bootstraps the memory FROM your real history: it mines the project's existing
claude sessions (`claude.Sessions` + `claude.Transcript`) and runs an LLM
extraction pass (dry-run lists sessions / no spend; `--execute` calls the
model + stores the lessons), so the store isn't empty on day one. *Remaining:* seeding `open --agent` launches (deferred; lower priority than
the runtime items below). State-aware seeding and default-on shipped in the
"Next milestone" P5 item.

**P6. Run monitor + receipts. FIRST CUT SHIPPED.** `commandem queue --watch`
re-renders the agent queue every 2s until Ctrl-C -- the live run monitor, so
the overnight loop is watchable (each line enriched with elapsed + output
tokens). `internal/agents/receipt.go` persists a per-run **receipt** to
`receipts.jsonl` (capped): autopilot writes one on completion (reason, turns,
cost, duration, verify-fails, and the worktree branch + diffstat to review);
`commandem queue --receipts` lists them. Closes the loop -- P2/P3 produce
isolated, verified runs, and P6 makes them watchable + auditable. Borrowed
from kodo (live table + cost), agenttrace (cost/latency/failures), MartinLoop
("rollback evidence" -> the branch + diffstat), Dex ("inspectable run
receipts"). *Remaining:* real-$ vs Max-quota cost split (agents.Execute doesn't
surface cost; would require a wrapper change or post-run telemetry read);
a menubar receipt/review panel (the web queue view exists; no menubar panel
yet). Runner receipts shipped as the "Next milestone" P6 item.

**Supporting borrows (slot in alongside):**

- **`.polarisignore` for sensitive files. DONE.** (borrow: DvalinCode's
  `.dvalincodeignore`). Gitignore-style patterns gate the coderag index and
  session-import ingestion; basename patterns match anywhere in the tree.
- **Cloud -> local fallback. DONE.** Offline mode now serves stale cache
  and degrades cleanly when gh/claude are unreachable. The `local` provider
  also acts as a cost-free fallback for AI features.
- **Issue / failing-check -> agent task. DONE.** (borrow: sortie). `commandem
  issue <pattern> <number>` fetches title+body via `gh issue view` and
  enqueues an AgentRun; `--check <run-id>` fetches a failing GitHub Actions
  run (failed job names included) instead. Flags mirror `enqueue`:
  `--mode`, `--model`, `--effort`, `--verify`, `--force`.
- **Vim keybindings. DONE.** j/k/g/G navigation already shipped in the TUI
  (bubbletea Model); the chat compositor uses macOS system bindings.

**Already shipped this cycle (not on the list):** the multi-provider `eval`
layer + `local` provider + `eval --check` switch-safety; the real interactive
terminal (multi-session, persistent); app-wide theming + accessibility;
Claude-chat parity (interrupt / fork / rewind / regenerate / export / @-file +
inline-/ completion). The CLI/chat-surface borrows from the meta-analysis
(TUI, slash commands, session resume, streaming, cost, headless/JSON, MCP,
plugins) were already present -- P1-P6 are where the genuine gaps are.

## Absorb the vendor surfaces (route, never rebuild) -- 2026-07

Anthropic shipped **Cowork** (web + phone task handoff) and **Claude Design**
(design/prototype tool, research preview). Per the positioning thesis in
CLAUDE.md: each new vendor surface is one more place your work lives, i.e. MORE
of the fragmentation Commandem exists to solve. So ABSORB them as execution
surfaces / providers -- do not compete with them, and do not rebuild them.

- **Generalize `internal/fleet` from "Outpost nodes" -> "EXECUTION SURFACES".**
  Phase 3's fleet aggregation (read-only HTTP pull of remote runs, folded into
  `queue`, namespaced `<surface>:<id>`, offline-tolerant) is the centerpiece
  pattern, not a side feature. Any place work runs -- local, an Outpost node, a
  cloud task -- folds into ONE queue + ONE attention view. Rename/reframe
  accordingly. (M)

- **Cowork -> a fleet source.** GATED on whether Anthropic exposes a task
  list/status API. If yes: an `internal/sources/cowork` (or literally a fleet
  entry) folds Cowork tasks into `commandem queue` next to local + Outpost runs;
  cancel-through maps onto the existing kill-through. The menubar + iOS inherit
  it for free (they read the local CLI). If there's NO API, we still get level-1
  integration for FREE: a Cowork task that lands as a PR already shows up via the
  existing `gh` source in the attention bucket + `review --pr N`. Check that
  first -- it may be most of the value. (M, gated)

- **Claude Design -> a second provider on the `design` MCP rung.** It ships as a
  REMOTE MCP server (`https://api.anthropic.com/v1/design/mcp`) -- the exact seam
  `commandem design` already uses for Figma's remote MCP (wire it into the repo's
  `.mcp.json`, one-time OAuth via `/mcp`, then stage the implement-this task
  plan-only). So this is a near drop-in second provider, and the loop already
  closes: `analyze --against` gives the MATCHES/CLOSE/DIVERGES verdict and
  `verify-visual` screenshots the live render and stages the gaps. Claude Design
  ingests your real design system, so we'd get design-system-AWARE implementation
  verification nearly free. NB it's a research preview -- treat the MCP surface
  like the Figma contract (pinned, re-verified on upgrade), not a stable API. (S-M)

- **Do NOT build: dispatch-to-Cowork.** Launching Cowork tasks FROM Commandem
  cuts against the sovereignty thesis (ships your work to Anthropic's cloud), and
  if you wanted cloud handoff you'd just open Cowork. Absorb its OUTPUT; don't
  become its launcher.

## Privacy honesty (trust is the product) -- 2026-07

We were claiming "your data never leaves your machine" on the website. That is
FALSE -- frontier models run in the provider's cloud; code obviously leaves.
Corrected to the claim we can actually defend: **Commandem never sees your code**
(no backend, no accounts, no telemetry; registry/chats/memory on your disk; you
talk to the provider DIRECTLY with your own credentials -- no middleman). For a
product whose entire pitch is trust, getting caught overclaiming here would be
fatal, and a power dev WOULD catch it.

The uncomfortable fact we now state plainly (README "Privacy"): since 2025-08-28
Anthropic trains on Free/Pro/**Max** accounts **by default**, and that INCLUDES
Claude Code from those accounts (5-year retention; 30 days if opted out). Our own
Outpost uses `CLAUDE_CODE_OAUTH_TOKEN` = a Max subscription = consumer terms =
trained on unless the user opted out. `ANTHROPIC_API_KEY` = commercial terms = not
trained on by default. Commandem CANNOT enforce this (it's an account-level toggle
at claude.ai); we can only surface it.

- **Surface the auth-mode privacy tradeoff in `doctor`. -- SHIPPED (2026-07-14)** `claudeauth.go` ALREADY
  distinguishes the credential kind (`claudeAuthCredential()` -> "oauth" |
  "api_key"). So `commandem doctor` (and the node's startup warning) can tell you:
  "You're on a SUBSCRIPTION token -- Anthropic trains on this by default unless you
  opted out at claude.ai/settings/data-privacy-controls. An API key uses commercial
  terms (no training)." Telling a user an uncomfortable truth about their own
  provider is exactly the trust the product sells -- and no competitor does it. (S)

## Competitive read: goose (Block) -- and what it actually teaches -- 2026-07

goose is an OSS general-purpose agent (Block; Agentic AI Foundation; Rust;
desktop+CLI+API; 70+ MCP extensions; 15+ providers; sandbox + tool permissions +
prompt-injection detection). Run it through THE POWER-USER TEST (CLAUDE.md): it is
SINGULAR, REACTIVE and session-scoped -- it cannot tell you which of your 44 repos
needs you. **So it is not a competitor to the layer above; it is a candidate
AGENT.** Trying to "crush" it would abandon our own thesis to fight one rung below
where we live.

**The real lesson is distribution, not product.** goose is known because Block
backs it, it's cross-platform, it has a five-word pitch, and -- decisively -- **it
is public and we are not.** Technically superior and invisible is just invisible.

- **SHIP PUBLICLY. This is the #1 item in the entire project.** Nothing else on any
  list matters while the repo is private. (Blocked only on rotating the
  GOOGLE_AI_STUDIO_API_KEY -- see the OSS-release memory.) (S, but blocking)
- **`--agent goose`.** Absorb it per route-never-rebuild, exactly like
  claude/codex/gemini/aider. Cheap and on-thesis. (S)
- **The "70+ extensions" advantage is already NEUTRALIZED** by `commandem mcp add`
  (shipped 2026-07-14): those extensions ARE MCP servers, and every agent we
  dispatch speaks MCP natively, so we hand the agent the whole commons in one verb
  without reimplementing a single integration. DONE.
- **Prompt-injection detection -- a REAL hole we have.** The denylist floor stops an
  agent from EXFILTRATING; it does nothing to stop one being CONVINCED. And we have
  a live vector: `commandem issue` turns a GitHub issue BODY into a queued AgentRun,
  and `review --pr` feeds PR diffs to an agent -- i.e. **untrusted third-party text
  becoming an unattended agent task, with no human watching.** Scan that content
  before it reaches the agent. (M)
- **Cross-platform: macOS + LINUX, CLI-first. Windows stays out.** The binary ALREADY
  cross-compiles clean for Linux (verified), and the Outpost node already RUNS on
  Linux. The port surface is small and greenfield (no build tags exist yet): split
  `internal/actions` open (osascript -> xdg-open), `notify.go` (-> notify-send),
  `internal/launchd` (-> systemd), the vscode source path; skip iCloud/syncstate on
  Linux. The Swift menubar is NOT ported and does not need to be -- "the CLI is the
  product; the GUI is a view", and Linux already has `commandem ui` (bubbletea TUI,
  SSH-friendly) + `commandem web`. A Linux dev living in tmux arguably WANTS the TUI
  over a menubar. **This is the OSS-contributor unlock** (contributors run Linux --
  the actual thing goose has that we don't). (1-2 days)
- Naming collision worth knowing: goose also calls its YAML workflows "Recipes".

## Dogfooding (develop commandem inside commandem) -- LIVE 2026-07-14

The daemon is installed (`commandem daemon --install --notify`), so periodic checks
+ the attention watcher actually run. `commandem status` now reports the repo as
`OK (3 checks)` and sees this very session. The loop is real: checks -> attention ->
dispatch. Undo with `commandem daemon --uninstall`.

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
- Beacon stays a sensor; commandem does not rebuild its alerter role.

Agent-orchestration guardrails (from the v2 meta-analysis):

- **Dispatch, don't reimplement.** Shell each provider's native agentic CLI
  (claude / codex / gemini); never reimplement a provider's stream protocol or
  tool-use loop. The interactive chat + the unattended runtime stay
  Claude-protocol-bound by design (claude stream-json + the PreToolUse hook).
- **No agent swarms.** No agent-to-agent messaging, mailboxes, or
  shogun/karo hierarchies (hcom / shire / multi-agent-shogun). commandem
  coordinates *human* work across projects; an autonomous self-messaging
  swarm is a different, hairier product.
- **No benchmark-chasing.** Don't compete on SWE-bench / agent-engine quality
  -- commandem rents the best engines. The fight is the approach (cross-project,
  unattended, verified, memory-informed), not the model.
- **No enterprise infra.** No Kubernetes / Prometheus / hosted control plane
  (AI-Agents-Orchestrator's lane). Local-first is the differentiator, not a
  limitation to "fix".
- **The agent run-monitor is not a kanban.** P6's run view shows agent-run
  status (queued / running / awaiting-review / done); it is not a task
  tracker for human todos (that's the PM anti-goal above).

When in doubt, reread CLAUDE.md "Scope boundary" section.
