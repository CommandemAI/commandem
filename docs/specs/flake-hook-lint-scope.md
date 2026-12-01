# Spec: commit hook lints only affected packages (Mission 67 task 41)
Slot: codex-5. Branch: agent/codex-hook-lint-scope. Files: the commit hook scripts and test/buildhooks (find where repo-wide lint packages are selected).
Do: when Go files change, run lint/vet on the changed packages and their direct dependents, not the repo-wide set; keep a full-lint path for `make ci-local`. Add a test in test/buildhooks that fails on main (repo-wide set selected for a one-file change) and passes after. Report hook time before/after on a one-file change.
