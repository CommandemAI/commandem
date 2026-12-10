package policy

import (
	"path/filepath"
	"testing"
)

// Owner 2026-12-10: every card offers remember for this project and for all
// projects; one-time-only is a bug. A command run from outside the project
// root still gets an exact-command rule, bound to that directory. Files still
// need a one-time approval outside the project.
func TestGrantCommandOutsideProjectIsDirectoryBound(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	root, other, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	const cmd = "npx wrangler pages deploy build/client --project-name example-account 2>&1 | tail -1"
	const want = "npx wrangler pages deploy build/client --project-name example-account"
	acts, err := GrantCommand(root, other, cmd)
	if err != nil || len(acts) != 1 || acts[0].Resource != want {
		t.Fatalf("GrantCommand outside root = %+v, %v", acts, err)
	}
	if err := AddGrant("any", "", "claude", "global", acts); err != nil {
		t.Fatal(err)
	}
	if ok, _ := GrantsAllow("other-project", "", acts, false); !ok {
		t.Error("global rule must cover the same directory in another project")
	}
	elsewhereActs, _ := GrantCommand(root, elsewhere, cmd)
	if ok, _ := GrantsAllow("any", "", elsewhereActs, false); ok {
		t.Error("rule must not cover the same command in a different directory")
	}
	inRoot, _ := GrantCommand(root, root, cmd)
	if ok, _ := GrantsAllow("any", "", inRoot, false); ok {
		t.Error("rule must not cover the same command inside the project")
	}
	if _, err := GrantFiles(root, []string{filepath.Join(other, "f")}); err == nil {
		t.Error("file grants outside the project must still refuse")
	}
}
