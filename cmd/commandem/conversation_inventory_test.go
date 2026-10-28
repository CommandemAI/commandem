package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/suggest"
)

func TestConversationInventoryPreservesProviderProfileOwnership(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	workingDir := filepath.Join(home, "repo_with_under_score")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}

	writeReplayClaudeSession(t, workingDir, "claude-default", "review provider parity")
	writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, "same-native")
	codexWork, err := agentaccount.Add("codex", "work")
	if err != nil {
		t.Fatal(err)
	}
	writeCodexAccountSession(t, codexWork.Home, workingDir, "same-native")
	writeCodexAccountSession(t, codexWork.Home, workingDir, "work-native")
	geminiPersonal, err := agentaccount.Add("gemini", "personal")
	if err != nil {
		t.Fatal(err)
	}
	writeReplayGeminiSession(t, geminiPersonal.Home, workingDir, "gemini-personal", "review Gemini history")
	if err := localchat.Append(workingDir, "local-default", "user", "review local history"); err != nil {
		t.Fatal(err)
	}
	if err := localchat.Append(workingDir, "local-default", "assistant", "done"); err != nil {
		t.Fatal(err)
	}

	got := gatherConversationInventory(workingDir, 0, 20)
	owners := map[string]bool{}
	for _, session := range got {
		owners[session.Source+"@"+session.Profile+":"+session.ID] = true
	}
	for _, want := range []string{
		"claude@default:claude-default",
		"codex@default:same-native",
		"codex@work:same-native",
		"codex@work:work-native",
		"gemini@personal:gemini-personal",
		"local@default:local-default",
	} {
		if !owners[want] {
			t.Fatalf("inventory owners = %v, missing %s", owners, want)
		}
	}
	if len(owners) != 6 {
		t.Fatalf("inventory owners = %v, want exactly six fixtures", owners)
	}

	// The actual chip transport consumes this inventory, not a parallel test
	// seam. JSON provenance lets the desktop explain where a prompt came from.
	name := "provider-suggest-fixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: workingDir}); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "suggest", "--json", "--limit", "10", name)
	if code != 0 {
		t.Fatalf("suggest code=%d output=%s", code, output)
	}
	var envelope struct {
		Suggestions []suggest.Suggestion `json:"suggestions"`
	}
	if err := json.Unmarshal([]byte(output), &envelope); err != nil {
		t.Fatalf("suggest JSON: %v\n%s", err, output)
	}
	providerProfiles := map[string]bool{}
	for _, suggestion := range envelope.Suggestions {
		providerProfiles[suggestion.Provider+"@"+suggestion.Profile] = true
	}
	for _, want := range []string{"claude@default", "codex@work", "gemini@personal", "local@default"} {
		if !providerProfiles[want] {
			t.Fatalf("suggestion provenance = %v, missing %s", providerProfiles, want)
		}
	}
}

func TestConversationInventoryBoundsSessionsAndTurns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	workingDir := filepath.Join(home, "repo")
	if err := os.MkdirAll(workingDir, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second", "third"} {
		writeCodexAccountSession(t, filepath.Join(home, ".codex"), workingDir, id)
	}
	got := gatherConversationInventory(workingDir, 2, 1)
	if len(got) != 2 {
		t.Fatalf("sessions = %d, want bounded 2", len(got))
	}
	for _, session := range got {
		if len(session.Turns) != 1 {
			t.Fatalf("%s turns = %d, want bounded 1", session.ID, len(session.Turns))
		}
	}
}

func TestBoundConversationCandidatesKeepsProviderProfilesReachable(t *testing.T) {
	now := time.Now()
	candidates := []conversationCandidate{
		{provider: "claude", profile: "default", id: "c-new", lastActivity: now},
		{provider: "claude", profile: "default", id: "c-mid", lastActivity: now.Add(-time.Minute)},
		{provider: "claude", profile: "default", id: "c-old", lastActivity: now.Add(-2 * time.Minute)},
		{provider: "codex", profile: "work", id: "x", lastActivity: now.Add(-3 * time.Minute)},
		{provider: "gemini", profile: "personal", id: "g", lastActivity: now.Add(-4 * time.Minute)},
	}
	got := boundConversationCandidates(candidates, 3)
	owners := map[string]bool{}
	for _, candidate := range got {
		owners[candidate.provider+"@"+candidate.profile] = true
	}
	for _, want := range []string{"claude@default", "codex@work", "gemini@personal"} {
		if !owners[want] {
			t.Fatalf("bounded owners = %v, missing %s", owners, want)
		}
	}
}
