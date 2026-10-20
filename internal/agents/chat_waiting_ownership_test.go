package agents

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestChatWaitingConversationOwnershipAndCopies(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, owner := range []string{"pane-one", "pane-two"} {
		if err := s.SetChatWaitingInput("P", "codex", true, owner); err != nil {
			t.Fatal(err)
		}
	}
	copy := s.Get("P")
	delete(copy.ChatWaitingOwners, "pane-two")
	if len(s.Get("P").ChatWaitingOwners) != 2 {
		t.Fatal("Get exposed live owner map")
	}
	if err := s.SetChatWaitingInput("P", "codex", false, "pane-one"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatWaitingInput("P", "codex", false, "unrelated-pane"); err != nil {
		t.Fatal(err)
	}
	s, err = LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s.Get("P")
	if !got.ChatWaitingInput || len(got.ChatWaitingOwners) != 1 || got.ChatWaitingOwners["pane-two"] != "codex" {
		t.Fatal("same-provider sibling did not survive clear/reload")
	}
	if err := s.SetChatWaitingInput("P", "codex", false, "pane-two"); err != nil {
		t.Fatal(err)
	}
	if got := s.Get("P"); got.ChatWaitingInput || got.ChatWaitingAgent != "" || got.ChatWaitingOwners != nil {
		t.Fatal("final owned clear did not remove the observation")
	}
	if err := s.SetChatWaitingInput("never-used", "codex", false, "empty-pane"); err != nil {
		t.Fatal(err)
	}
	if s.Get("never-used") != nil {
		t.Fatal("closing unused pane created a task row")
	}
}

func TestChatWaitingOwnerLimit(t *testing.T) {
	s, err := LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 128; i++ {
		if err := s.SetChatWaitingInput("P", "codex", true, fmt.Sprintf("owner-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SetChatWaitingInput("P", "codex", true, "overflow"); err == nil {
		t.Fatal("unbounded waiting owner growth")
	}
	if len(s.Get("P").ChatWaitingOwners) != 128 {
		t.Fatal("refused owner changed the existing set")
	}
	if err := s.SetChatWaitingInput("P", "codex", false, "owner-000"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatWaitingInput("P", "codex", true, "replacement"); err != nil {
		t.Fatal(err)
	}
}

func TestChatWaitingSiblingClear(t *testing.T) {
	s, err := LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct {
		agent   string
		waiting bool
	}{
		{"codex", true}, {"gemini", true}, {"codex", false},
	} {
		if err := s.SetChatWaitingInput("P", row.agent, row.waiting); err != nil {
			t.Fatal(err)
		}
	}
	got := s.Get("P")
	if got == nil || !got.ChatWaitingInput || got.ChatWaitingAgent != "gemini" {
		t.Fatalf("one proxy cleared a sibling wait: %+v", got)
	}
}

func TestChatWaitingDoesNotRefreshAgentTask(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agents.json")
	const fixture = `{"schema_version":2,"agents":{"P":{"project":"P","phase":"executing","task":"synthetic old task","updated_at":"2000-01-01T00:00:00Z"}},"runs":[]}`
	if err := os.WriteFile(path, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	before := s.Get("P").UpdatedAt
	if err := s.SetChatWaitingInput("P", "codex", true); err != nil {
		t.Fatal(err)
	}
	got := s.Get("P")
	if !got.UpdatedAt.Equal(before) || got.Task != "synthetic old task" || got.Phase != Executing {
		t.Fatalf("chat observation changed the unrelated task freshness: before=%s after=%s", before.Format(time.RFC3339), got.UpdatedAt.Format(time.RFC3339))
	}
}

func TestChatWaitingSurvivesUnrelatedTaskUpdate(t *testing.T) {
	s, err := LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetChatWaitingInput("P", "codex", true); err != nil {
		t.Fatal(err)
	}
	if err := s.Set(&State{Project: "P", Task: "different task", Phase: Running}); err != nil {
		t.Fatal(err)
	}
	got := s.Get("P")
	if !got.ChatWaitingInput || got.ChatWaitingAgent != "codex" {
		t.Fatal("an unrelated task replacement erased the chat observation")
	}
}
