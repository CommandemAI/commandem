package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
)

// chatsearch read only the default codex root, so work done under a named
// profile (codex-accounts/<name>) was invisible to cross-agent search.
func TestChatSearchReadsNamedCodexAccounts(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CODEX_HOME", "")
	workingDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	named, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "default-thread")
	writeCodexAccountSession(t, named.Home, workingDir, "work-thread")

	got := map[string]int{}
	for _, cs := range gatherConvSessions(workingDir) {
		if cs.Source == "codex" {
			got[cs.ID]++
		}
	}
	if got["default-thread"] != 1 || got["work-thread"] != 1 || len(got) != 2 {
		t.Fatalf("codex sessions = %v, want default-thread and work-thread once each", got)
	}
}
