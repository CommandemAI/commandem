# polaris roadmap

Living document. Update as items ship or scope shifts.

## Current state

Pre-alpha. 5 commits on master, zero deps (Go stdlib only), two working subcommands:

- `polaris status [--json]` — attention-grouped view sourced from `beacon status --json`. Buckets into **needs attention** / **active** / **quiet** with concrete suggested next actions for attention rows. JSON output wraps beacon's payload under `{"sources": {"beacon": [...]}}` so future sources fold in additively.
- `polaris open <pattern> [--claude|--code|--terminal]` — first dispatch verb. Resolves pattern via beacon's project list (exact → unique prefix → unique substring); default opens `claude` in working_dir via osascript-driven Terminal.

Polaris was rewritten from Python to Go in `d4fa260` for sub-10ms cold-start. Beacon stays Python (daemon, tied to rumps menubar). The two communicate via JSON.
Latest beacon coupling: `cae3eb2` (beacon CLI subcommands), `a48de93` (beacon_alive admin-check fix).

## Up next (small, high-signal)

Ordered by what gives polaris the biggest jump in usefulness per hour of work.

1. ~~**First dispatchable action: `polaris open <project-pattern>`**~~ — **SHIPPED in d4fa260** (Go). Converts polaris from advisor to commander.

2. **`polaris ack` + `polaris snooze` + tiny state file** — first state persistence. Acked items drop out of attention until their underlying state changes (hash mismatch); snoozed items defer until a timestamp passes. State at `~/Library/Application Support/polaris/state.json`. Earns reactive-CLI behavior without yet needing a daemon.

3. ~~**`polaris log <project-pattern>`**~~ — **SHIPPED.** Tails the most recent log file. Path resolved by trying `<working_dir>/<last_completion>` first, then a depth-bounded WalkDir fallback.

4. **Tag `v0.1.0` on polaris + push tag** — current code is shippable as a usable v0.1.0. Marks the first stable point for `go install github.com/Scarcrux/polaris/cmd/polaris@v0.1.0`.

## Soon (medium, requires design choice)

These probably want a small design discussion before code.

5. ~~**Second status source — `git status` per project.**~~ — **SHIPPED.** Extracted sources into `internal/sources/beacon/` + `internal/sources/git/`, plus shared types in `internal/project/`. Git source returns map[working_dir]GitStatus from a parallel goroutine pool. Working_dir list still comes from beacon (registry-of-record decision unchanged).

6. **Third status source — `gh pr list` for open PRs per project.** Same lookup-source question as (5); resolves the same way. Implementation: `internal/sources/gh/gh.go` calling `gh pr list --json ...` per repo; concurrent fan-out parallel to the git source.

7. ~~**Parallel source fan-out + caching.**~~ — **PARALLEL FAN-OUT SHIPPED** via `golang.org/x/sync/errgroup` in `cmd/polaris/main.go` cmdStatus. Caching (mtime-invalidated for `beacon projects --json`, short-TTL for source results) still pending; defer until phase 6+ shows actual repeat-fetch cost.

8. **Attention rules become more interesting once 3 sources land.** Currently `suggestedAction` is one short string per project. With git + gh state in the mix, a project might be "running + dirty + open PR" — what's the right *single* suggested action? Likely worth pulling the heuristic out of `main.go` into a small rules package at that point.

9. ~~**`polaris stream`**~~ — **SHIPPED.** Long-lived process emitting NDJSON over stdout: `hello` + `snapshot` + `attention_enter`/`attention_leave` deltas per polling interval (default 3s, floor 250ms), plus `error` events for source-level failures. SIGINT/SIGTERM exit cleanly. Foundation for any always-on consumer (menubar, watch loop, future Raycast plugin). Useful standalone for `polaris stream | jq` debugging.

## Later (real product work)

