package activity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestInstructionChangesAppearInLogWithoutBadge(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	p := instructions.DefaultPaths()
	if err := os.MkdirAll(filepath.Dir(p.Changes), 0o700); err != nil {
		t.Fatal(err)
	}
	ev := instructions.Event{ID: "instr:a:1", TS: time.Now(), Project: "a", File: "CLAUDE.md", Kind: "repo",
		Title: "CLAUDE.md changed in a (your commit abc1234). 1 lines added, 0 removed.", Detail: "+ hello", Alert: false}
	b, _ := json.Marshal(ev)
	if err := os.WriteFile(p.Changes, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	got := instructionChangeEvents([]registry.ProjectConfig{{Name: "a"}})
	if len(got) != 1 || got[0].Kind != "instruction_change" || got[0].Detail != "+ hello" {
		t.Fatalf("got %+v", got)
	}
	if other := instructionChangeEvents([]registry.ProjectConfig{{Name: "b"}}); len(other) != 0 {
		t.Fatalf("other project's change leaked: %+v", other)
	}
	if sig := ClassifySignificance(got[0].Kind, got[0].Title, nil); sig != "" {
		t.Fatalf("significance %q, want empty (no badge)", sig)
	}
}

// An unaccepted alert asks for review (Accept); an untrusted-clone notice
// offers Trust; an accepted alert and a quiet owner edit offer neither.
func TestInstructionChangeEventsOfferAcceptAndTrust(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	p := instructions.DefaultPaths()
	if err := os.MkdirAll(filepath.Dir(p.Changes), 0o700); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	for _, e := range []instructions.Event{
		{ID: "run", Project: "a", File: "AGENTS.md", Change: "modified", Alert: true, TS: time.Now()},
		{ID: "done", Project: "a", File: "AGENTS.md", Change: "modified", Alert: true, TS: time.Now()},
		{ID: "clone", Project: "a", File: "CLAUDE.md", Change: "untrusted_clone", TS: time.Now()},
		{ID: "mine", Project: "a", File: "CLAUDE.md", Change: "modified", TS: time.Now()},
	} {
		b, _ := json.Marshal(e)
		lines = append(lines, append(b, '\n')...)
	}
	if err := os.WriteFile(p.Changes, lines, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := instructions.Accept(p, "done", true); err != nil {
		t.Fatal(err)
	}
	got := map[string]Event{}
	for _, e := range instructionChangeEvents([]registry.ProjectConfig{{Name: "a"}}) {
		got[e.ID] = e
	}
	if !got["run"].NeedsReview || got["done"].NeedsReview || got["mine"].NeedsReview || got["clone"].NeedsReview {
		t.Fatalf("needs_review wrong: %+v", got)
	}
	if got["clone"].TrustFile != "CLAUDE.md" || got["run"].TrustFile != "" || got["mine"].TrustFile != "" {
		t.Fatalf("trust_file wrong: %+v", got)
	}
}
