---
mission_id: m-c82118ee
---
# Phase 484 design: harness-owned worktree commits

Status: Complete and field-verified (2026-09-19)

## Trigger and evidence

Codex product runs repeatedly completed their code and verification work, then
stopped when `git commit` invoked repository hooks through `/dev/fd/5`, which
the agent's kernel sandbox correctly denies. Expanding that sandbox would
weaken the boundary that protects the rest of the machine.

The runtime already has the correct ownership seam: after the agent loop exits,
the Commandem parent calls `Worktree.Commit`, which stages the isolated tree,
runs repository hooks outside the agent sandbox, and preserves the resulting
branch. This phase makes that existing behavior explicit and test-pinned rather
than adding a second commit mode.

## Contract

1. On every non-read-only `autopilot --worktree` run, tell the agent not to run
   `git commit`; Commandem owns that step.
2. After the loop, Commandem stages and commits the complete isolated worktree,
   including repository hooks, with an attributable task-derived message.
3. Preserve incomplete or failed work on a branch for review, but never
   `--auto-merge` it. Auto-merge is limited to sentinel, verified, and `--until`
   completion.
4. Keep the behavior provider-neutral. Claude, Codex, Gemini, and future
   adapters use the same parent-side worktree seam.
5. Read-only runs retain phase 501's stricter instruction and never produce an
   ordinary work commit.

## Verification

- A real temporary repository hook must run during the parent-side commit.
- The resulting branch must contain the agent-created file and task-derived
  commit subject.
- A pure outcome table must refuse auto-merge for blocked, capped, stopped,
  errored, and read-only-diverged runs.
- A live Codex worktree run must pass its verifier without attempting its own
  commit, then leave the harness-authored branch ready for review.

The field probe used `codex/gpt-5.6-luna@low` against a temporary registered
repository. It created the requested one-line file, reached the verifier in one
turn, and stopped `verified` at a reported $0.00. The main checkout stayed
clean. Commandem's parent created branch
`polaris/autopilot-Phase484Live-20260919-052001-31fa`, ran the repository's
planted pre-commit hook, and committed only `result.txt` with the task-derived
subject. The focused package tests, full `cmd/commandem` package, `go build
./...`, and `go vet ./...` also passed.

## Decision

No `--commit-after-verify` flag is added. The parent already commits every
isolated worktree so failed work is not lost; a second flag would create two
ways to do the same operation. The missing product behavior was the prompt
contract, the successful-outcome auto-merge guard, and retained proof that the
parent runs hooks.
