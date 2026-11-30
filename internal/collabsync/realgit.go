package collabsync

import (
	"os/exec"

	"github.com/CommandemAI/commandem/internal/gitbin"
)

// resolveGit finds the git binary internal calls exec. Tests that simulate a
// missing or hostile git by narrowing PATH swap it for a PATH lookup.
var resolveGit = gitbin.Path

// realGit is the real git binary, never the agent git shim on PATH: these
// internal calls pass a hooks-path override to /dev/null on purpose, which
// the shim would (correctly) refuse for an agent.
func realGit() string {
	if p, err := resolveGit(); err == nil {
		return p
	}
	return "git"
}

// pathGit resolves git through PATH only (test seam).
func pathGit() (string, error) { return exec.LookPath("git") }
