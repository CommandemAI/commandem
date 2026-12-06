package agents

import "path/filepath"

// grokBenchProfile names the sandbox profile for a lane that holds git roots.
// One profile per bench, because the roots differ per bench and a shared
// GROK_HOME refuses a profile whose definition changed.
func grokBenchProfile(roots []string) string {
	for _, r := range roots {
		if filepath.Base(filepath.Dir(r)) == "worktrees" {
			return grokSandboxProfile + "-" + filepath.Base(r)
		}
	}
	return grokSandboxProfile
}
