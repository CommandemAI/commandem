# polaris

Personal command center for coordinating coding work across multiple projects. Receives status from sources (git, gh, beacon, claude sessions), dispatches work back to them (open project in claude, VS Code, terminal). Local-first; Notion / Linear are optional sync targets at most.

Sibling project: [beacon](../beacon/) (menubar app + alert system for long-running jobs). Beacon emits status; polaris ingests it.

## Install

Pipx editable, same pattern as beacon. Gives polaris its own isolated venv so unrelated dependency changes in any project venv can't break the CLI.

```bash
brew install pipx                              # one-time
pipx install --editable ~/Documents/Shared/polaris
# `polaris` is on $PATH from any terminal.
# `git pull` updates take effect on next invocation; no reinstall needed.
```

## Build & Run

```bash
# CLI smoke check
polaris --version
polaris --help

# Real subcommands
polaris status                # attention-grouped view across all known projects
polaris status --json         # machine-readable; nested under sources.<name>
```

## Project layout (current)

```
polaris/
└── cli.py             - argparse dispatch + status implementation
                         (status source: beacon via subprocess; attention
                          bucketing + suggested-action heuristics inline)
```

Still intentionally small. Subpackages (`sources/`, `actions/`, `store.py`) land only when they hold a real second implementation — YAGNI.

## How `polaris status` works

1. `_cmd_status` shells out to `beacon status --json` (the integration seam beacon added in its cae3eb2 commit). Polaris is read-only with respect to beacon.
2. Each row from beacon is bucketed via `_attention_bucket` into one of:
   - **attention** — failing checks, finished long-runs awaiting review, errors
   - **active** — currently running long-running jobs
   - **quiet** — passing periodic checks, idle long-runs
3. For each "attention" row, `_suggested_action` returns one short opinionated next-step string. The goal is "what's my next move?", not exhaustive listing.
4. The `--json` path wraps the raw beacon payload under `{"sources": {"beacon": [...]}}` so future sources can fold in additively without breaking schema:
   ```json
   {"sources": {"beacon": [...], "git": [...], "gh": [...]}}
   ```

If `beacon` is not on PATH, `polaris status` fails fast with a friendly stderr message — there is no fallback path yet.

## Planned shape (not yet code)

When new capabilities land, the expected layout. Don't pre-create dirs.

```
polaris/
├── cli.py             - subcommand dispatch (status today; open, dispatch, sync, log later)
├── store.py           - local state (JSONL or SQLite under ~/Library/Application Support/polaris/)
├── project.py         - ProjectConfig if polaris ever maintains its own registry
│                        (today, the registry is whatever beacon knows about)
├── sources/           - status sources (parallel to beacon/alerts/ pattern)
│   ├── __init__.py    - register/dispatch
│   ├── beacon.py      - extract current inline logic in cli.py into here
│   ├── git.py         - dirty/clean, ahead/behind via `git status`
│   └── gh.py          - open PRs via `gh pr list`
└── actions/           - dispatch actions polaris can invoke
    ├── claude.py      - launch claude session in project working_dir
    ├── vscode.py      - open in VS Code
    └── terminal.py    - open new terminal at project root
```

Migration trigger: when a second status source (git or gh) is added, extract the beacon-source code from `_cmd_status` into `sources/beacon.py` and introduce the `sources/__init__.py` registry. Until then, inline.

## Adding a status source (when the time comes)

The current single-source code in `_cmd_status` shows the contract: each source returns a list of dicts that resemble beacon's payload (`name`, `working_dir`, plus mode-specific fields). When adding a second source:

1. Create `polaris/sources/<name>.py` exporting a `fetch() -> list[dict]` function.
2. Move the beacon-specific subprocess + parse logic from `cli.py` into `polaris/sources/beacon.py:fetch()`.
3. Have `_cmd_status` call every registered `fetch()` and merge results.
4. Output schema stays `{"sources": {"<name>": [...]}}` (already future-proof).

## Tuning suggested actions

`_suggested_action(r)` decides the one short string shown under each "attention" row. Edit this function to change the recommendation policy. Heuristic so far is opinionated — failing periodic checks → investigate in working_dir; finished long-run → review + queue next; error → debug. If the heuristic grows past ~10 branches it's worth pulling out into a small rules table; today it's not.

## Code style

Mirrors beacon:

- Pre-commit runs `ruff` (lint, --fix) and `ruff-format` on every commit (see `.pre-commit-config.yaml`). Install with `pre-commit install` after cloning.
- Conventional commits: `feat(scope):`, `fix(scope):`, `chore(scope):`, `docs(scope):`
- Split large changes into per-module commits, not mega-commits
- Python 3.11+, stdlib first (argparse / pathlib / tomllib), add a dep only when stdlib genuinely doesn't fit
- f-strings, pathlib, type hints on public APIs
- No em-dashes in user-facing strings; periods or "(detail)" instead

## Scope boundary

Polaris coordinates work across coding projects. It does **not**:

- Replace beacon (beacon stays the alert/notification surface for long-running jobs; polaris reads beacon's history as one status source)
- Become a full PM tool (Notion / Linear stay in their lanes; polaris can optionally sync *out* to them but is not the system of record)
- Manage non-coding work (calendar, email, etc. — out of scope)

If a feature idea pulls polaris toward general PM / task tracking, reject it.

## Dependencies

Currently zero. Add only when stdlib genuinely doesn't cut it. Likely future deps and their triggers:

- `typer` / `click` — only if argparse's help formatting becomes a real pain
- `rich` — only if TUI / colored output becomes a real need
- `requests` — only if a sync backend needs HTTP

## Releases

Tags follow semver: `v0.1.0`, `v0.2.0`, etc. Bump both `pyproject.toml [project].version` and `polaris/__init__.py __version__` together (beacon got bitten by this split; learn from it). Push tags:

```bash
git tag -a v0.X.0 -m "summary of release"
git push origin --tags
```
