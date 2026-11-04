// Package gitro marks a git child process as a read-only observer.
//
// Trigger (2026-11-04): lane commits in workbenches failed twice with
// index.lock collisions and the lock was gone when checked. Plain
// `git status` / `git diff` opportunistically REFRESH the index and, when the
// stat data is stale, rewrite it under index.lock. A scheduled poller doing
// that races a real `git add`/`git commit`. GIT_OPTIONAL_LOCKS=0 makes git
// skip that opportunistic write. Required locks (add, commit, checkout) are
// unaffected, so only apply this to commands that must not write.
package gitro

import (
	"os"
	"os/exec"
)

// Var is the environment assignment that disables git's optional locks.
const Var = "GIT_OPTIONAL_LOCKS=0"

// Apply sets GIT_OPTIONAL_LOCKS=0 on cmd (keeping any Env already set, else
// the current process environment) and returns cmd. Call it only on
// read-only git invocations.
func Apply(cmd *exec.Cmd) *exec.Cmd {
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	cmd.Env = append(cmd.Env, Var)
	return cmd
}
