package swarmmerge

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain makes the fixtures independent of the developer's machine.
//
// TMPDIR: macOS hands out /var/folders, a symlink to /private/var. The engine
// deliberately refuses symlinked repository paths (branchDirectory /
// executeDirectory), so unresolved t.TempDir() fixtures failed on a real Mac
// as repository_binding_invalid while passing in a sandbox whose TMPDIR is
// already canonical (how they reached main green on 2026-10-18).
//
// HOME: the engine's "config" probe reads effective config with normal
// discovery (HOME is on its environment allowlist) and refuses any executable
// filter. A developer's global git-lfs install (filter.lfs.*) therefore made
// every fixture executable_filter_unsupported. Tests that exercise filters
// configure them repository-locally. The Go caches are pinned first so gate
// commands that run `go` keep using the real caches.
func TestMain(m *testing.M) {
	if dir, err := filepath.EvalSymlinks(os.TempDir()); err == nil {
		os.Setenv("TMPDIR", dir)
	}
	for _, k := range []string{"GOMODCACHE", "GOCACHE"} {
		if os.Getenv(k) == "" {
			if out, err := exec.Command("go", "env", k).Output(); err == nil {
				if v := strings.TrimSpace(string(out)); v != "" {
					os.Setenv(k, v)
				}
			}
		}
	}
	home, err := os.MkdirTemp("", "swarmmerge-test-home-*")
	if err == nil {
		os.Setenv("HOME", home)
	}
	code := m.Run()
	if err == nil {
		os.RemoveAll(home)
	}
	os.Exit(code)
}