10. **Native macOS menubar shell (Swift).** ~~Scaffolded.~~ `menubar/` is a SwiftPM package (macOS 13+) that builds `Polaris.app` with `LSUIElement=true` (no Dock icon). Currently a star icon + placeholder menu; stream consumption + per-project dispatch land next. Always-there ambient surface that consumes `polaris stream`. The bridge from "CLI command center" to the "replaces N VS Code windows" end state.

   Sub-tasks:
   - ~~**10a.** Spawn `polaris stream` as a subprocess; parse NDJSON line-by-line.~~ — **SHIPPED.** `PolarisStream` runs the subprocess and decodes envelope/snapshot/error events into a `PolarisModel`.
   - ~~**10b.** Render attention/active project lists in the menu, badge count on the icon.~~ — **SHIPPED.** `MenuContent` renders three buckets (attention/active/quiet) with a count badge next to the star-fill icon when attention is non-empty.
   - ~~**10c.** Per-project dispatch (Open / Ack / Snooze) via shelling back to `polaris <verb>`.~~ — **SHIPPED.** Each project row expands into a sub-menu with Open in claude / VS Code / Terminal, plus Ack and Snooze 24h. Fire-and-forget `Process` calls to the located polaris binary.
   - **10d.** Native macOS notification when a project enters attention. Not started; `attention_enter` events are decoded but only update the badge count today.

11. **Absorb beacon into polaris.** Beacon's actual job description (periodic project checks, long-running job monitoring, attention alerts) fits inside polaris's "command center for coding work." The current separation is historical (beacon shipped first), not architectural. Once polaris has phases 2-9 done — meaningfully bigger than beacon — port beacon's check runner + history + project TOMLs into polaris (Go); replace or keep-thin-wrapper the menubar. Goal: single binary, single install, no JSON subprocess seam. Until this lands, the two-language constellation in [[feedback-polaris-go-beacon-python]] is transitional, not permanent.

12. **One-way Notion sync (`polaris sync notion`).** Push the current attention list into a Notion DB. Local-first stance preserved: Notion is a target, not the system of record. Requires an HTTP dep (`net/http` is fine in Go stdlib).

13. **TUI (`polaris ui` or interactive `polaris`).** Likely `charmbracelet/bubbletea`. Only worth doing if the menubar shell isn't enough for some workflows (SSH/remote contexts, dense single-window view, etc.). Lower priority once item 10 lands.

## Decisions pending

Items blocked on a user call before they can move forward.

- **Project registry source of truth.** Reuse `beacon projects --json` (tight coupling, simple) vs. polaris-owned `~/.config/polaris/projects/` (decouples polaris from beacon's project list, more flexibility, more surface). Default leaning: reuse beacon until something demands otherwise.
- **`claude` invocation surface.** When `polaris open <project>` launches claude, does it open a new terminal window with `claude` running in the project dir? Spawn detached? Use the macOS `open` URL handler if one exists? Needs a quick experiment + user preference.
- **What counts as a "project" beyond beacon's TOMLs?** Right now the implicit definition is "any TOML in `beacon/projects/`". Eventually polaris may want to track git repos that beacon doesn't (e.g. dotfiles, side projects). Solve when needed.

## Tied to beacon

Cross-project work that touches both repos. These all become moot once item 11 (absorption) lands; meanwhile beacon stays the alert source.

- **Tag `v0.3.0` on beacon** (currently `v0.2.1` is latest; pyproject says `0.3.0`; CLI subcommands warrant a minor bump).
- **Delete `master-backup-pre-scrub`** on beacon once you're confident the Claude-trailer scrub is permanent.
- **Beacon admin_check cleanup**: `rebalance_agent` and `verify_agent` checks are failing (exit status 256). Those are fingnn-project agents and probably not the right thing for beacon to be checking by default — they belong in a fingnn-owned TOML, not in the shared `scripts/admin_check.py`. Worth pulling out.

## Anti-goals (don't drift here)

Scope-creep guards that should reject feature ideas pulling polaris off course:

- No general PM / task tracking (no kanban, no calendar, no email).
- No bidirectional Notion sync (one-way out only, if at all).
- No non-coding work coordination.
- No replacing beacon's role *today* — absorption is planned for phase 11, after polaris has its own substantial features. Until then, beacon stays the alert source and polaris consumes.

When in doubt, reread `CLAUDE.md` "Scope boundary" section.
