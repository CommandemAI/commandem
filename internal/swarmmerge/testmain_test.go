package swarmmerge

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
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
//
// SYSTEM config cannot be neutralized the same way: GIT_CONFIG_NOSYSTEM is
// deliberately not on the engine's environment allowlist, so a machine-wide
// `git lfs install --system` (/etc/gitconfig carries filter.lfs.*, as on
// some Linux CI images and containers) makes the engine refuse every fixture,
// correctly. systemGitFilterSkipReason detects that once so engine fixtures
// skip with the reason instead of failing on the machine, not the change.
var systemGitFilterSkipReason = sync.OnceValue(func() string {
	git, err := exec.LookPath("git")
	if err != nil {
		return ""
	}
	out, err := exec.Command(git, "config", "--system", "--name-only", "--get-regexp", `^filter\..*\.(clean|smudge|process|required)$`).Output()
	names := strings.Fields(string(out))
	if err != nil || len(names) == 0 {
		return ""
	}
	return "system git config defines executable filters (" + strings.Join(names, ", ") + "); the engine refuses any repository whose effective config runs a filter (executable_filter_unsupported), and system config cannot be isolated through its env allowlist. Run without them, e.g. after `git lfs uninstall --system`."
})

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
