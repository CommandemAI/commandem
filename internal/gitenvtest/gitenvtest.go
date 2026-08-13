// Package gitenvtest scrubs git's repo-pinning environment from a test
// process before any test runs.
//
// Why it exists (git-metadata corruption postmortem, 2026-08-13): git exports
// an ABSOLUTE GIT_DIR (plus GIT_INDEX_FILE and friends) into hook
// environments, and `go test ./...` runs under the pre-push hook. An absolute
// GIT_DIR overrides -C / cmd.Dir repo discovery, so a test fixture's
// carefully-pinned `git init --bare` / `git config user.*` / `git add -A`
// silently operates on the REAL repository: core.bare=true in the shared
// config (re-broken on every push, defeating every repair), a fixture
// identity replacing the author, and the pushing worktree's index
// phantom-staged as all-deleted. Reproduced end-to-end from these shapes.
//
// cmd/commandem and test/e2e have carried this scrub in their TestMains since
// 2026-07-04 (the "fails only under pre-commit" flake class); the git-shelling
// internal packages never got it. Every package whose tests shell git calls
// Scrub from a TestMain. The hook scripts also scrub at their choke points
// (scripts/git-hooks/pre-push, post-commit) -- this is the defense in depth
// for tests run under any OTHER hook or harness.
package gitenvtest

import (
	"os"
	"strings"
)

// Scrub removes every GIT_* variable from the process environment.
func Scrub() {
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GIT_") {
			if i := strings.IndexByte(kv, '='); i > 0 {
				os.Unsetenv(kv[:i])
			}
		}
	}
}
