# Changelog

All notable changes to Commandem are documented here. Versions follow semver tags.

## [1.0.0-beta.3] - 2026-12-12

The third beta. It keeps development fixtures and build-machine paths out of the
release app, declares which agent CLI versions a build supports, and fixes two
Claude CLI problems. Updates are ordered by build number, so beta 3 updates
beta 2 without any extra step.

### Fixes you will notice

- The macOS release app leaves out development fixtures and strips
  build-machine home paths. Sample data used in development is now fictional.
- Each build declares which agent CLI versions it supports. Run `commandem clis`
  to see whether your installed version is supported, newer than the declared
  versions, or unverified. Commandem holds back automatic updates to versions
  outside the supported set, and `commandem doctor` can flag compatibility
  issues from its last recorded version check.
- Commandem handles Claude CLI 2.1.346's account-switch flag when resuming a
  chat, and it detects stalled turns even when Claude keeps sending heartbeat
  messages.
- Claude authentication failures are recognized as sign-in errors, so you know
  when to sign in again.
- The public repository includes only explicitly approved files and filters
  private details from included content.

## [1.0.0-beta.2] - 2026-12-11

The second beta. It fixes two crashes that hit during testing, speeds up the
Bridge, the Inbox and Reviews, and tightens how approvals behave. Updates are
ordered by build number, so beta 2 updates beta 1 without any extra step.

### Fixes you will notice

- Fixed a crash that could close the app when you opened a session in Review.
  A session found under two accounts no longer breaks the session graph.
- Fixed chat panes rebuilding themselves over and over while another tab was
  selected, which could freeze the app and, in the worst case, crash it.
- Choosing an option chip and pressing Return now records the choice that was
  actually sent, and an answer you did not send is never recorded.
- Clicking a Guard member on the Bridge now always opens its chat tab or its
  details, where before some clicks did nothing.
- The Admiral chat now runs as the Admiral, with its tools and connections
  intact.

### Faster

- The Bridge paints each section as soon as its data arrives instead of
  waiting for all of it. When a refresh fails it says so on that section and
  keeps the last good list.
- Reviews load faster because the review and assignment reads now overlap.
- The All Projects Inbox no longer fetches pull requests on every refresh. It
  refreshes review rows every five minutes and keeps the last ones in between.
- The usage label on Home no longer shows an out-of-date number after a failed
  read; it says the number is stale and prefers the freshest tight limit.

### Approvals and safety

- Built-in safety checks no longer raise approval cards outside Ask mode. Rules
  you set yourself still ask, and denied actions stay denied.
- When an agent runs git reset or git push inside its own workbench, the
  disclosure is now precise about where the command resolves, and a command
  that points anywhere else still asks.
- Codex approval cards list their reasons in a steady order and show which
  branch raised them.

### Download and install

- Beta 2 comes as a signed, notarized disk image, and the disk image is the
  download: open it and drag Commandem to Applications. The ZIP on the release
  page is used by in-app updates.
- The first run offers to install the command-line tool, and Settings tells you
  when the `commandem` on your PATH is not the one bundled with the app.

### Phones and servers

- iOS: a Your steps list on Needs you, with option chips and Done.
- Android: answer tool approvals in a chat and steer a running turn with a short
  correction.
- `commandem node` can serve HTTPS with a pinned certificate, an ACME
  certificate or behind a proxy.

### New and optional

- A local log of the choices you make, so Commandem can learn from them. It
  stays on your Mac. `commandem decision forget` removes entries, and chats in
  incognito or strict privacy mode record nothing.
- An optional private store for roadmap files, off by default. Nothing moves
  until you run `commandem roadmap migrate-store`.

### Known limits

- This is still a beta for Apple silicon Macs on macOS 14 or later.
- Pasting an image together with text into the chat composer is not fixed in
  this beta.
- The Windows build uses the MSIX version 1.0.2.0 for this beta.
- Provider quirks and platform limits are listed in `docs/known-limitations.md`.

### Release notes for the update prompt

Commandem 1.0.0 beta 2. Fixes two crashes (opening a session in Review, and
chat panes rebuilding while another tab is selected), speeds up the Bridge,
Inbox and Reviews, and makes approvals more predictable. It now also comes as
a signed disk image, which is now the download. This is a beta: report problems through the downloads
page.

---

## [1.0.0-beta.1] - Unreleased (draft, 2026-11-19)

The first public beta, numbered 1.0.0-beta.1 (the owner's 2026-12-02 decision;
updates are ordered by build number, not by this name, so it still updates
an installed 1.1.0). It is a large step: about 10,000 commits
landed since 1.1.0, and this list names only what you can see or feel. It is a
beta, so expect rough edges; the limits are listed at the end.

### Chat

- Chat is now the main way to work. Pick a project, pick an agent (Claude,
  Codex, Gemini, Antigravity or a local model) and talk to it. Every agent
  gets the same chat behavior, including option chips for choices.
- The chat transcript is now one scrolling document, which fixes the freezes
  that long conversations used to cause.
- Resume where you left off: choose what "latest" means, rewind or fork from an
  earlier message, mention files with `@`, and use `/` for commands.
- Search across your Claude, Codex and Gemini conversations.
- If a reply is cut off by a usage limit, Commandem can resume it once your
  quota comes back, and tells you which chats are on an account at its limit.
- Regenerate was removed from chat. Editing an earlier message still rewinds.
- Chats can start on an isolated named account for each supported agent, with
  sign-in inside the app.

### Plan

- Missions are the unit of work. A Mission shows its spec, tasks, the agent
  work behind it, issues and evidence, so "done" always says how it is known.
- Queued work can carry a check. A finished run says verified, failed or
  unverified, and receipts record the check that ran and its outcome.
