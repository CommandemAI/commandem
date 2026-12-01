package collabsync

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/support"
)

// resolveGit finds the git binary internal calls exec. Tests that simulate a
// missing or hostile git by narrowing PATH swap it for a PATH lookup.
var resolveGit = gitOffPathShim

// gitOffPathShim keeps the historical PATH lookup (batch W: the CLI and e2e
// tests plant a tripwire git on PATH and expect these calls to reach it) and
// leaves it only when PATH's git is the agent shim inside the support dir,
// which would refuse the hooks-path override these calls pass on purpose.
func gitOffPathShim() (string, error) {
	p, err := exec.LookPath("git")
	if err != nil {
		return "", err
	}
	rp, e := filepath.EvalSymlinks(p)
	if e != nil {
		rp = p
	}
	if sup := support.Dir(); sup != "" {
		root := filepath.Clean(sup) + string(os.PathSeparator)
		if strings.HasPrefix(rp, root) || strings.HasPrefix(p, root) {
			return gitbin.Path()
		}
	}
	// A shim installed by another session lives under the REAL support dir
	// while this process may run with a private COMMANDEM_SUPPORT_DIR (every
	// test entry point does), so the prefix test above misses it. The shim's
	// directory is a fixed name, so match that too. Only the guard's own
	// stashguard/bin directory is redirected; a planted tripwire elsewhere on
	// PATH is still reached.
	sep := string(os.PathSeparator)
	for _, c := range []string{p, rp} {
		if strings.Contains(filepath.Dir(c)+sep, sep+"stashguard"+sep+"bin"+sep) {
			return gitbin.Path()
		}
	}
	return p, nil
}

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
