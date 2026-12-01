package collabsync

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// A refusing `git` first on PATH stands in for the agent git shim, which
// refuses a hooks-path override. Internal helpers pass that override on
// purpose, so they must not resolve git through PATH.
func TestInternalGitCallsBypassPathShim(t *testing.T) {
	// The real shim lives under the support dir; the resolver leaves PATH's git
	// only when it is there (other PATH gits, such as test tripwires, are used).
	sup := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	shim := filepath.Join(sup, "bin")
	if err := os.MkdirAll(shim, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho refused-by-shim >&2\nexit 97\n"
	if err := os.WriteFile(filepath.Join(shim, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", shim+string(os.PathListSeparator)+os.Getenv("PATH"))
	repo := t.TempDir()
	if out, err := exec.Command(realGit(), "init", "-q", repo).CombinedOutput(); err != nil {
		t.Fatalf("init: %v %s", err, out)
	}
	if _, err := (gitSyncRunner{root: repo}).run(context.Background(), 10*time.Second, "rev-parse", "--git-dir"); err != nil {
		t.Fatalf("sync runner went through the PATH shim: %v", err)
	}
	if _, code, err := (gitWorkspaceReader{root: repo}).run(context.Background(), "rev-parse", "--git-dir"); err != nil || code != 0 {
		t.Fatalf("workspace reader went through the PATH shim: code %d err %v", code, err)
	}
}
