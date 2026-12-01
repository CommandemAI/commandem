# Spec: e2e never runs the owner's real agent CLIs (Mission 67 task 28)
Slot: codex-1. Branch: agent/codex-e2e-fake-agents. Files: test/e2e harness, test/fakeagents.
Do: the e2e harness pins fake binaries for every agent (claude via COMMANDEM_CLAUDE_BIN, and codex/gemini/antigravity equivalents) and builds a PATH with no real agent CLI on it. Add a canary e2e case that fails if any real `claude`/`codex`/`gemini`/`agy` from the host PATH is resolved during a run. Red first on main.
Out of scope: orphaned-children cleanup (task 44).
