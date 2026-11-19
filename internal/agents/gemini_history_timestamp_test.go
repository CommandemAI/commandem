package agents

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeminiReplayUsesOnlyRecordedMessageTimes(t *testing.T) {
	home, cwd := t.TempDir(), t.TempDir()
	project := filepath.Join(home, ".gemini", "tmp", "fixture")
	chats := filepath.Join(project, "chats")
	if err := os.MkdirAll(chats, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".project_root"), []byte(cwd), 0600); err != nil {
		t.Fatal(err)
	}
	const transcript = `{"sessionId":"fixture-session"}
{"id":"u1","type":"user","content":"first","timestamp":"2026-11-17T12:01:00.123Z"}
{"id":"m1","type":"gemini","content":"second","timestamp":"2026-11-17T12:02:00Z"}
{"id":"m2","type":"gemini","content":"untimed assistant"}
{"id":"u2","type":"user","content":"invalid time","timestamp":"invalid"}
`
	if err := os.WriteFile(filepath.Join(chats, "session-fixture.jsonl"), []byte(transcript), 0600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	opts := ChatOpts{Project: "fixture", WorkingDir: cwd, AgentHome: home, ResumeID: "fixture-session"}
	if err := ChatViaAgent(t.Context(), geminiAgent{}, opts, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"first": "2026-11-17T12:01:00.123Z", "second": "2026-11-17T12:02:00Z",
		"untimed assistant": "", "invalid time": "",
	}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var event ChatEvent
		if err := json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatal(err)
		}
		if event.Event != "message" || !event.Historical {
			continue
		}
		if expected, ok := want[event.Text]; !ok || event.Ts != expected {
			t.Errorf("historical row %q has time %q, want %q", event.Text, event.Ts, expected)
		}
		delete(want, event.Text)
	}
	if len(want) != 0 {
		t.Fatalf("missing historical rows: %v", want)
	}
}
