package agents

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A one-shot caller (the /api/chat shape) writes one message and closes
// stdin. An interactive-capable adapter must still run that turn to its
// result instead of cancelling it on EOF.
func TestChatViaAgentMessageThenEOFRunsInteractiveLocalTurn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond) // EOF is read well before the reply
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"PONG\"}}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "fake")
	agent, ok := LookupTurnAgent("local")
	if !ok {
		t.Fatal("no local agent")
	}
	var out bytes.Buffer
	err := ChatViaAgent(t.Context(), agent, ChatOpts{Project: "fixture", WorkingDir: t.TempDir(), Mode: "default", InteractiveApproval: true},
		strings.NewReader("{\"text\":\"Reply PONG\"}\n"), &out)
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if !strings.Contains(out.String(), "PONG") || !strings.Contains(out.String(), `"event":"result"`) {
		t.Fatalf("turn did not run after message+EOF; output:\n%s", out.String())
	}
}
