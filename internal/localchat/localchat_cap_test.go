package localchat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

// The 12-round cap holds for localchat itself (it was asserted only for the
// API-profile loop): a model that calls a tool on every request gets exactly 12
// requests, then a named error, and the 12 tool calls were the last to run.
func TestToolLoopStopsAtTwelveRounds(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c%d\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{\\\"path\\\":\\\"a\\\"}\"}}]}}]}\n\ndata: [DONE]\n\n", k)
	}))
	defer srv.Close()
	executed := 0
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "loop", Model: "m", BaseURL: srv.URL,
		HandleTool: func(context.Context, ToolCall) ToolResult { executed++; return ToolResult{Text: "ok"} }}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "12-round safety limit") {
		t.Fatalf("err = %v", err)
	}
	if requests.Load() != 12 || executed != 12 {
		t.Fatalf("%d requests, %d tool executions; want 12 and 12", requests.Load(), executed)
	}
}
