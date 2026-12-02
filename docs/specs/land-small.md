# Spec: deterministic small-branch land check

Owner decision 2026-11-30 (Mission: Faster landing). Builder: Codex.

## Goal
`scripts/land-small.sh <branch> [--land]` decides whether a branch qualifies
for self-landing and, with `--land`, lands it. Dry check by default.

## Criteria (each printed PASS/FAIL with the reason; exit 0 only if all pass)
1. `git diff --name-only main...<branch>` lists 5 files or fewer.
2. None is reserved: `cmd/commandem/agentq.go`, `cmd/commandem/runner.go`,
   `cmd/commandem/autopilot.go`, `cmd/commandem/orchestrate.go`,
   `internal/agents/*`.
3. No `menubar/` or `ios/` file outside `menubar/Tests/` (window-level Swift
   needs VM checks).
4. A passing `slot run` test receipt from the branch's worktree covers each
   changed Go package (reuse `internal/donereceipt`; do not reimplement).
5. Red-first evidence: the commit body names a test seen failing, or a
   failing receipt for the same test precedes the passing one.
6. `git merge-tree --write-tree main <branch>` is clean.
7. On a temporary worktree of the merged tree: `go build ./... && go vet
   ./...` and `go test` of the changed packages pass, through
   `commandem slot run --label land-small`.

With `--land`: refuse if a write window is held by another lane; merge via
the normal hooks (no `--no-verify`), `make install-native` if Go changed,
push through the deploy-key remote. Never resolve conflicts.

## Tests (red first)
Fixture repos: one qualifying branch, and one branch failing each of
criteria 1, 2, 3 and 6. Show each red before the check exists.

## Also: `scripts/nightly-suite.sh`
Runs `make test` on a fresh checkout of main through `slot run --label
nightly`; on failure files an owner step with
`commandem roadmap --set <current Mission> --add-task "Nightly suite failed
at <sha>" --task-state ask --step-kind task --task-note "<what failed and the log path>"
Commandem`; the guard refuses an owner step without a note.
Ship a LaunchAgent plist template (not loaded) under `scripts/launchd/`;
loading it is the owner's step.
