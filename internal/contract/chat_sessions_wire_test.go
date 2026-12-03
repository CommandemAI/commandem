package contract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The shared fixture contract/fixtures/chat_sessions/normal.json is what the
// iOS, Android and web decoders are tested against. Pin it to the real Go
// encoder (the bytes GET /api/sessions writes), so a fixture that drifts from
// what the server sends, or an encoder rename of source_project or
// workbench_agent, fails here (task t-0f3a22bb, Mission m-8440db10).
func TestChatSessionsFixtureIsTheGoEncoderOutput(t *testing.T) {
	last := time.Date(2026, 10, 14, 12, 0, 0, 0, time.UTC)
	resp := SessionsResponse{
		Project: "Commandem", Provider: "claude",
		Sessions: []ChatSession{
			{ID: "sess_8f3a21", Provider: "claude", Title: "Fix the dispatch 403 message", LastActivity: &last, Messages: 42},
			{ID: "sess_1c77bb", Provider: "claude", Title: "Android P1 review", Messages: 7,
				SourceProject: "Commandem-claude-805-web", WorkbenchAgent: "claude-805-web"},
		},
	}
	encoded, err := json.Marshal(resp)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(fixtureDir, "chat_sessions", "normal.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got, want any
	if err := json.Unmarshal(encoded, &got); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fixture differs from the Go encoder output.\nencoder: %s\nfixture: %s", encoded, raw)
	}
	// The wire names, exactly: lower snake case, and absent when empty.
	for _, name := range []string{`"source_project":`, `"workbench_agent":`} {
		if strings.Count(string(encoded), name) != 1 {
			t.Fatalf("want exactly one %s in %s", name, encoded)
		}
	}
	plain, _ := json.Marshal(resp.Sessions[0])
	if strings.Contains(string(plain), "source_project") || strings.Contains(string(plain), "workbench_agent") {
		t.Fatalf("an ordinary session must omit both fields: %s", plain)
	}
}
