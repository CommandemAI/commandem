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

// A server that stalls mid-stream ends the turn with a named timeout instead of
// hanging (scenario T1, U13).
func TestStalledStreamEndsWithNamedTimeout(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT", "300ms")
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"partial\"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: srv.URL}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "stalled") || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("err = %v", err)
	}
}

// One assistant message may run at most maxCallsPerMessage calls; the overflow
// is refused by name but still answered (scenario P6, U4).
func TestToolCallFloodIsCappedPerMessage(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) > 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		for i := 0; i < 200; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":\"f%d\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]}}]}\n\n", i, i)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	executed, refused := 0, 0
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "flood", Model: "m", BaseURL: srv.URL,
		HandleTool: func(context.Context, ToolCall) ToolResult { executed++; return ToolResult{Text: "ok"} }},
		func(e Event) {
			if e.Event == "tool_result" && e.ToolError && strings.Contains(e.Text, "Too many tool calls") {
				refused++
			}
		})
	if err != nil || executed != maxCallsPerMessage || refused != 200-maxCallsPerMessage {
		t.Fatalf("err=%v executed=%d refused=%d", err, executed, refused)
	}
}
