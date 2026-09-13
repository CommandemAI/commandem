package brief

import (
	"os"
	"path/filepath"
)

// Targets keeps existing provider instructions current on every sync. Creating
// new mirrors remains explicit; unreadable paths stay visible to callers.
func Targets(workingDir string, createMirrors bool) []string {
	names := []string{"CLAUDE.md"}
	for _, name := range []string{"AGENTS.md", "GEMINI.md"} {
		_, err := os.Lstat(filepath.Join(workingDir, name))
		if createMirrors || !os.IsNotExist(err) {
			names = append(names, name)
		}
	}
	return names
}
