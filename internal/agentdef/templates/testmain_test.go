package templates

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain resolves TMPDIR to its canonical path before any test runs.
// macOS hands out TMPDIR under /var/folders, a symlink to /private/var, and
// git reports the resolved path (rev-parse --absolute-git-dir). Fixtures here
// compare t.TempDir() against git's answer, and production code deliberately
// refuses symlinked repository paths, so an unresolved TMPDIR fails these
// tests on a real Mac while they pass in a sandbox whose TMPDIR is already
// canonical (how they reached main green on 2026-10-18/19).
func TestMain(m *testing.M) {
	if dir, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		os.Setenv("TMPDIR", dir)
	}
	os.Exit(m.Run())
}