- `commandem debrief <run-id>` joins a run's receipt, branch, check and Mission
  in one read-only report.
- Optional two-way sync between roadmap Missions and GitHub Issues.
- A weekly review pane for what you committed to and what shipped.

### Bridge and Inbox

- The Bridge is one live screen for running work and health. The "waiting"
  tile is now Decisions on macOS (`e68a1d2e9`), web (`e94f06045`), iOS
  (`558b5482b`) and Android (`595bc9ae5`), and the attention bucket is named
  Needs you in the shared vocabulary (`7c0a1790e`, `3f2a97b5f`).
- A project's Checks tab shows the newest real result from the check, nightly,
  pre-push and slot-run gates, names the source, and marks results older than 7
  days Stale instead of passing (`aba69126a`); the nightly now runs
  `commandem check` (`c090b1528`). The Output tab shows an empty state instead
  of raw CLI errors for a project without a log (`356d52224`) and accepts a
  `~`-prefixed `log_glob` (`254058759`).
- Inbox, Notifications and Approvals are now one Inbox, ordered by risk.
- `commandem status` shows what needs you across every registered project, and
  `commandem stalled` lists sessions that stopped making progress.
- Cost and usage for each account, across your Fleet, without opening each tool.

### Approvals and safety

- Approval cards show the agent's plan and a preview of the change. Approvals
  that expired stay visible and open the exact chat tab they came from.
- Live Antigravity approvals now appear in chat.
- An editable guardrail floor: every block is a decision you can override, and
  every lift of a limit is disclosed when a run starts.
- `autopilot --sandbox` and each agent's own sandbox are the real boundary for
  unattended work. The command deny list is best effort only.
- `commandem privacy show|scan|evaluate` checks project context and provider
  data-use posture before anything leaves your machine; unknown providers read
  as unknown, never as safe.
- Secret and identity checks run before commits and before any export.

### Platforms

- macOS app (Apple silicon), packaged and notarized, with in-app updates
  through Sparkle. Everything runs on your Mac and never needs root.
- iOS app and a web client for approvals, chat and roadmap on the go. iOS,
  Android and the web client share one tab bar from one contract: Needs you,
  Chats, Fleet and Bridge (contract `305300b5c`; iOS `325200832`, `eab670ec5`;
  Android `410cbf1f1`, `5d8b658c4`, `89c29169f`; web `390d39327`, `c0d1485cf`).
  Needs you acts in place: Approve, Deny, Stop, Open, Ack and Snooze inline on
  iOS (`299485c15`) and web (`b9fbebdae`), and Android merges approvals,
  attention and inbox into it (`a1c552314`).
- Team mode (`commandem server --mode team`) ships labeled as beta. Its
  sign-in and device code went through a security review and the findings were
  fixed, but the fixes are not independently reviewed. Review findings F1 to F9
  (`61d77ccd6`) and N1 to N6 (`19efbc157`); devices are confirmed by a typed
  code and can be self-revoked (`f47b52223`); device keys end with their
  account binding (`57fc40dff`); pending enrollments are capped per address
  (`b02fd279c`); unsigned device requests are refused before the body is read
  (`3bcead422`); only the workspace owner stores the recovery kit (`00714af1c`);
  cross-site confirm requests no longer count as wrong codes (`ab6223432`);
  legacy and config-admin devices tie to the account (`076b08e4c`); revoking a
  person's devices is one critical section (`eba4d175d`). The server names its
  mode at startup (`b16660475`), and the known-issues entry discloses the
  unreviewed code (`fab317d04`).
- Release gates that activate the app run in a headless Tart VM, never on your
  desktop: `make live-snapshots-vm` with controls that must fail (`25d665ae2`),
  and `swift-test-batch-vm`, `soak-vm` and the packaged-app install check
  (`5550ca831`). Host runs refuse or skip loudly. VM owners are recorded and
  dead ones reported (`6cb139e41`).
- Linux and Windows command-line builds exist but are not certified.

### Added in the final week before the beta

**Agents**
- Grok and Muse are available as preview agents, with a model picker and named
  accounts for Grok. The ACP presets for OpenCode, Copilot and Cursor are
  preview too. ACP approval replies now reach the right chat.
- The Gemini and Antigravity gaps were closed: auto-continue, a model catalog
  and usage. Gemini replays keep their recorded timestamps, and Antigravity
  Full access handles heredoc and Python commands without false cards.

**Squadrons and Probes**
- Squadrons: a recorded group of agent lanes on one job, with
  `commandem squadron new|join|beat|leave|ls|show|stop|close|handoff` and a
  Squadron section on the Bridge. `handoff` moves the coordinator role so the
  Lookout follows the current coordinator (`cfd037b07`); `show` adds
  `current_coordinator` (`24c55761d`), and records with handoffs are stamped v4
  so older writers refuse them (`db7ebaae0`). Agent runs and plugins cannot
  call it.
- Probes: the things Commandem does on its own to keep a chat moving are now
  named and capped. New kinds are an idle nudge and a retry for transient
  errors, next to restart-continue, stuck-turn recovery and limit-reset resume.

**Workbenches and credentials**
- `commandem announce name prune [--apply]` frees `@name`s held by tabs of
  unregistered projects (dry run by default; hand-set names are protected), so
  new chat tabs get a name again (`560b243b1`).
- A `[workbench]` section in `commandem.toml` sets ports, setup and teardown
  scripts, and ignored files to copy into each new workbench.
- Credential grants can be limited to one agent and given an expiry, with an
  audit verb and an Activity section in Settings. Touch ID is offered only
  when its helper passes a self-check.

**Approvals and Bridge**
- Allow and Deny work straight from a notification, and "needs you" clears
  once you decide.
