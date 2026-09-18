package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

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

// sandboxClaudeScratchDir returns claude's per-user Bash scratch directory,
// /tmp/claude-<uid> (resolved, so /private/tmp on macOS), created 0700 when
// absent. The Bash tool mkdirs a per-cwd shell-snapshot dir under it on EVERY
// call, and a write-confined profile that omits it kills the tool outright:
// in the 2026-09-17 real-repo gates study, 192 of 192 Bash calls across all
// 30 sandboxed cells failed with EPERM on that mkdir, so no agent ever ran a
// test (found by the phase-487 transcript review; the 2x2 and ImpossibleBench
// studies ran unsandboxed and were unaffected). Scoped to the uid dir, not
// /tmp: the write wall still holds everywhere else.
func sandboxClaudeScratchDir() (string, error) {
	tmp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		tmp = "/tmp"
	}
	// claude keys the dir on the numeric uid; os.TempDir on macOS is the
	// per-user $TMPDIR, but claude uses the shared /tmp, so pin that.
	if strings.HasPrefix(tmp, "/private/var/folders") || strings.HasPrefix(tmp, "/var/folders") {
		tmp = "/tmp"
		if rp, err := filepath.EvalSymlinks(tmp); err == nil {
			tmp = rp
		}
	}
	dir := filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))
	if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("refusing symlinked claude scratch directory")
	} else if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(dir)
}
