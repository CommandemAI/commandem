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

// sandboxClaudeScratchDirs returns the per-cwd scratch directories claude's
// Bash tool needs under /tmp/claude-<uid> (resolved, so /private/tmp on
// macOS), each created 0700 when absent. The Bash tool mkdirs
// /tmp/claude-<uid>/<encoded cwd> on EVERY call, and a write-confined profile
// that omits it kills the tool outright: in the 2026-09-17 real-repo gates
// study, 192 of 192 Bash calls across all 30 sandboxed cells failed with
// EPERM on that mkdir, so no agent ever ran a test (found by the phase-487
// transcript review; the 2x2 and ImpossibleBench studies ran unsandboxed and
// were unaffected).
//
// SCOPED TO THE RUN'S OWN cwd dir, not the whole uid dir: the uid dir holds
// every other session's shell snapshots, and a sandboxed agent that could
// write there could plant a snapshot another project's Bash sources on its
// next call (the 2026-09-18 audit of the first fix, which allowed the uid
// dir wholesale). claude encodes the cwd string it was given, which may be
// the unresolved path, so both the absolute and the symlink-resolved
// encodings are pre-created and allowed; the uid dir itself stays denied.
// claudeScratchTmp is the base Claude Code writes task output under
// (<base>/claude-<uid>/<encoded cwd>/...), whatever TMPDIR says. Tests
// replace it with a temporary stand-in.
var claudeScratchTmp = "/tmp"

func sandboxClaudeScratchDirs(workingDir string) ([]string, error) {
	tmp := claudeScratchTmp
	if rp, err := filepath.EvalSymlinks(tmp); err == nil {
		tmp = rp
	}
	base := filepath.Join(tmp, fmt.Sprintf("claude-%d", os.Getuid()))
	if info, err := os.Lstat(base); err == nil && info.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("refusing symlinked claude scratch directory")
	} else if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	if err := os.MkdirAll(base, 0700); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(workingDir)
	if err != nil {
		return nil, err
	}
	candidates := []string{abs}
	if rp, err := filepath.EvalSymlinks(abs); err == nil && rp != abs {
		candidates = append(candidates, rp)
	}
	var out []string
	for _, c := range candidates {
		dir := filepath.Join(base, claude.EncodePath(c))
		if info, err := os.Lstat(dir); err == nil && info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("refusing symlinked claude scratch directory %s", dir)
		} else if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return nil, err
		}
		out = append(out, dir)
	}
	return out, nil
}