- The Bridge and Review have their own entry points, and the Bridge hides
  controls that cannot work yet.

**Marketplace**
- MCP catalog presets are pinned to exact versions. `<kind> link <slug>`
  prints an install link, and opening one shows a "Will install" review pane;
  nothing installs until you click.

**Site and project**
- The site moved to commandem.ai with a download section and contact
  addresses. Public links point at github.com/CommandemAI/commandem and the
  update feed defaults to GitHub Releases. Docs and install notes now start from
  the app download. A `FUNDING.yml` was added.
- The README was rewritten for the beta. Long-form material moved to
  `docs/measured-evidence.md`, `docs/overview-reference.md` and
  `docs/privacy.md`.

### Added since December 2

**Chat**
- Long chats manage their own length: Commandem compacts a chat at a work
  boundary, or restarts it with a short brief when a restart works better, and
  tells you which it did. A lane's chat can also be reloaded and resumed.
- The composer shows a compact usage gauge and context icon, and follows
  whether the agent accepts images before it allows them.
- Chat tabs shrink to icons before the strip scrolls. File has a Reopen Closed
  Tab item. Chat tables reflow when you resize the window.

**Review and Bridge**
- Review has a three-region diff pane, and `commandem diff --branch` shows a
  whole branch file by file.
- Each failed run on the Bridge has Open and Diff, and the list and its count
  now come from the same source.
- Alerts from the Admiral can be hidden, snoozed and restored from the row.

**Agents and accounts**
- A provider sign-in is called an Account everywhere, in the app and in CLI
  help. Profile now means only the agent identity card. Bots say Member and
  Tier on every client.
- You can set the Codex service tier per account. Antigravity Full access is
  labeled "Full auto (Preview)" and says what it allows.
- You can lift any default floor entry yourself; Full access stays walled.

**Squadrons and slots**
- `commandem squadron close` refuses while members are still running unless
  you pass `--force`, and members report events to the lead in one batched
  receipt.
- `commandem slot cancel` drops a stale queued or running job.

**Project**
- Commandem is now licensed under Apache-2.0 (it was MIT).
- First run names the next step in the first window, and says when git is
  missing.

### Since the last tester build (December 8 to 10)

**Chat**
- Chat tabs show friendly labels instead of raw addresses, and the tab search
  chip can sit on the left or right of the strip.
- When Claude retries after an API error, the chat shows the retry inline until
  it recovers. Each turn also shows what Claude blocked, and any MCP server
  that failed to start.
- Mission links in a chat open in a Mission window.
- The composer has an Ultracode keyword chip and a Review action in its menu.
- Approval cards fit narrow split panes. The pane header has a maximize button.
- A Claude chat can be given extra read-only folders, and the chat says so.

**Relaunch and resume**
- After a relaunch, interrupted Claude chats continue from their exact
  session, once per quit, and every chat that was skipped says why.
- The saved account is resolved before a chat pane starts, so a resumed chat
  uses the account you chose for that tab.

**Admiral's Guard**
- A standing squadron of members on duty has a roster card on the Bridge and a
  duty line in the strip. You can move between its members from the card, and
  the compact card fits at narrow widths.

**Bridge and Mission windows**
- The Admiral and the Bridge can pop out into their own windows.
- A Mission shows an evidence row, and Review has a clear empty state.
- The Mission status badge no longer runs into its number.

**Approvals and safety**
- Gemini in Default and Auto Edit modes judges protected names the way Full
  does, and your saved grants outrank the Gemini guarded deny list.
- Read-only command checks refuse process substitution and output flags.
- Chat agents can push through one validated `commandem push` verb. Push keys
  are hidden from sibling chats and every push is receipted.

**Settings and labels**
- Settings shows the Max effort label correctly. Gemini modes read Default,
  Auto Edit and YOLO. Guardrails are called Guardrails.
- The Grok row in Usage reads your weekly plan usage.

**Multi-agent**
- Grok is no longer labeled a preview agent.
- Squadron stop notes reach the right lane, and an in-process sub-agent no
  longer holds a squadron open or triggers false "never beat" alerts.
- Notes you send report whether they were queued, delivered or acted on, and
  name the colliding tabs when a name is ambiguous.

**Platforms**
- The web, iOS and Android clients carry the same vocabulary as the Mac app.

### Known issues in this tester build

Fuller list: `docs/known-limitations.md` (also published on the site).

- **First-run card focus ring.** With Full Keyboard Access on, a stray empty
  focus ring may appear on the first-run card. A fix is in progress.
- **Relaunch resumes once.** A relaunch resumes interrupted chats once per
  relaunch. If your account changed since you quit, you get a notice instead
  of a resume. Use the Continue chip on a tab that was left unfinished.
- **Long sessions.** A chat can stall after many chats are open (fix in
  progress). Close tabs you no longer use and relaunch. Changing the agent,
  Access mode or privacy during a reply can cut the reply off.
- **Admiral chat image paste.** Pasting an image into the Admiral composer may
  not attach it. A trace is filed under the "v1.0 public release" Mission. Drop
  the file onto the composer or use another chat tab.
- **Quit inventory false missing tab.** On quit, the inventory of open chats
  can list a tab as missing when it is still open. The tab itself is not lost;
  relaunch resumes it as usual. Treat that line as a false alarm for now.
- **Muse.** Muse can write inside the workspace without an approval card.
  Use it only where you can restore files.
- **Grok errors.** Usage-limit and sign-in errors read as generic lines.
- **Previews.** The Linux server and the web dashboard are a preview. The
  Linux test suite is only a partial check.
- **Clients held back.** The iOS, Android and web clients are held for the
  public release and are not part of this tester build.
- **Safety boundary.** The tool deny list is best effort. The sandbox, either
  `autopilot --sandbox` or an agent's own, is the real boundary.

