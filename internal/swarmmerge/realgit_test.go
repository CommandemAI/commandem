package swarmmerge

import (
	"os"
	"path/filepath"
	"testing"
)

// Internal merge helpers pass a hooks-path override to /dev/null; the agent
// git shim refuses that, so they must never resolve git through PATH.
func TestInternalGitHelpersBypassPathShim(t *testing.T) {
	shim := t.TempDir()
	fake := filepath.Join(shim, "git")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexit 97\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	g, msg := newGuardGit(t.TempDir(), guardLimits{})
	if msg != "" || g.binary == fake {
		t.Fatalf("guard git resolved the PATH shim: %q %q", g.binary, msg)
	}
	b, msg := newBranchGit(t.TempDir())
	if msg != "" || b.binary == fake {
		t.Fatalf("branch git resolved the PATH shim: %q %q", b.binary, msg)
	}
	a, msg := newExecuteAdapter(ExecuteRequest{}, nil)
	if a != nil && a.binary == fake {
		t.Fatalf("execute adapter resolved the PATH shim (%q)", msg)
	}
}
