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
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Var is the environment assignment that disables git's optional locks.
const Var = "GIT_OPTIONAL_LOCKS=0"

// Apply sets GIT_OPTIONAL_LOCKS=0 on cmd (keeping any Env already set, else
// the current process environment) and returns cmd. Call it only on
// read-only git invocations.
//
// It also pins core.fsmonitor=false and core.hooksPath=/dev/null (as
// GIT_CONFIG_* entries after any the caller set), because an observer never
// needs either, and a repository an agent can write must not make the app's
// own status poll run the agent's command.
func Apply(cmd *exec.Cmd) *exec.Cmd {
	if cmd.Env == nil {
		cmd.Env = os.Environ()
	}
	n := 0
	var env []string
	for _, e := range cmd.Env {
		if v, ok := strings.CutPrefix(e, "GIT_CONFIG_COUNT="); ok {
			if c, err := strconv.Atoi(v); err == nil && c > 0 {
				n = c
			}
			continue
		}
		env = append(env, e)
	}
	for _, kv := range [][2]string{{"core.fsmonitor", "false"}, {"core.hooksPath", os.DevNull}} {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", n, kv[0]), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", n, kv[1]))
		n++
	}
	cmd.Env = append(env, fmt.Sprintf("GIT_CONFIG_COUNT=%d", n), Var)
	return cmd
}
