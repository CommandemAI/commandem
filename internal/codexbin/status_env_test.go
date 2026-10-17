package codexbin

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStatusEnvAtReadOnlyAndProfileIsolation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	t.Setenv("CODEX_HOME", "/wrong")
	env := StatusEnvAt("/fixture/codex", "/selected")
	found := false
	for _, kv := range env {
		if kv == "CODEX_HOME=/selected" {
			found = true
		}
		if kv == "CODEX_HOME=/wrong" {
			t.Fatal("wrong home retained")
		}
	}
	if !found || os.Getenv("CODEX_HOME") != "/wrong" {
		t.Fatal("profile isolation changed parent")
	}
	if _, err := os.Stat(filepath.Join(home, "support")); !os.IsNotExist(err) {
		t.Fatal("status environment wrote stashguard state")
	}
}
