# Spec: slot-state isolation guard (Mission m-8440db10, task t-ab1b32bc)
Slot: codex-3. Branch: agent/codex-slot-state-guard. Files: internal/buildslot/* (+ a new guard test).
Trigger: untracked slots/ (runs.jsonl, scale.json, slot-0.lock, queue/mutex) appeared in workbench commandem-claude-3; only run record label lane-note-go, exit 1.
Do: (1) find how buildslot resolves its state dir when COMMANDEM_SUPPORT_DIR or HOME is relative or points into a repo; (2) make buildslot refuse (clear `commandem: ...` error) a relative support dir or one inside a git worktree; (3) add a guard test that fails if a test run leaves slots/ anywhere under the repo root. Red first: the guard must fail with the writer reproduced on main.