### How to report a problem

- Send diagnostics from the app. This is the best first step for a chat that
  stalls, a relaunch that does not resume, or anything that looks wrong.
- Email support@commandem.ai with what you did, what you expected and what
  happened, plus your Commandem version.
- Or ask in the Discord at https://commandem.ai/discord.
- Security problems: security@commandem.ai only, never a public post.
- GitHub Issues and Discussions open once the repository is public. Until
  then, use the channels above.

### Removed or changed

- The CLI verbs `testgap`, `changelog`, `eval` and `verify-visual` were removed.
- Labels follow the new names: Fleet, Bridge, Outpost, Crew, Squadron and Log.
- The Outpost node (`commandem node`) now listens on this machine only (`127.0.0.1:7375`) by default, and the Docker compose file publishes it on the host's loopback. It serves plain HTTP. To reach it from another device, pass `--listen <tailnet address>:7375` (compose: `COMMANDEM_NODE_BIND`) or put `tailscale serve` in front of it; a node already reached from another machine needs this change when you upgrade.

### Known limits

- This is a beta. Unattended runs are only as safe as the sandbox you choose.
- A check that also passes on unchanged code proves little; write checks that
  fail first.
- Windows and Linux are not supported for run capture.
- Some animation tests fail intermittently in full local runs.
- Team mode ships labeled as beta; its late fixes lack an independent review.
- The VM gates are proven on macOS 27 only; a macOS 15 run hit a main-thread
  wedge and is not claimed.
- Provider quirks remain: Claude accounts with weekly-only limits behave
  differently, and some Gemini accounts are not eligible. See
  `docs/known-limitations.md`.

### Release notes for the update prompt

Commandem 1.0.0 beta 1. Chat is now the main screen, with the same behavior for
every agent. Missions show spec, tasks, work and evidence, and finished runs say
whether a check verified them. One Inbox for approvals and notifications, and a
Bridge for live work. This is a beta: report problems through the downloads
page.

---

## [Unreleased]

_Everything below has shipped to the running build but is not yet tagged.
Latest tag: **v1.1.0** (2026-05-31). The in-app "What's new" shows the version and
install timestamp of the build you are actually running, derived from the
bundle -- so it stays correct even when this heading lags._

---

> **Unreleased. No version has been chosen and no tag exists.** Counts below
> were measured at `5049bc6ac` (2026-11-12): 5,687 commits since v1.1.0
> (2026-05-31), of which 3,336 are feat/fix/perf/refactor and 977 are
> `docs(roadmap)` bookkeeping. The rest are docs, tests, research and merges.
> The tool-computed bump is a major one (`commandem release Commandem`), driven
> by three `!`-marked UI commits; it misses the four removed verbs below, which
> were not marked `!`. The choice of version belongs to the owner. Background
> and earlier analysis: `release-proposal-2026-10-12` (internal, not in this repo).

### Highlights by theme

- **Breaking and removed.** Four CLI verbs were removed on 2026-07-24 (`testgap`, `changelog`, `eval`, `verify-visual`; `scripts/gen-changelog.sh` now exists for changelog generation). Regenerate was removed from chat (Edit still rewinds). The document-style transcript is now the default chat renderer. The `@Observable` migration changed internal view-model plumbing.
- **Agents and runtime.** `autopilot --agent` and `nudge` work with non-Claude agents under their native sandboxes; an experimental Grok adapter and Grok sign-in; governed agent-to-agent messaging (`a2a`); `op` operations (plan, start, integrate) with gate checks; an independent evaluator for autopilot, and `stalled` to list stuck sessions.
- **Chat.** Document-transcript renderer (the fix for the most-frozen pane), refusal diagnostics, resume-pick, rewind and fork, @-file mentions and slash autocomplete, and conversation search across Claude, Codex and Gemini transcripts.
- **Fleet, planning and roadmap.** Inbox, Notifications and Approvals consolidated into one Inbox destination; theaters (cross-project groups) in operation routing; Missions | Campaigns tabs and a News tab in the roadmap pane; GitHub issue sync for roadmap Missions.
- **Accounts and profiles.** Isolated named accounts for Claude, Codex and Gemini; sign-in for each supported agent; `clis` health checkup across agent CLIs.
- **Collaboration, sync and import.** Notes and comments with filesystem collaboration sync, a Matrix provider-neutral chat lifecycle, and import from other agents' history.
- **Privacy and security.** `privacy show|scan|evaluate`, secret and identity release gates, hook-based `codescan` advisories, sandbox and egress-floor hardening.
- **Performance and stability.** Streaming-tail isolation, document-form diff, log, roadmap and history panes, and RenderWatch hang and stall diagnostics.
- **Platforms.** Windows cross-builds for amd64 and arm64 (`GOOS=windows go build ./...` passes, re-checked 2026-11-12); Windows runtime is not certified: a partial native Windows 11 ARM64 run (2026-10-15) passed several package suites and a version/projects/status smoke test, but many surfaces return explicit not-supported errors (see `docs/known-limitations.md`). An iOS app, a web client and Android groundwork are in the tree.
- **Toolchain.** The `toolchain` line moved to go1.27.4 to clear GO-2026-6809 (crypto/x509) and GO-2026-6859 (net/http).
- **Docs and site.** Website rebuild and gallery, plus many design and measurement documents.

Known limitations that ship with this release are in `docs/known-limitations.md`, including the unexplained intermittent full-run animation test failures (t-32ca8987) and the weekly-only Claude account behavior.

**Proposed appendix (not yet generated).** A full machine list at `docs/changelog-<version>-full.md`, produced from `commandem release Commandem --json` and filtered to feat, fix, perf and refactor only (excluding docs, test, merge, research, `docs(roadmap)` and research commits), grouped by scope and linked from this section. The generator's unfiltered `changelog_markdown` is over 5,000 lines and should not be pasted here.

