---
mission_id: m-15738487
---
# Phase 501 design: read-only fleet runs

Status: Implemented and field-verified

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

The shared flag is `--read-only`. It is itself a completion gate for non-Claude
agents, so Codex can run an inspection without an unrelated shell verifier.
`--auto-merge` is refused when the flag is active.

## Verification

- Pure checks cover clean state plus committed, staged, unstaged, and untracked
  divergence.
- CLI tests prove each verb preserves and enforces the option.
- A three-project inspection-only fleet run finishes with zero branch diffs or
  records an honest failure naming the divergence.

## Decisions

- The flag spelling is `--read-only` on all three verbs.
- A divergent isolated branch remains attached for review. This includes
  changes the worker committed itself; pending changes are committed by the
  harness only to preserve one complete evidence branch.
- Git-reported submodule changes are included through the ordinary diff/index
  checks. Ignored files are outside the first release because Git does not
  report them as repository divergence by default.

## Implementation evidence

`internal/readonlyrun` captures a clean HEAD before spend and reports committed,
staged, unstaged, and untracked paths separately. The three verbs pass the same
mode into their worker loops, append the inspection-only instruction after any
context seed, reject divergence with `read-only-diverged`, and persist the base
plus category/path summaries in the receipt. Worktree teardown now checks the
base diff even when the worker's index is clean, closing the self-committed
change hole that triggered this phase.

Field verification used the installed universal CLI with Codex
`gpt-5.6-luna@low`. One `conduct --read-only` inspection on Pathem and one
three-project `orchestrate --read-only` inspection over Claimem, Commandem, and
Pathem each finished in one turn. Every result carried its captured base, no
branch or diffstat, and no divergence entries; reported model cost was zero.

## Non-goals

This phase does not make arbitrary shell verification commands sound, and it
does not restrict ordinary write-capable runs.
