package main

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/localchat"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestLocalSessionsListingAndViewContract(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	name := "local-history"
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: wd}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ role, text string }{
		{"user", "why is the picker empty?"},
		{"thinking", "inspect the session seam"},
		{"assistant", "the local provider was filtered out"},
	} {
		if err := localchat.Append(wd, "owned-local", row.role, row.text); err != nil {
			t.Fatal(err)
		}
	}

	code, out := execVerb(t, "sessions", "--agent", "local", "--json", name)
	if code != 0 {
		t.Fatalf("listing code=%d out=%s", code, out)
	}
	var got struct {
		Provider string                    `json:"provider"`
		Sessions []localchat.ListedSession `json:"sessions"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("listing JSON: %v\n%s", err, out)
	}
	if got.Provider != "local" || len(got.Sessions) != 1 {
		t.Fatalf("listing = %+v", got)
	}
	s := got.Sessions[0]
	if s.ID != "owned-local" || s.Provider != "local" || s.Title != "why is the picker empty?" || s.Messages != 3 {
		t.Fatalf("session = %+v", s)
	}

	code, out = execVerb(t, "sessions", "--agent", "local", "--view", "--json", "--session", "owned-local", name)
	if code != 0 {
		t.Fatalf("view code=%d out=%s", code, out)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 || !strings.Contains(lines[0], `"role":"user"`) ||
		!strings.Contains(lines[1], `"role":"thinking"`) || !strings.Contains(lines[2], `"role":"assistant"`) {
		t.Fatalf("view NDJSON = %q", out)
	}
}

func TestSessionsRejectsUnknownAgentWithLocalInGuidance(t *testing.T) {
	code, out := execVerb(t, "sessions", "--agent", "bogus", "anything")
	if code != 2 || !strings.Contains(out, "gemini, antigravity, grok, copilot, or local") {
		t.Fatalf("code=%d out=%q", code, out)
	}
}