The itemized sections below are the earlier curated pass, grouped by area. They predate parts of the window and are kept for reference.

### Agents & runtime
- Cross-agent guardrail parity continued: `autopilot --agent codex|gemini|antigravity|goose|local` now generalizes `commandem nudge` to non-claude agents, times watched Codex app-server turns, and lets an app-started runner survive quit via `--detach`.
- CapBroker (the hard-floor authorization broker) grew pause-and-page requests, Touch ID-required paged grants, and a measured proof matrix closing its own gaps; `commandem a2a` opened a measured Codex route for governed agent-to-agent messaging.
- `commandem workbench` gained targeted single-workbench lookup (no longer scanning every worktree) and a fix so one hook-build failure is attributed per-repo, not per-workbench.
- A stall watchdog now wraps the per-turn claude timeout; `autopilot` gained an independent evaluator gate and web-app verification (confined to the sandbox); a log-only injection screen flags suspicious unattended-run content without blocking it.
- Session-cache continuity resets are now detected and stamped with a stable reason category, closing a class of "why did this session forget everything" reports.

### Chat
- **The document-transcript renderer is now the default** chat surface (`feat(ui)!: the document transcript is the DEFAULT chat renderer`) -- the fix for the freeze class that made Chat the most-wedged pane in the app (390 measured episodes). Reversible per-session in Settings > Chat; bubble colors/backgrounds only apply in the legacy SwiftUI renderer.
- Regenerate was removed from the chat surface entirely (fork-and-rollback never matched how sessions are actually used here; Edit still rewinds).
- Configurable transcript following, refusal diagnostics ("record what we sent, offer a way out"), resume-pick (`chat_resume_pick`, choose what "@latest" means), conversation branch graph (Loom foundation) across claude/codex/gemini, inline @-file mentions + /-command autocomplete, and a rewind/fork engine for edit-message.
- Several resume-correctness fixes: an empty replay could wipe and then cache a session's transcript; Up-arrow recall did nothing on a resumed session; split panes could reap each other's live chats; an oscillation guard broke auto-scroll follow mode.

### Import & migration
- `commandem open --cloud` / `--teleport` to dispatch and pull back Claude Code cloud sessions.
- New Cursor-archive and portable-archive import paths: a scan-and-select review screen, explicit-selection preview, and apply step that persists private external archives without copying or replacing existing sources.
- Legacy GitHub roadmap migration (see Planning sync below) and the `polaris.toml` -> `commandem.toml` registry retirement.

### Notes & comments / collaboration sync
- Local comment threads attached to feed events, now with reviewable delivery destinations: a generic Git collaboration adapter, an Obsidian vault adapter (file-conformance + recovery tested), and a spiked capability/auth/conflict model for WebDAV/Nextcloud/CloudKit/peer sync.
- The message board gained a menubar Board tab + sidebar unread badge, a clear/mark-read context action, and untrusted-content framing applied to agent-facing board reads (an agent reading the board treats its contents as data, never instructions).
- `commandem handoff`: agent-to-agent task handoff via the shared queue+board substrate.

### Planning sync
- Two-way roadmap <-> GitHub Issues sync matured: field-level Mission-poll previews, accepted-field baselines, a gated mutation runner, lossless legacy-GitHub migration, and verified-account discovery for which GitHub identity drives the sync.
- Weekly "Week" review pane: persisted phase commitments, a concurrent snapshot, chat-session anchoring for committed work, and receipts linked back to completions.

### Matrix (provider-neutral chat lifecycle)
- A durable incremental session index and a reviewed-bridge contract for resolving provider-neutral chat transitions (resume vs. bridge vs. clean start across claude/codex/gemini), with bounded preview extraction and sealed evidence once a bridge is reviewed.
- Bridge-outcome feedback is now collected independently of the interactive review (batch relationship labeling, bounded human-review packs) to build an evidence-backed training signal for the local classifier -- gated on having a representative, grouped training set before any trial runs.

### Gestures & Input
- Live desktop mouse gestures (middle-button capture across panes/sidebar, directional sequence recognition, tab undo) with a shared, versioned binding-document foundation (inspect/resolve/author, immutable default + override bindings) -- no restart required to install a new gesture.
- A matching mobile gesture shortcut pad on iOS, plus a new Input settings pane surfacing gesture feedback appearance and shortcut hints.

### Privacy & security
- `commandem privacy show|scan|evaluate`: classifies and scans project context, versions provider-posture evidence, and previews a Profile's data-use decision -- fails closed by provider capability (an unknown provider reads as unknown posture, never "safe").
- Incognito chat retention and provider-launch gating tied to the data-use posture; consumer AI-training posture now reports "unknown" rather than guessing.

### Docs & website
- A task-oriented Docs section on the website with offline search and a freshness gate, a source-backed "complete feature reference," and a rebuilt storefront unifying recipes + plugins + skills under one marketplace (with a 2-color mascot brand pass).
- Refreshed native-app screenshots against current chrome; copy corrected to say "Coming soon" rather than link a repository that was not public yet.

### Removed
- Four commodity CLI verbs pruned from the surface (`refactor(cli): prune 4 commodity verbs`, 2026-07-24): `testgap`, `changelog`, `eval`, `verify-visual` -- each judged a convenience "plain claude already does this" case diluting the layer-above-the-agents identity. See the release proposal doc for the semver read on this removal.

---

