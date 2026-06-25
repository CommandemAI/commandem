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
	sess := `{"sessionId":"g1","projectHash":"h","kind":"chat"}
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
