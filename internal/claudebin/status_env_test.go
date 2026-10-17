package claudebin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStatusEnvAtReadOnlyAndProfileSanitization(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "")
	t.Setenv("CLAUDECODE", "parent")
	t.Setenv("CLAUDE_CODE_SSE_PORT", "123")
	t.Setenv("GIT_DIR", "/foreign")
	t.Setenv("CLAUDE_CONFIG_DIR", "/wrong")
	env := StatusEnvAt("/selected")
	found := false
	for _, kv := range env {
		if kv == "CLAUDE_CONFIG_DIR=/selected" {
			found = true
		}
		if strings.HasPrefix(kv, "CLAUDECODE=") || strings.HasPrefix(kv, "CLAUDE_CODE_SSE_PORT=") || strings.HasPrefix(kv, "GIT_DIR=") || kv == "CLAUDE_CONFIG_DIR=/wrong" {
			t.Fatal("profile/session environment leaked")
		}
	}
	if !found || os.Getenv("CLAUDE_CONFIG_DIR") != "/wrong" {
		t.Fatal("profile isolation changed parent")
	}
	if _, err := os.Stat(filepath.Join(home, "support")); !os.IsNotExist(err) {
		t.Fatal("status environment wrote stashguard state")
	}
}