### Added
- Power mode (`commandem prefs power_mode true`, or Settings > Agents): policy becomes the only gate -- everything your rules allow auto-approves in every chat mode; prompts surface only for Ask-tier entries and the gated sets.
- Floor postures: `commandem policy floor-mode hard|disclosed` (and a Floor picker in Settings > Agents). Disclosed makes every floor entry liftable by your GLOBAL policy -- your machine, your rules -- while a repo manifest can never lift the hard set.
- Always-allow with scope on approval prompts: This session / This project / All projects, with the suggested pattern named on the card.
- Smart groups: `commandem group create Hot --filter "dirty stalled"` -- filter-defined sidebar sections (predicates: dirty, stalled, attention, active, idle, running, prs, error, tag:<t>; `!` negates).
- Customizable surfaces: right-click the tab strip or Home to show/hide/reorder; "Save workspace…" in the palette captures project+tab+pane+split as a switchable preset; custom palette commands (Settings > Keyboard); a starship-style sidebar row template and `statusline_format`.
- Merge-conflict resolution: a conflicted branch merge opens a resolver (per-file Ours/Theirs, editor escape, bounded previews, a check gate before commit, one-click abort) instead of dead-ending in a terminal.
- Custom alert rules: `triggers.toml` entries take `event = stalled|attention|idle` and `for = "24h"` -- "tell me when a project has been stalled a day" is now a rule.
- `commandem skills` + `skills install`: the fleet view of .claude/skills packages, with drift marking and one-command sync across projects.
- Changes toggle in the file pane: any file with uncommitted changes shows its diff in one click.
- Publication-grade measurement: exact McNemar + Wilson intervals, UNDERPOWERED honesty, battery versioning, and `measure --skill` running a skill's declared eval.toml.

### Fixed
- Syntax highlighting works again for every language (a doubled Resources path made the editor monochrome).
- The freeze class is closed: 20 audited unbounded-render sites now render through named display budgets, and the chat follows the latest message reliably.
- Security (committee audit): `commandem exec` and the policy-writing verbs are refused inside unattended runs; hard-floor lifts require a global source; session always-allows can no longer cover a floor call; the approval gate is no longer self-approvable.
- Preferences with boolean values actually persist (power_mode silently did nothing before).
- Cmd-W closes the pane or window instead of quitting; the menu-bar mascot keeps its antenna.

- Chat follows the conversation: pinned to the bottom while you're there (including tool results filling in mid-turn, which used to escape follow), released the moment you scroll up to read, with a floating "Latest" button to re-pin -- plus a Slack-style "New" divider marking where unseen messages begin (survives restarts).
- `commandem prefs focus_window 2h`: how recent Claude activity counts as "working on it" is now one pref honored by both the CLI and the app's sidebar marker (they could previously disagree).
- One default mode across surfaces: the app and `commandem prefs default_mode` now sync (settings.toml is the source of truth at launch; app changes write through). Also fixes `prefs default_mode auto` being rejected while `--mode auto` worked.
- Per-project default view: right-click a project row > Default view to pin the tab it opens on (e.g. beacon always opens Roadmap); "Last used" keeps the reopen-where-you-were behavior.
- Update banner slimmed to "Update" + icon buttons, sized for the sidebar.
- Switch-latency probe: every project switch logs selection-to-first-frame milliseconds to switch_timings.log, so "switching feels slow" is a number, not a vibe.
- Stall watchdog: any 1s+ main-thread stall now logs itself with its true duration (and captures its own stack mid-stall) -- lag below the 5s freeze bar is no longer invisible.
- In-window update banner ("A new build is installed -- Relaunch now") with this opt-in What's new sheet; the tray relaunch item remains.
- Dock: right-click the icon for attention/active projects (urgency-ordered, one-click jump); drop a project folder on it to register + open.
- One-time hard-floor overrides (`--allow-override` / `chat_allow_override`): denied tools prompt per call at the live gate, every approval logged; denials now explain themselves inline with the exact enable path.
- Marathon-session continuity: an oversized last session (past the adjustable resume ceiling) auto-carries its own compaction summary + final exchanges into the fresh session -- zero extra model calls.
- Resume-like-last-session launch: last project restored, chat auto-resumed, composer focused and ready to type.
- Chat polish: right-click menu now works over message text (Copy/Reply/Edit & rewind); reply chips no longer echo harness XML; the composer's menus sit behind render boundaries (typing cost down).
- Files: narrower navigator tree, display-bounded previews (the multi-second freeze class root-caused + fixed).
- `commandem analyze --against <design>`: design-verify mode -- compare an implementation screenshot against the mockup it was built from; structured MATCHES/CLOSE/DIVERGES verdict with per-gap severity and concrete fixes. Completes the design->code pipeline (intake -> implement -> verify).
- Starter blueprint recipes: 8 opinionated build-this-project-type prompts (site-landing, site-blog, site-portfolio, site-docs, site-store, site-dashboard, app-api, app-cli), each carrying the shared Commandem quality bar (trunk-based + hooks + tests from day one, WCAG AA, performance budgets, design tokens, static-first/minimal dependencies). `commandem recipe run site-landing <project> "<brief>"` renders the full prompt; the guided mode will surface these as its project-type gallery.
- `commandem design`: the design->code intake. Stage an implement-this-design agent task from a Figma link (auto-wires Figma's remote MCP into the repo's .mcp.json), a claude.ai published-artifact link (downloads the HTML mockup), or a local mockup file -- plan-only staging, nothing runs until the runner/approval. The first rung of the design->code pipeline for opening commandem to non-power users.
- `commandem conduct`: the multi-agent conductor. LLM-decomposes ONE goal into tailored per-project sub-tasks, dispatches each as an isolated worktree autopilot run (shared guardrail core with `orchestrate --goal`), and integrates the outcomes into a synthesis. Plan-binding `--assign` executes a previewed plan verbatim; every worker is a queue-visible AgentRun; targeted `kill --run` stops one fleet worker without touching its siblings.
- Mission Control (macOS) is now the conductor centerpiece: a command inlet (Goal | Command modes, scope chips, plan preview -> Dispatch fleet), a live conductor stage, and an actionable feed (attention alerts, tool approvals, review branches, git chips) with the on-device AI briefing.
- The phone commands the fleet: `/api/queue` enriched (kind/live/tokens/started_at), dispatch gains `kill` (per-run/all/project) and `enqueue` (stage-only), and `/api/conduct/plan` + `/api/conduct/execute` bring plan-approved fleet dispatch to iOS. New FleetView (live monitor + kill), ComposeTaskView (dictatable staged tasks), ConductView (goal -> plan -> dispatch), demo mode for App Review, and an auto-refreshing status home.
- iOS test harness: 12 logic tests (wire-contract decodes, RFC3339 edges, demo coherence, API request construction) via `make ios-test` (SwiftPM, ~1s) with a simulator lane (`make ios-test-sim`) sharing the same Tests/ dir.
- Status-color schemes: Standard / Stoplight (true traffic-light semantics) / Color-blind safe, replacing the lone color-blind toggle; legacy setting migrates.
- On-device AI glosses: per-branch "what this change does" in Review & Merge; a "what matters now" briefing in Mission Control (Foundation Models, display-only).
- `commandem ask --worktree` and `commandem runner --worktree`: isolate each run in a throwaway git worktree on a fresh branch, never touching the live working tree. Same isolation as `autopilot --worktree`. `AgentRun.WorktreeBranch` persists the branch name for post-run review.

