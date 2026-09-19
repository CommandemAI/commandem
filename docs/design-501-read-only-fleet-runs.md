# Phase 501 design: read-only fleet runs

Status: Draft

## Trigger and evidence

The first production `conduct --execute` audit asked agents to inspect projects
without changing them. The Commandem worker committed a 293-line audit, yet its
receipt still reported verification success because the gate was `git diff
--quiet` after the commit. That command proves only that the worktree matches
`HEAD`; it cannot prove that `HEAD` still matches the run's captured base, and
it does not cover untracked files.

## Contract

Add one explicit read-only run option shared by `autopilot`, `orchestrate`, and
`conduct`.

1. Capture the repository base commit before the worker begins.
2. After the worker exits, reject every committed change in `base..HEAD`.
3. Reject staged, unstaged, and untracked changes.
4. Emit a receipt reason that identifies each observed form of divergence.
5. Leave normal write-capable runs unchanged.

A worker cannot satisfy this contract by committing its edits. A failed run
must preserve enough branch and receipt context for review without merging the
changes.

## Surface

The public flag name and receipt schema should be identical across all three
verbs. `conduct` must pass the mode through to every decomposed project run;
`orchestrate` must apply it to every worker; `autopilot` owns the final
repository-state check.

## Verification

- Pure checks cover clean state plus committed, staged, unstaged, and untracked
  divergence.
- CLI tests prove each verb preserves and enforces the option.
- A three-project inspection-only fleet run finishes with zero branch diffs or
  records an honest failure naming the divergence.

## Open decisions

- Final flag spelling.
- Whether a divergent branch remains attached for review or is retained only
  through the existing run worktree lifecycle.
- Whether submodule and ignored-file changes belong in the first release.

## Non-goals

This phase does not make arbitrary shell verification commands sound, and it
does not restrict ordinary write-capable runs.
