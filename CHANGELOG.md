# Changelog

All notable changes to Polaris are documented here. Versions follow semver tags.

## [Unreleased]

- feat: `polaris scan` (bulk-register git repos from a directory)
- feat: `polaris completion` (bash/zsh/fish shell completions)
- feat: `polaris notify` (macOS notifications for attention-bucket changes)
- feat: `polaris dashboard` (interactive split-pane TUI)
- test: 260+ new integration tests with mocking for I/O-heavy packages
- fix: audit round 6 (bugs, UX polish, docs)

## [v0.9.0] - 2026-05-28

- feat: MCP server (`polaris mcp`) for AI agent integration (JSON-RPC 2.0 stdio)
- feat: worker memory protection (RSS watchdog + per-project limits)
- feat: waiting-input yellow dot + global default mode preference
- fix: capitalize Polaris in user-visible UI text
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

- feat: uptime monitoring (`polaris monitor`), health auto-fixes, health dashboard
- feat: `polaris health` (engineering hygiene audit + auto-fix)
- feat: menubar 20-feature UI batch (files, search, diff split, shell history, overview cards, keyboard nav, brief editor, runner panel)
- feat: menubar audit-gap batch (search, preview, staging, themes, backoff, pipeline, editor, snapshots)
- feat: snapshot harness + baseline tests for 6 PNG renders
- feat: `polaris doctor` (registry audit + auto-fix stale paths)
- feat: `polaris control` HTTP surface (loopback-only, bearer-token auth)
- feat: `polaris brief` (sync CLAUDE.md managed block across projects)
- feat: agent runtime phase 15b (enqueue, queue, runner, kill, approve --all, crash reconciler, quota gate, auto-execute opt-in, runner launchd auto-start)
- feat: rate-limit telemetry from `runClaude` + agent-file observation
- feat: `polaris next` (queue runner completes phase 15a)
- feat: chat image attachments, drag-and-drop, paste
- feat: block-level markdown rendering in chat
- feat: live thinking display in chat
- feat: chat appearance prefs (bubbles, timestamps, blue default)
- feat: VS Code as a focus signal (promotes idle to active)
- feat: command palette, activity tab, sidebar filter, project sort/pin
- feat: chat session picker, chat resume across app restart, global usage view
- feat: model + effort pickers, account switch/logout
- feat: Docker-style Overview/Home dashboard
- feat: interactive Allow/Deny card for chat tool approval
- feat: California grizzly app icon + menu-bar glyph
- feat: automated UI snapshot harness
- feat: per-project concurrency lock (not global single-flight)
- refactor: split main.go, standardize CLI prefix, accessibility
- refactor: full monolith extraction, perf, accessibility, tests, docs
- refactor: migrate verb dispatch to cobra + native cobra flags per verb
- refactor: extract NDJSON protocol into `internal/stream/`
- refactor: migrate state writers to `internal/store/` (WriteAtomic + AppendLine)
- refactor: centralize support-dir paths in `internal/support`
- refactor: retire the beacon project source (registry-first dispatch)
- fix: stream loopback false positive, git status 5s timeout cap
- fix: lock holders carry process start time (pid-reuse defense)
- fix: cross-process atomic lock RMW + staleness backstop
- fix: chat lifecycle hardening, data race in Store.save()
- fix: resolve claude + node under the menubar's minimal PATH
- perf: short-TTL gh cache (warm status under 1s), off-main chunked readers
- perf: de-quadratic capText, off-stream telemetry, bounded quota cache
- perf: universal binary (native Apple Silicon)
- test: 89 Swift unit tests bootstrapped + swift test wired into pre-commit

## [v0.6.0] - 2026-05-15

- feat: `polaris chat` live Claude proxy (phase 16a)
- feat: desktop window shell with live chat (phase 16b)
- feat: Launch at Login preference (SMAppService)
- feat: scaffold polaris.toml from the window (set up + open to edit)
- feat: `polaris remove` (un-track a project)
- feat: per-project right-click menu in window sidebar
- feat: add/remove/hide projects from the window
- feat: chat transcript replay on resume
- feat: in-window log viewer (tail + follow)
- feat: core verbs in the window (run/stop + ask/approve)
- feat: sidebar search, dispatch toasts, status bar, tab shortcuts
- feat: chat markdown/code rendering + stop/new + session id
- feat: `polaris stats` verb + window Stats tab
- feat: `polaris config` verb + window Config tab
- feat: the Great Bear icon (Dock + menu bar)
- feat: `--session` flag for `polaris sessions --view`
- fix: start the menubar stream at app launch, not first click
- fix: strip CLAUDECODE env so chat/ask work from any launch context
- polish: de-noise sidebar (drop redundant "checks passing"), readable status, sidebar status dots

## [v0.5.0] - 2026-05-15

- feat: `polaris version` + notify-only update check
- feat: `polaris sync notion` (one-way status export, phase 12)
- feat: `polaris ui` (SSH-friendly interactive terminal TUI, phases 13 + 14a)
- feat: `polaris stream --listen` (networked stream, phase 14b)
- feat: project manifest contract (SPEC.md + polaris.toml + init/add)
- feat: claude session source + `polaris sessions` verb
- feat: daemon surface (`polaris daemon --install/--uninstall`)
- feat: phase 15a process control (`polaris run` / `polaris stop`)
- feat: phase 15b dry-run-first agent (`polaris ask` / `polaris approve`)
- feat: agent safety (non-overridable risky-op denylist, single-flight quota guard, N-slot semaphore)
- feat: surface agent state in the attention surface
- refactor: extract attention policy to `internal/rules/`
- refactor: extract dispatch primitives to `internal/actions/`
- fix: stale check results no longer treated as failures
- test: table-driven coverage for bug-prone logic core + source integration tests