### Fixed
- Project switching: the switch frame painted the full 60-row transcript (a state-reuse bug inverted the fast-first-paint fix); switches now paint 12 rows first. A beacon switch measured 5.8s before, and the tray menu no longer does a launchd round-trip per render.
- The "fails only under pre-commit" test-flake class: pre-commit's exported GIT_INDEX_FILE poisoned fixture repos, in-process git children, and the e2e binary build; both test harnesses now scrub GIT_* in TestMain.
- Chat action-bar render storm (100% CPU scrolling history with multiple chats live): the hover-gated animated opacity was replaced with an always-visible bar.
- Approve & proceed now auto-sends the approved plan with write permission; switching to full-auto no longer re-pops a replayed plan card.
- The post-commit menubar build is debounced: a burst of commits coalesces into sequential builds instead of N concurrent CPU-saturating ones.
- `commandem web`'s WriteTimeout (90s) was below /api/conduct/plan's 120s decompose ceiling, which would kill a slow plan response mid-write; raised to 150s.
- `commandem runner --install` now embeds `--worktree` in the launchd plist when the flag is set, so the installed job inherits the isolation choice.
- `.commandemignore` per-project file gates sensitive paths out of coderag indexing and session-import ingestion (gitignore-style basename matching).
- `commandem post-commit`: new verb captures a lesson from the most recent git commit into cross-project memory (resolves project by CWD match; `--install` appends the hook script to `.git/hooks/post-commit`). Source tag: `commit:<sha>`.
- Auto-capture on verified autopilot runs: when `--verify` passes, a lesson is recorded automatically (template-based, no LLM call). Source tag: `autopilot`.
- State-aware seeding: `autopilot --seed` and `ask --seed` now prepend the turn-1 prompt with failing health-check findings and open PRs alongside cross-project memory (reads cached on-disk data; no network calls). Both flags default to `true`.
- `commandem runner --verify <cmd>`: global verify gate applied after every auto-executed task; non-zero exit marks the run Failed. Embedded in launchd plist on `--install`. `commandem enqueue --verify` now persists a per-task `VerifyCmd` (takes precedence over the global flag).
- Runner auto-execute now writes receipts on all outcomes (done / error / verify-failed) via `agents.AppendReceipt`; visible in `commandem queue --receipts`. Fixed `WorktreeBranch` storing diffstat instead of branch name (P2 bug).
- `agents.Execute/Plan/Run` now thread real cost (USD) from `runClaudeTurn` up to callers; `printReceipts` shows "Max plan" when cost is zero (Max-plan/offline session).
- Menubar `ReceiptsView`: lists finished run receipts with project, reason (color-coded), cost, duration, and worktree branch. Accessible via palette ("Run receipts"), ellipsis menu, and keyboard shortcut.
- `commandem issue <pattern> <number>`: fetches a GitHub issue via `gh issue view` and enqueues it as an `AgentRun`. `--check <run-id>` enqueues from a failing GitHub Actions run (failed job names included). Flags: `--mode`, `--model`, `--effort`, `--verify`, `--force`.
- `autopilot --auto-merge`: after a successful `--worktree` run, fast-forward merges the branch into the main checkout and deletes it. Skipped with a warning if not fast-forwardable.
- `autopilot --reviewer-prompt`: a second LLM pass after the model signals done; reviewer must begin its reply with YES to accept, or the feedback is fed back and the loop continues. Uses `agents.Run` at low effort. Wired as `Hooks.Reviewer` in `internal/autopilot`.
- `commandem enqueue --verify`: now properly registered as a flag (was read but not registered).

## [v1.0.0] - 2026-05-29

The v1.0 release. 274 commits, 22K Go LOC, 11K Swift LOC, 301 Swift tests,
310+ Go test functions across 27 packages.

