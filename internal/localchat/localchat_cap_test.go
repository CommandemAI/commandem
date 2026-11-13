package localchat

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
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
	if err == nil || !strings.Contains(err.Error(), "stalled") || !strings.Contains(err.Error(), "timed out") || !strings.Contains(err.Error(), "COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT") {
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

// Three identical invalid calls in a row stop the turn with a named reason
// (owner decision 2026-11-13, scenario L6). A different call in between resets
// the count.
func TestThreeIdenticalInvalidCallsStopTheLoop(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := requests.Add(1)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"c%d\",\"function\":{\"name\":\"write_file\",\"arguments\":\"{}\"}}]}}]}\n\ndata: [DONE]\n\n", k)
	}))
	defer srv.Close()
	invalid := func(context.Context, ToolCall) ToolResult {
		return ToolResult{Text: "Invalid write_file request: unsupported tool", IsError: true}
	}
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: srv.URL, HandleTool: invalid}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "repeated identical invalid tool call") || requests.Load() != 3 {
		t.Fatalf("err=%v requests=%d", err, requests.Load())
	}
	// Valid results reset the count: the 12-round cap, not the retry rule, ends this one.
	requests.Store(0)
	ok := func(context.Context, ToolCall) ToolResult { return ToolResult{Text: "fine"} }
	err = RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: srv.URL, HandleTool: ok}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "12-round") {
		t.Fatalf("valid repeats: %v", err)
	}
}

// Stop between two calls of one message: the second call is not run (scenario
// T3, U21).
func TestStopBetweenCallsSkipsTheRest(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) > 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		for i := 0; i < 2; i++ {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":\"c%d\",\"function\":{\"name\":\"read_file\",\"arguments\":\"{}\"}}]}}]}\n\n", i, i)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	ran := 0
	_ = RunTurnEvents(ctx, TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: srv.URL,
		HandleTool: func(context.Context, ToolCall) ToolResult { ran++; cancel(); return ToolResult{Text: "ok"} }}, func(Event) {})
	if ran != 1 {
		t.Fatalf("%d calls ran after Stop, want 1", ran)
	}
}

// Time to the first byte is a separate, longer allowance than the idle limit, so
// a cold model load is not killed by the idle limit; each message names its
// limit and override, and an override in effect is disclosed as a notice.
func TestFirstByteAllowanceIsSeparateAndMessagesNameTheOverride(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT", "200ms")
	t.Setenv("COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT", "3s")
	cold := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(600 * time.Millisecond) // longer than the idle limit, shorter than first-byte
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"loaded\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer cold.Close()
	var notices []string
	var reply string
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: cold.URL},
		func(e Event) {
			if e.Event == "notice" {
				notices = append(notices, e.Text)
			}
			if e.Event == "message" {
				reply = e.Text
			}
		})
	if err != nil || reply != "loaded" {
		t.Fatalf("cold load was cut off: err=%v reply=%q", err, reply)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT=200ms") || !strings.Contains(notices[0], "COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT=3s") {
		t.Fatalf("override notice = %v", notices)
	}

	t.Setenv("COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT", "300ms")
	release := make(chan struct{})
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer silent.Close()
	defer close(release)
	err = RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: silent.URL}, func(Event) {})
	if err == nil || !strings.Contains(err.Error(), "before the first byte") || !strings.Contains(err.Error(), "COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT") {
		t.Fatalf("first-byte message = %v", err)
	}
}
