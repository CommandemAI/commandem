package codex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestListSessionsProjectModernLegacyAndOrdering(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	root := filepath.Join(home, "sessions")
	os.MkdirAll(root, 0700)
	write := func(id, cwd string, modern bool, when time.Time) {
		t.Helper()
		f, err := os.Create(filepath.Join(root, "rollout-"+id+".jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		enc := json.NewEncoder(f)
		enc.Encode(map[string]any{"type": "session_meta", "payload": map[string]string{"id": id, "cwd": cwd}})
		enc.Encode(map[string]any{"type": "event_msg", "payload": map[string]string{"type": "user_message", "message": "fix the picker"}})
		if modern {
			enc.Encode(map[string]any{"type": "response_item", "payload": map[string]any{"type": "message", "role": "user", "content": []map[string]string{{"type": "input_text", "text": "fix the picker"}}}})
		}
		f.Close()
		os.Chtimes(f.Name(), when, when)
	}
	write("old", "/repo", false, time.Unix(1, 0))
	write("new", "/repo", true, time.Unix(2, 0))
	write("foreign", "/other", true, time.Unix(3, 0))
	sessions, err := ListSessions("/repo")
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 2 || sessions[0].ID != "new" || sessions[1].ID != "old" {
		t.Fatalf("wrong scoped order: %+v", sessions)
	}
	for _, s := range sessions {
		if s.Provider != "codex" || s.Messages != 1 || s.Title != "fix the picker" {
			t.Fatalf("bad metadata or duplicate message: %+v", s)
		}
	}
	empty, err := ListSessions("/empty")
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty: %+v %v", empty, err)
	}
}
