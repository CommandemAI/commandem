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

// runShape streams the given SSE data payloads as the first reply, then a plain
// answer, and returns the tool calls the handler received and the final text.
func runShape(t *testing.T, payloads ...string) (calls []ToolCall, reply string, notices []string, err error) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		if n.Add(1) > 1 {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"done\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		for _, p := range payloads {
			fmt.Fprintf(w, "data: %s\n\n", p)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	err = RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "go", Model: "m", BaseURL: srv.URL,
		HandleTool: func(_ context.Context, c ToolCall) ToolResult {
			calls = append(calls, c)
			return ToolResult{Text: "ok"}
		}},
		func(e Event) {
			switch e.Event {
			case "message":
				reply = e.Text
			case "notice":
				notices = append(notices, e.Text)
			}
		})
	return
}

func tc(index int, id, name, args string) string {
	b := fmt.Sprintf(`{"index":%d`, index)
	if id != "" {
		b += fmt.Sprintf(`,"id":%q`, id)
	}
	b += `,"function":{`
	parts := []string{}
	if name != "" {
		parts = append(parts, fmt.Sprintf(`"name":%q`, name))
	}
	if args != "" {
		parts = append(parts, `"arguments":`+args)
	}
	return `{"choices":[{"delta":{"tool_calls":[` + b + strings.Join(parts, ",") + `}}]}}]}`
}

func TestShapeDriftIsReadOrNamedNeverDropped(t *testing.T) {
	// arguments as an object are read as that object's JSON.
	calls, _, _, err := runShape(t, tc(0, "c1", "read_file", `{"path":"a"}`))
	if err != nil || len(calls) != 1 || calls[0].Arguments != `{"path":"a"}` {
		t.Fatalf("object arguments: %+v %v", calls, err)
	}
	// content as an array of text parts is read.
	_, reply, _, err := runShape(t, `{"choices":[{"delta":{"content":[{"type":"text","text":"hello "},{"type":"text","text":"parts"}]}}]}`)
	if err != nil || reply != "hello parts" {
		t.Fatalf("content parts: %q %v", reply, err)
	}
	// an unreadable chunk produces a notice, not silence.
	_, _, notices, _ := runShape(t, `{"choices":[{"delta":{"content":`)
	if len(notices) != 1 || !strings.Contains(notices[0], "could not read") {
		t.Fatalf("notices = %v", notices)
	}
	// an unsupported content type is named.
	_, _, notices, _ = runShape(t, `{"choices":[{"delta":{"content":{"x":1}}}]}`)
	if len(notices) != 1 || !strings.Contains(notices[0], "unsupported type") {
		t.Fatalf("notices = %v", notices)
	}
}

func TestReusedIndexAndRepeatedNameDoNotMergeCalls(t *testing.T) {
	// Two calls on index 0 with different ids stay two calls.
	calls, _, _, _ := runShape(t, tc(0, "c1", "read_file", `"{\"path\":\"a\"}"`), tc(0, "c2", "read_file", `"{\"path\":\"b\"}"`))
	if len(calls) != 2 || calls[0].Name != "read_file" || calls[1].Name != "read_file" || calls[1].Arguments != `{"path":"b"}` {
		t.Fatalf("reused index with new id: %+v", calls)
	}
	// Two calls on index 0 with no ids: a new name after complete arguments starts a new call.
	calls, _, _, _ = runShape(t, tc(0, "", "read_file", `"{\"path\":\"a\"}"`), tc(0, "", "read_file", `"{\"path\":\"b\"}"`))
	if len(calls) != 2 || calls[0].Arguments != `{"path":"a"}` || calls[1].Arguments != `{"path":"b"}` {
		t.Fatalf("reused index without ids: %+v", calls)
	}
	// A name repeated in every chunk of ONE call is not concatenated.
	calls, _, _, _ = runShape(t, tc(0, "d1", "read_file", `"{\"path\":\"src/conf"`), tc(0, "", "read_file", `"ig.ini\"}"`))
	if len(calls) != 1 || calls[0].Name != "read_file" || calls[0].Arguments != `{"path":"src/config.ini"}` {
		t.Fatalf("repeated name: %+v", calls)
	}
	// A name streamed in pieces still concatenates (existing behaviour).
	calls, _, _, _ = runShape(t, tc(0, "e1", "read_", ""), tc(0, "", "file", `"{}"`))
	if len(calls) != 1 || calls[0].Name != "read_file" {
		t.Fatalf("split name: %+v", calls)
	}
	// Duplicate ids on two calls become distinct.
	calls, _, _, _ = runShape(t, tc(0, "dup", "read_file", `"{}"`), tc(1, "dup", "read_file", `"{}"`))
	if len(calls) != 2 || calls[0].ID == calls[1].ID {
		t.Fatalf("duplicate ids: %+v", calls)
	}
}

// reasoning_content (vLLM, llama.cpp, LM Studio) is read as reasoning, like
// delta.reasoning (scenario R4-b, U16).
func TestReasoningContentIsSurfacedAsThinking(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"working it out\"}}]}\n\ndata: {\"choices\":[{\"delta\":{\"content\":\"42\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	var thinking string
	err := RunTurnEvents(t.Context(), TurnOpts{WorkingDir: t.TempDir(), Project: "p", Prompt: "x", Model: "m", BaseURL: srv.URL},
		func(e Event) {
			if e.Event == "thinking" {
				thinking += e.Text
			}
		})
	if err != nil || thinking != "working it out" {
		t.Fatalf("err=%v thinking=%q", err, thinking)
	}
}

// A server that repeats the function name AND the same id on every chunk of one
// call must yield one call, not a phantom second one, even when the arguments
// are already complete in an earlier chunk.
func TestRepeatedNameWithSameIDIsOneCall(t *testing.T) {
	calls, _, _, _ := runShape(t, tc(0, "c1", "read_file", `"{\"path\":\"a\"}"`), tc(0, "c1", "read_file", ""), tc(0, "c1", "read_file", `""`))
	if len(calls) != 1 || calls[0].Name != "read_file" || calls[0].Arguments != `{"path":"a"}` {
		t.Fatalf("calls = %+v", calls)
	}
}
