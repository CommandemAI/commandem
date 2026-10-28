package agents

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/reseed"
)

func TestCodexResumeReplaysBeforeReadyWithoutVendorTurn(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CODEX_HOME", root)
	// If opening history accidentally invokes Codex, the test must fail.
	t.Setenv("COMMANDEM_CODEX_BIN", filepath.Join(root, "does-not-exist"))
	dir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	meta, _ := json.Marshal(map[string]any{"type": "session_meta", "payload": map[string]string{"id": "saved-thread", "cwd": root}})
	seededPrompt, _ := json.Marshal(map[string]any{"type": "event_msg", "payload": map[string]string{
		"type": "user_message", "message": reseed.Compose("- keep the hard floor", "", "") + "previous prompt",
	}})
	data := string(meta) + "\n" + string(seededPrompt) + "\n" + `{"type":"event_msg","payload":{"type":"agent_message","message":"previous answer"}}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "rollout-date-saved-thread.jsonl"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"saved-thread", "missing-thread", "@latest"} {
		t.Run(id, func(t *testing.T) {
			var out strings.Builder
			if err := ChatViaAgent(context.Background(), codexAgent{}, ChatOpts{Project: "fixture", WorkingDir: root, ResumeID: id, PagedHistoryDisplay: true}, strings.NewReader(""), &out); err != nil {
				t.Fatal(err)
			}
			var events []ChatEvent
			for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
				var e ChatEvent
				if err := json.Unmarshal([]byte(line), &e); err != nil {
					t.Fatal(err)
				}
				events = append(events, e)
			}
			if events[len(events)-1].Event != "ready" {
				t.Fatalf("ready not last: %+v", events)
			}
			if id == "@latest" {
				if events[0].Resumed != "" {
					t.Fatal("claimed an unresolved latest was resumed")
				}
				return
			}
			if events[0].Resumed != id || events[1].Event != "session" || events[1].Session != id {
				t.Fatalf("lost requested identity: %+v", events)
			}
			if id == "saved-thread" {
				if len(events) != 6 || !events[2].Historical || events[2].Text != "previous prompt" || events[3].Text != "previous answer" || events[4].Event != "history_page" || events[4].HistoryPage == nil || events[4].HistoryPage.HasMore {
					t.Fatalf("replay: %+v", events)
				}
			} else if events[2].Event != "notice" {
				t.Fatal("missing transcript must be explained without switching sessions")
			}
		})
	}
}
