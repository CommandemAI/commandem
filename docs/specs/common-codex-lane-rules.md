# Codex build lane rules (all 2026-11-30 specs)
- Work only in your assigned slot (`$HOME/Code/worktrees/commandem-codex-N`). First: `git switch -c agent/<branch> main` (the slot's previous branch ref stays; do not delete it). No `git stash`.
- Red first: show the new test failing on unchanged main, then green. Quote both runs in the READY note.
- Heavy steps only via `commandem slot run --label <branch> -- <cmd>`; one `go test` at a time, scoped to changed packages. Test env after `--`: private `HOME`, `COMMANDEM_HOME`, `COMMANDEM_SUPPORT_DIR` under a fresh mktemp dir. `unset CLAUDE_CONFIG_DIR`.
- Do not touch reserved files: cmd/commandem/{agentq,runner,autopilot,orchestrate}.go, internal/agents/*.
- Commit in the slot (Conventional Commit, causal body, `Mission: m-8440db10` trailer, no Co-Authored-By). Verify `git log -1` and `git status` clean before READY.
- Do NOT land, merge to main, or push. Report READY to @commandem-coord with branch, head sha, tests run (red and green), files touched.