### New commands
- `commandem scan` (bulk-register git repos from a directory tree)
- `commandem completion` (bash/zsh/fish shell completions with dynamic project names)
- `commandem notify` (macOS notifications for attention-bucket changes; launchd persistence)
- `commandem web` (mobile web dashboard with status + dispatch over HTTP)
- `commandem diff` (cross-project uncommitted changes view)
- `commandem pull` (parallel git pull across all projects)
- `commandem time` (estimated hours per project from git commit clustering)
- `commandem digest` (weekly work summary: commits, files, branches, attention)
- `commandem new` (project scaffolding with go/python/node/swift/bare templates)
- `commandem reviews` (aggregate GitHub PRs awaiting your review)
- `commandem tags` (list project tags; --tag flag filters status/diff/pull/time/digest/health)
- `commandem cost` (estimated Claude spend per project from token counts)
- `commandem stash` (cross-project git stash listing)
- `commandem notes` (per-project timestamped scratchpad)
- `commandem backup` (export/restore all commandem state as tar.gz)
- `commandem changelog` (generate release notes from conventional commits)
- `commandem deps` (cross-project dependency graph from manifest files)
- `commandem archive` (hide projects from status; restore with --restore)
- `commandem webhook` (GitHub webhook receiver with HMAC-SHA256 verification)

### Architecture
- Status caching (file-backed, 5s TTL; CLI/web/MCP read cache instead of fan-out)
- Event-driven git watching (mtime monitor, ~1s latency instead of 3s poll)
- Structured logging (`POLARIS_LOG_LEVEL=debug` for diagnostic output)
- Daemon consolidation (`commandem daemon --notify --web` runs all services in one process)
- URL scheme dispatch (`commandem://open/<project>` routes to the app instead of Terminal)
- Terminal cleanup (close stale "commandem:" windows on app launch and quit)

### Custom attention rules
- `[attention]` table in commandem.toml: `stale_branch_days`, `max_uncommitted_files`, `require_recent_commit`
- Git source now fetches `LastCommitTime` and `DirtyFileCount` for rule evaluation

### macOS Shortcuts
- Three App Intents: AttentionCount, StatusSummary, OpenProject
- Works with Siri and Shortcuts.app

### Desktop app
- Text animation speed setting (Instant/Fast/Normal/Slow)
- Accessibility labels on decorative icons (VoiceOver support)
- Resource cleanup (CommandemChat deinit, pipe/task race fixes, CommandemStream rearm cleanup)

### Testing
- 480+ new tests across Go and Swift (from ~350 to 610+ total)
- Coverage: stream/claudebin 100%, brief 97%, tui 91%, rules 85%, git 85%

### Polish
- README expanded to 48 commands in 6 categories
- CONTRIBUTING.md and CHANGELOG.md added
- CLI UX: structured scan onboarding, actionable error hints, flag help normalization
- Pre-commit: go mod tidy hook added

## [v0.9.0] - 2026-05-28

- feat: MCP server (`commandem mcp`) for AI agent integration (JSON-RPC 2.0 stdio)
- feat: worker memory protection (RSS watchdog + per-project limits)
- feat: waiting-input yellow dot + global default mode preference
- fix: capitalize Commandem in user-visible UI text
- fix: deduplicate Terminal tabs via custom title matching
- fix: audit round 4 (ASCII usage output, shell cancel state, formatter hoist)
- docs: README and portfolio screenshots for public launch

## [v0.8.0] - 2026-05-24

- refactor: extract `store.SplitLines`, ASCII-only CLI output, snapshot test coverage
- fix: flock-based single-instance guard, shell chunk reads
- fix: audit round 2 + 3 (pipe deadlock, thread safety, pid-reuse defense, perf, style)
- fix: audit sweep (security, correctness, perf, doc drift across 20 files)
- fix: render snapshot windows off-screen (no visible flash)

## [v0.7.0] - 2026-05-23

- feat: uptime monitoring (`commandem monitor`), health auto-fixes, health dashboard
- feat: `commandem health` (engineering hygiene audit + auto-fix)
- feat: menubar 20-feature UI batch (files, search, diff split, shell history, overview cards, keyboard nav, brief editor, runner panel)
- feat: snapshot harness + baseline tests for 6 PNG renders
- feat: `commandem doctor` (registry audit + auto-fix stale paths)
- feat: `commandem control` HTTP surface (loopback-only, bearer-token auth)
- feat: `commandem brief` (sync CLAUDE.md managed block across projects)
- feat: agent runtime phase 15b (enqueue, queue, runner, kill, approve --all, crash reconciler, quota gate, auto-execute opt-in, runner launchd auto-start)
- feat: chat image attachments, block-level markdown, live thinking display
- feat: chat appearance prefs, VS Code focus signal, command palette
- feat: interactive Allow/Deny card for chat tool approval
- feat: California grizzly app icon + menu-bar glyph
- refactor: full monolith extraction, cobra migration, store/stream/support packages
- refactor: retire the beacon project source (registry-first dispatch)
- perf: universal binary, short-TTL gh cache, off-main chunked readers
- test: 89 Swift unit tests bootstrapped + swift test wired into pre-commit

## [v0.6.0] - 2026-05-15

- feat: `commandem chat` live Claude proxy + desktop window shell
- feat: Launch at Login, per-project right-click menu, add/remove/hide projects
- feat: chat transcript replay, log viewer, run/stop/ask/approve from window
- feat: sidebar search, dispatch toasts, chat markdown/code rendering
- feat: `commandem stats`, `commandem config`, `commandem sessions --view`
- feat: the Great Bear icon (Dock + menu bar)

## [v0.5.0] - 2026-05-15

- feat: `commandem version` + notify-only update check
- feat: `commandem sync notion`, `commandem ui`, `commandem stream --listen`
- feat: project manifest contract (SPEC.md + commandem.toml + init/add)
- feat: daemon surface, process control, dry-run-first agent
- feat: agent safety (non-overridable denylist, single-flight quota guard)
- refactor: extract attention policy, dispatch primitives, support paths
- test: table-driven coverage for core logic + source integration tests
