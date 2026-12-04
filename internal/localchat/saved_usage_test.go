package localchat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The streamed result event is the only place a local turn's token counts
// lived, so the Usage pane could not read them. The saved assistant line now
// carries what the server reported, and the working directory so a reader can
// attribute it to a project. A server that reports nothing saves no counts
// (unknown, not zero).
func TestSavedAssistantLineCarriesReportedTokens(t *testing.T) {
	for _, tc := range []struct {
		name     string
		usage    string
		wantIn   int
		wantOut  int
		reported bool
	}{
		{"reported", `,"usage":{"prompt_tokens":19,"completion_tokens":4}`, 19, 4, true},
		{"not reported", ``, 0, 0, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			wd := t.TempDir()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Synthetic answer\"}}]%s}\n\n", tc.usage)
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer server.Close()
			var id string
			err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: wd, Prompt: "Synthetic prompt", Model: "synthetic-model", BaseURL: server.URL}, func(e Event) {
				if e.Event == "session" {
					id = e.Session
				}
			})
			if err != nil || id == "" {
				t.Fatalf("turn did not run: %v %q", err, id)
			}
			raw, err := os.ReadFile(sessionPath(wd, id))
			if err != nil {
				t.Fatal(err)
			}
			var assistant map[string]any
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				var m map[string]any
				if json.Unmarshal([]byte(line), &m) == nil && m["role"] == "assistant" {
					assistant = m
				}
			}
			if assistant == nil {
				t.Fatalf("no saved assistant line in %s", raw)
			}
			_, hasUsage := assistant["usageReported"]
			if hasUsage != tc.reported {
				t.Fatalf("usageReported present = %v, want %v: %v", hasUsage, tc.reported, assistant)
			}
			if tc.reported {
				if int(assistant["promptTokens"].(float64)) != tc.wantIn || int(assistant["outputTokens"].(float64)) != tc.wantOut ||
					assistant["cwd"] != wd || assistant["model"] != "synthetic-model" {
					t.Fatalf("saved line = %v", assistant)
				}
			}
		})
	}
}
