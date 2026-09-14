package agents

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Claude persists print-mode sessions under projects/<encoded cwd>. Without
// this narrow write allowance, a successful first turn cannot be resumed.
// Other projects and account/settings files remain outside the write boundary.
func sandboxTranscriptDir(workingDir string) (string, error) {
	wd, err := filepath.Abs(workingDir)
	if err != nil {
		return "", err
	}
	wd, err = filepath.EvalSymlinks(wd)
	if err != nil {
		return "", err
	}
	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		config = filepath.Join(home, ".claude")
	}
	dir := filepath.Join(config, "projects", claude.EncodePath(wd))
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlinked project transcript directory")
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}
