package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func writeCodexAccountSession(t *testing.T, home, workingDir, id string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "09", "21")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n"+
		"{\"timestamp\":\"2026-09-21T12:00:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"user_message\",\"message\":%q}}\n"+
		"{\"timestamp\":\"2026-09-21T12:01:00Z\",\"type\":\"event_msg\",\"payload\":{\"type\":\"agent_message\",\"message\":\"done\"}}\n",
		id, workingDir, "prompt from "+id)
	path := filepath.Join(dir, "rollout-test-"+id+".jsonl")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryAndGraphAggregateNamedCodexAccounts(t *testing.T) {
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
	// Reproduce the user's launch context: commandem itself is running inside
	// the named Codex profile, but History/GNN must still discover ~/.codex.
	t.Setenv("CODEX_HOME", named.Home)

	listed, err := listCodexSessionsAcrossAccounts(workingDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 2 {
		t.Fatalf("all-account history = %+v, want 2 sessions", listed)
	}
	owners := []string{listed[0].Account, listed[1].Account}
	sort.Strings(owners)
	if fmt.Sprint(owners) != "[default work]" {
		t.Fatalf("history account owners = %v, want [default work]", owners)
	}

	data, _, _, _ := gatherSessionData(registry.ProjectConfig{Name: "Fixture", WorkingDir: workingDir})
	if len(data) != 2 {
		t.Fatalf("all-account graph data = %+v, want 2 sessions", data)
	}
	owners = []string{data[0].Account, data[1].Account}
	sort.Strings(owners)
	if fmt.Sprint(owners) != "[default work]" {
		t.Fatalf("graph account owners = %v, want [default work]", owners)
	}
	graph := sessiongraph.Generate("Fixture", data, nil, nil)
	owners = []string{graph.Nodes[0].Account, graph.Nodes[1].Account}
	sort.Strings(owners)
	if fmt.Sprint(owners) != "[default work]" {
		t.Fatalf("graph node account owners = %v, want [default work]", owners)
	}
}
