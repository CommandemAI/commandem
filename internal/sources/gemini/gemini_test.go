package gemini

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSessionsViaProjectRoot(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")

	// history/<proj>/.project_root maps the gemini project name -> cwd.
	hist := filepath.Join(home, ".gemini", "history", "myproj")
	os.MkdirAll(hist, 0o755)
	os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644)

	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	os.MkdirAll(chats, 0o755)
	// Event-sourced: the LAST $set.messages snapshot wins.
	sess := `{"sessionId":"g1","projectHash":"h","kind":"chat","modelId":"gemini-3-pro"}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"old"}]}]}}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"design the parser"}]},{"timestamp":"2026-06-19T10:00:05Z","type":"model","content":[{"text":"ok"}]}]}}
`
	os.WriteFile(filepath.Join(chats, "session-2026-06-19T10-00-g1.jsonl"), []byte(sess), 0o644)

	got, err := Sessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1: %+v", len(got), got)
	}
	if got[0].Source != "gemini" || got[0].ID != "g1" || got[0].Title != "design the parser" {
		t.Errorf("session = %+v, want gemini/g1/'design the parser' (latest snapshot)", got[0])
	}
	if got[0].Runtime != "gemini-cli" || got[0].Model != "gemini-3-pro" {
		t.Errorf("identity = %q/%q", got[0].Runtime, got[0].Model)
	}
}

func TestSessionsNoMatchingProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	os.MkdirAll(filepath.Join(home, ".gemini"), 0o755)
	got, _ := Sessions(filepath.Join(home, "Code", "nope"))
	if len(got) != 0 {
		t.Errorf("no matching project should yield no sessions, got %d", len(got))
	}
}

func TestDiscoverProjects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")
	os.MkdirAll(wd, 0o755)

	hist := filepath.Join(home, ".gemini", "history", "myproj")
	os.MkdirAll(hist, 0o755)
	os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd), 0o644)
	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	os.MkdirAll(chats, 0o755)
	os.WriteFile(filepath.Join(chats, "session-1.jsonl"), []byte(`{"sessionId":"g1"}`+"\n"), 0o644)
	os.WriteFile(filepath.Join(chats, "session-2.jsonl"), []byte(`{"sessionId":"g2"}`+"\n"), 0o644)

	got := DiscoverProjects()
	if len(got) != 1 || got[0].WorkingDir != filepath.Clean(wd) || got[0].SessionCount != 2 {
		t.Fatalf("DiscoverProjects = %+v, want 1 entry {%s, 2}", got, wd)
	}
}

func TestSearchSessionsFullTurns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	wd := filepath.Join(home, "Code", "proj")

	hist := filepath.Join(home, ".gemini", "history", "myproj")
	os.MkdirAll(hist, 0o755)
	os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd+"\n"), 0o644)

	chats := filepath.Join(home, ".gemini", "tmp", "myproj", "chats")
	os.MkdirAll(chats, 0o755)
	// Event-sourced: the LAST $set.messages snapshot is the full turn set.
	sess := `{"sessionId":"g1","kind":"chat"}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"stale"}]}]}}
{"$set":{"messages":[{"timestamp":"2026-06-19T10:00:00Z","type":"user","content":[{"text":"design the PARSER carefully"}]},{"timestamp":"2026-06-19T10:00:05Z","type":"model","content":[{"text":"here is the grammar"}]}]}}
`
	os.WriteFile(filepath.Join(chats, "session-g1.jsonl"), []byte(sess), 0o644)

	got, err := SearchSessions(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d sessions, want 1", len(got))
	}
	s := got[0]
	if s.Source != "gemini" || s.ID != "g1" {
		t.Errorf("session = %+v, want gemini/g1", s)
	}
	// The newest snapshot's two turns, not the stale one.
	if len(s.Turns) != 2 {
		t.Fatalf("got %d turns, want 2 (newest snapshot): %+v", len(s.Turns), s.Turns)
	}
	if s.Turns[0].Role != "user" || s.Turns[0].Text != "design the PARSER carefully" {
		t.Errorf("turn0 = %+v", s.Turns[0])
	}
	if s.Turns[1].Role != "assistant" || s.Turns[1].Text != "here is the grammar" {
		t.Errorf("turn1 = %+v (model should map to assistant)", s.Turns[1])
	}
}

func TestSearchSessionsAtKeepsNamedProfileIsolated(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("GEMINI_CLI_HOME", "")
	profileHome := t.TempDir()
	wd := filepath.Join(home, "Code", "proj")
	hist := filepath.Join(profileHome, ".gemini", "history", "named-project")
	if err := os.MkdirAll(hist, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hist, ".project_root"), []byte(wd), 0o644); err != nil {
		t.Fatal(err)
	}
	chats := filepath.Join(profileHome, ".gemini", "tmp", "named-project", "chats")
	if err := os.MkdirAll(chats, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `{"sessionId":"named"}
{"$set":{"messages":[{"timestamp":"2026-09-23T10:00:00Z","type":"user","content":[{"text":"named profile turn"}]}]}}
`
	if err := os.WriteFile(filepath.Join(chats, "session-named.jsonl"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := SearchSessionsAt(profileHome, wd)
	if err != nil || len(got) != 1 || got[0].ID != "named" {
		t.Fatalf("named Profile search = %+v, %v", got, err)
	}
	if defaultGot, err := SearchSessions(wd); err != nil || len(defaultGot) != 0 {
		t.Fatalf("default Profile leaked named history: %+v, %v", defaultGot, err)
	}
}
