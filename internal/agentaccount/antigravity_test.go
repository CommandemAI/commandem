package agentaccount

import (
	"os"
	"path/filepath"
	"testing"
)

func antigravityFixture(t *testing.T) (support, realHome string) {
	t.Helper()
	support, realHome = t.TempDir(), t.TempDir()
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("HOME", realHome)
	return support, realHome
}

func TestAntigravityAddListRemoveManagedHome(t *testing.T) {
	support, realHome := antigravityFixture(t)
	if err := os.WriteFile(filepath.Join(realHome, ".gitconfig"), []byte("[user]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Add("antigravity", "work")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	want := filepath.Join(support, "agent-accounts", "antigravity", "work")
	if p.Home != want || !p.Managed {
		t.Fatalf("profile = %+v, want home %s", p, want)
	}
	info, err := os.Stat(want)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("managed home must be 0700: %v %v", info, err)
	}
	// Overlay: symlink for what exists, nothing for what does not.
	if target, err := os.Readlink(filepath.Join(want, ".gitconfig")); err != nil || target != filepath.Join(realHome, ".gitconfig") {
		t.Fatalf(".gitconfig overlay = %q %v", target, err)
	}
	if _, err := os.Lstat(filepath.Join(want, ".ssh")); !os.IsNotExist(err) {
		t.Fatalf("absent source must be skipped: %v", err)
	}
	ps, err := List("antigravity")
	if err != nil || len(ps) != 2 || ps[0].Name != DefaultName || ps[1].Name != "work" {
		t.Fatalf("List = %+v %v", ps, err)
	}
	if ps[0].Home != realHome {
		t.Fatalf("default home = %q, want the real home %q", ps[0].Home, realHome)
	}
	// Default passes no override; a named profile passes its home.
	if got := ps[0].RuntimeHome("antigravity"); got != "" {
		t.Fatalf("default RuntimeHome = %q, want empty", got)
	}
	if got := ps[1].RuntimeHome("antigravity"); got != want {
		t.Fatalf("named RuntimeHome = %q, want %q", got, want)
	}
	if err := Remove("antigravity", "work"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("remove must preserve the directory: %v", err)
	}
	if ps, _ := List("antigravity"); len(ps) != 1 {
		t.Fatalf("after remove: %+v", ps)
	}
}
