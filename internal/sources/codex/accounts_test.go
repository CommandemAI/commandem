package codex

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestExplicitHomesKeepModelsSessionsAndHistoryIsolated(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0700); err != nil {
		t.Fatal(err)
	}
	homes := []string{filepath.Join(t.TempDir(), "first"), filepath.Join(t.TempDir(), "second")}
	for i, home := range homes {
		if err := os.MkdirAll(filepath.Join(home, "sessions", "2026", "09", "18"), 0700); err != nil {
			t.Fatal(err)
		}
		model := fmt.Sprintf("account-%d-model", i+1)
		cache := fmt.Sprintf(`{"models":[{"slug":%q}]}`, model)
		if err := os.WriteFile(filepath.Join(home, "models_cache.json"), []byte(cache), 0600); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("account-%d-thread", i+1)
		rollout := filepath.Join(home, "sessions", "2026", "09", "18", "rollout-test-"+id+".jsonl")
		body := fmt.Sprintf("{\"type\":\"session_meta\",\"payload\":{\"id\":%q,\"cwd\":%q}}\n"+
			"{\"type\":\"response_item\",\"payload\":{\"type\":\"message\",\"role\":\"user\",\"content\":[{\"type\":\"input_text\",\"text\":%q}]}}\n",
			id, repo, "prompt from "+id)
		if err := os.WriteFile(rollout, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}

	for i, home := range homes {
		cat, err := ModelsAt(home)
		if err != nil || len(cat.Models) != 1 || cat.Models[0] != fmt.Sprintf("account-%d-model", i+1) {
			t.Fatalf("home %d catalog=%+v err=%v", i, cat, err)
		}
		sessions, err := ListSessionsAt(home, repo)
		wantID := fmt.Sprintf("account-%d-thread", i+1)
		if err != nil || len(sessions) != 1 || sessions[0].ID != wantID {
			t.Fatalf("home %d sessions=%+v err=%v", i, sessions, err)
		}
		history, err := ReadHistoryAt(home, repo, wantID)
		if err != nil || len(history.Messages) != 1 || history.Messages[0].Text != "prompt from "+wantID {
			t.Fatalf("home %d history=%+v err=%v", i, history, err)
		}
		otherID := fmt.Sprintf("account-%d-thread", 2-i)
		if _, err := ReadHistoryAt(home, repo, otherID); err == nil {
			t.Fatalf("home %d crossed into %q", i, otherID)
		}
	}
}
