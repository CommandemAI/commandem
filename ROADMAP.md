# polaris roadmap

Living document. Update as items ship or scope shifts.

## Current state

Pre-alpha. 4 commits on master, 0 deps, single working subcommand:

- `polaris status [--json]` — attention-grouped view sourced from `beacon status --json`
- `polaris status` output groups projects into **needs attention** / **active** / **quiet**, with concrete suggested next actions for the "needs attention" rows
- JSON output wraps beacon's payload under `{"sources": {"beacon": [...]}}` so future sources fold in additively

Latest beacon coupling: `cae3eb2` (beacon CLI subcommands), `a48de93` (beacon_alive admin-check fix).

## Up next (small, high-signal)

Ordered by what gives polaris the biggest jump in usefulness per hour of work.

1. **First dispatchable action: `polaris open <project-pattern>`** — opens the project in claude (`claude code` in working_dir) and/or VS Code. Converts polaris from advisor to commander. Implementation: stay inline in `cli.py`, add `_cmd_open`. Project lookup goes through `beacon projects --json` for now. ~50 lines.

2. **`polaris log <project-pattern>`** — tails the most recent log file for a long-running project. Cheap follow-on to (1) using the same lookup path. ~30 lines.

3. **Tag `v0.1.0` on polaris + push tag** — current code is shippable as a usable v0.1.0. Marks the first stable point for `pipx install git+ssh://...@v0.1.0`.

## Soon (medium, requires design choice)

These probably want a small design discussion before code.

4. **Second status source — `git status` per project.** Triggers the `polaris/sources/` extraction documented in CLAUDE.md ("Migration trigger: when a second status source is added..."). Open questions: where does polaris get the list of git repos to check? Reuse `beacon projects --json` working dirs, or have polaris's own `~/.config/polaris/projects/` registry? Recommend the former until a project not in beacon needs tracking.

5. **Third status source — `gh pr list` for open PRs per project.** Same lookup-source question as (4); resolves the same way.

6. **Attention rules become more interesting once 3 sources land.** Currently `_suggested_action` is one short string per project. With git + gh state in the mix, a project might be "running + dirty + open PR" — what's the right *single* suggested action? Likely worth pulling the heuristic out of `cli.py` into a small rules module at that point.

## Later (real product work)

7. **State persistence.** Polaris currently re-fetches everything on each invocation; no memory of what the user has already seen or acted on. Triggers `polaris/store.py` (JSONL or SQLite under `~/Library/Application Support/polaris/`). Add a `polaris ack` to mark items as handled. Add `polaris snooze <project>` to defer.

8. **One-way Notion sync (`polaris sync notion`).** Push the current attention list into a Notion DB. Local-first stance preserved: Notion is a target, not the system of record. Requires a `requests` dep.

9. **TUI (`polaris ui` or interactive `polaris`).** Likely `rich`-based. Only worth doing once status sources have grown enough that scanning the CLI output becomes painful.

## Decisions pending

Items blocked on a user call before they can move forward.

- **Project registry source of truth.** Reuse `beacon projects --json` (tight coupling, simple) vs. polaris-owned `~/.config/polaris/projects/` (decouples polaris from beacon's project list, more flexibility, more surface). Default leaning: reuse beacon until something demands otherwise.
- **`claude` invocation surface.** When `polaris open <project>` launches claude, does it open a new terminal window with `claude` running in the project dir? Spawn detached? Use the macOS `open` URL handler if one exists? Needs a quick experiment + user preference.
- **What counts as a "project" beyond beacon's TOMLs?** Right now the implicit definition is "any TOML in `beacon/projects/`". Eventually polaris may want to track git repos that beacon doesn't (e.g. dotfiles, side projects). Solve when needed.

## Tied to beacon

Cross-project work that touches both repos.

- **Tag `v0.3.0` on beacon** (currently `v0.2.1` is latest; pyproject says `0.3.0`; CLI subcommands warrant a minor bump).
- **Delete `master-backup-pre-scrub`** on beacon once you're confident the Claude-trailer scrub is permanent.
- **Beacon admin_check cleanup**: `rebalance_agent` and `verify_agent` checks are failing (exit status 256). Those are fingnn-project agents and probably not the right thing for beacon to be checking by default — they belong in a fingnn-owned TOML, not in the shared `scripts/admin_check.py`. Worth pulling out.

## Anti-goals (don't drift here)

Scope-creep guards that should reject feature ideas pulling polaris off course:

- No general PM / task tracking (no kanban, no calendar, no email).
- No replacing beacon's role (beacon stays the alert source; polaris consumes).
- No bidirectional Notion sync (one-way out only, if at all).
- No non-coding work coordination.

When in doubt, reread `CLAUDE.md` "Scope boundary" section.
