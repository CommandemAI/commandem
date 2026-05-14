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
polaris status                                   # currently a stub
```

## Project layout (current — pre-alpha)

```
polaris/
└── cli.py             - argparse entry point; stubs only for now
```

This is intentionally minimal. Real structure (state store, status sources, dispatch actions) lands when the design firms up — don't pre-create empty subpackages.

## Planned shape (not yet code)

When real features land, the expected file layout:

```
polaris/
├── cli.py             - subcommand dispatch (status, open, dispatch, sync)
├── store.py           - local state (JSONL or SQLite under App Support)
├── project.py         - ProjectConfig (per-project TOML in ~/.config/polaris/projects/)
├── sources/           - status sources (parallel to beacon/alerts/)
│   ├── __init__.py    - register/dispatch
│   ├── git.py         - dirty/clean, ahead/behind via `git status`
│   ├── gh.py          - open PRs via `gh pr list`
│   └── beacon.py      - read beacon's history.jsonl
└── actions/           - dispatch actions
    ├── claude.py      - launch claude session in project
    ├── vscode.py      - open in VS Code
    └── terminal.py    - open new terminal at project root
```

Defer creating subpackages until they hold at least one real implementation. The system prompt's YAGNI rule applies — no empty `sources/__init__.py` "for future use."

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
