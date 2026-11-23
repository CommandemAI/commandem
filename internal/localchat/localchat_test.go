package localchat

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSessionRoundTripAndBoundedHistory(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := "/Users/dev/code/proj"
	id := NewSessionID()
	if err := Append(wd, id, "user", "hello"); err != nil {
		t.Fatal(err)
	}
	if err := Append(wd, id, "assistant", "hi"); err != nil {
		t.Fatal(err)
	}
	h, err := ReadHistory(wd, id)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.Messages) != 2 || h.Messages[0].Role != "user" || h.Messages[1].Text != "hi" {
		t.Fatalf("history = %+v", h.Messages)
	}
	if h.Truncated {
		t.Fatal("two messages must not truncate")
	}
	// A resume of an id with no record is an ERROR, never a silent fresh start.
	if _, err := ReadHistory(wd, "nope"); err == nil {
		t.Fatal("missing session must error")
	}
	if got := ListSessions(wd); len(got) != 1 || got[0] != id {
		t.Fatalf("sessions = %v", got)
	}
}

func TestListSessionInfoIsNewestFirstAndBounded(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	for _, row := range []struct{ id, role, text string }{
		{"older", "user", "first local question"},
		{"older", "assistant", "first answer"},
		{"newer", "user", "newest local question"},
	} {
		if err := Append(wd, row.id, row.role, row.text); err != nil {
			t.Fatal(err)
		}
	}
	old := sessionPath(wd, "older")
	oldTime := time.Now().Add(-time.Hour)
	if err := os.Chtimes(old, oldTime, oldTime); err != nil {
		t.Fatal(err)
	}
	rows, err := ListSessionInfo(wd)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].ID != "newer" || rows[1].ID != "older" {
		t.Fatalf("rows = %+v", rows)
	}
	if rows[1].Provider != "local" || rows[1].Title != "first local question" || rows[1].Messages != 2 {
		t.Fatalf("older metadata = %+v", rows[1])
	}
	if rows[1].Path != old || rows[1].LastActivity.IsZero() {
		t.Fatalf("path/activity missing: %+v", rows[1])
	}
}

func TestReadHistoryKeepsBoundedNewestTail(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	for i := 0; i < historyReplayCap+5; i++ {
		if err := Append(wd, "long", "user", fmt.Sprintf("row-%03d", i)); err != nil {
			t.Fatal(err)
		}
	}
	h, err := ReadHistory(wd, "long")
	if err != nil {
		t.Fatal(err)
	}
	if !h.Truncated || len(h.Messages) != historyReplayCap {
		t.Fatalf("history len=%d truncated=%v", len(h.Messages), h.Truncated)
	}
	if h.Messages[0].Text != "row-005" || h.Messages[len(h.Messages)-1].Text != "row-204" {
		t.Fatalf("wrong retained tail: first=%q last=%q", h.Messages[0].Text, h.Messages[len(h.Messages)-1].Text)
	}
}

// fakeServer speaks just enough OpenAI chat-completions SSE for a turn.
func fakeServer(t *testing.T, reply string, gotBody *[]byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"test-model-7b"}]}`)
	})
	mux.HandleFunc("/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		*gotBody = b.Bytes()
		w.Header().Set("Content-Type", "text/event-stream")
		for _, piece := range strings.SplitAfter(reply, " ") {
			chunk, _ := json.Marshal(map[string]any{
				"choices": []map[string]any{{"delta": map[string]string{"content": piece}}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	})
	return httptest.NewServer(mux)
}

func TestRunTurnStreamsPersistsAndResumes(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "")
	wd := t.TempDir()
	if err := os.WriteFile(filepath.Join(wd, "CLAUDE.md"),
		[]byte("Standing directive: be terse."), 0o644); err != nil {
		t.Fatal(err)
	}
	var body []byte
	srv := fakeServer(t, "the answer", &body)
	defer srv.Close()

	var out bytes.Buffer
	err := RunTurn(context.Background(), &out, TurnOpts{
		WorkingDir: wd, Project: "proj", Prompt: "what is it?",
		BaseURL: srv.URL + "/v1",
	})
	if err != nil {
		t.Fatalf("RunTurn: %v", err)
	}
	var kinds []string
	var sessionID, finalText string
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var e event
		if json.Unmarshal(line, &e) != nil {
			t.Fatalf("bad event line: %s", line)
		}
		kinds = append(kinds, e.Event)
		if e.Session != "" {
			sessionID = e.Session
		}
		if e.Event == "message" {
			finalText = e.Text
		}
	}
	if kinds[0] != "session" || kinds[len(kinds)-1] != "result" {
		t.Fatalf("event order = %v", kinds)
	}
	if finalText != "the answer" {
		t.Fatalf("final = %q", finalText)
	}
	// The request carried the DIRECTIVES (system prompt) + the picked model.
	if !bytes.Contains(body, []byte("be terse")) {
		t.Fatal("system prompt missing the project guide")
	}
	if !bytes.Contains(body, []byte("test-model-7b")) {
		t.Fatal("did not pick the server's listed model")
	}
	// Both turns persisted; a second turn resumes with the prior context.
	h, err := ReadHistory(wd, sessionID)
	if err != nil || len(h.Messages) != 2 {
		t.Fatalf("persisted = %+v err=%v", h.Messages, err)
	}
	out.Reset()
	if err := RunTurn(context.Background(), &out, TurnOpts{
		WorkingDir: wd, Project: "proj", Prompt: "and again?",
		ResumeID: sessionID, BaseURL: srv.URL + "/v1",
	}); err != nil {
		t.Fatalf("resume turn: %v", err)
	}
	if !bytes.Contains(body, []byte("what is it?")) {
		t.Fatal("resumed request lost the prior user turn")
	}
	h, _ = ReadHistory(wd, sessionID)
	if len(h.Messages) != 4 {
		t.Fatalf("after resume, persisted = %d msgs", len(h.Messages))
	}
}

func TestRunTurnEmptyReplyErrorsAndPersistsNothing(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	var body []byte
	srv := fakeServer(t, "", &body)
	defer srv.Close()
	var out bytes.Buffer
	err := RunTurn(context.Background(), &out, TurnOpts{
		WorkingDir: wd, Project: "p", Prompt: "hi", BaseURL: srv.URL + "/v1",
	})
	if err == nil || !strings.Contains(err.Error(), "empty reply") {
		t.Fatalf("want empty-reply error, got %v", err)
	}
	if got := ListSessions(wd); len(got) != 0 {
		t.Fatalf("a failed turn must persist nothing, got %v", got)
	}
}

// A reasoning model's in-band <think> blocks become thinking events (shown
// as thinking rows), never reply text -- markers split across stream chunks
// included (the incremental splitter's whole reason to exist).
func TestThinkSplitterAcrossChunks(t *testing.T) {
	var s thinkSplitter
	var got []thinkSegment
	for _, chunk := range []string{"<thi", "nk>weigh the", " options</th", "ink>the an", "swer"} {
		got = append(got, s.Feed(chunk)...)
	}
	got = append(got, s.Flush()...)
	var think, answer string
	for _, seg := range got {
		if seg.Thinking {
			think += seg.Text
		} else {
			answer += seg.Text
		}
	}
	if think != "weigh the options" || answer != "the answer" {
		t.Fatalf("think=%q answer=%q", think, answer)
	}
	// Unterminated think stays thinking to the end; plain text passes through.
	var u thinkSplitter
	segs := append(u.Feed("<think>never closed"), u.Flush()...)
	if len(segs) == 0 || !segs[len(segs)-1].Thinking {
		t.Fatalf("unterminated = %+v", segs)
	}
	var p thinkSplitter
	segs = append(p.Feed("just an answer"), p.Flush()...)
	if len(segs) != 1 || segs[0].Thinking || segs[0].Text != "just an answer" {
		t.Fatalf("plain = %+v", segs)
	}
}

func TestRunTurnSurfacesThinkingSeparately(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	var body []byte
	srv := fakeServer(t, "<think>hmm let me reason</think>the real answer", &body)
	defer srv.Close()
	var out bytes.Buffer
	if err := RunTurn(context.Background(), &out, TurnOpts{
		WorkingDir: wd, Project: "p", Prompt: "go",
		BaseURL: srv.URL + "/v1",
	}); err != nil {
		t.Fatal(err)
	}
	var sawThinking bool
	var final, sid string
	for _, line := range bytes.Split(bytes.TrimSpace(out.Bytes()), []byte("\n")) {
		var e event
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		if e.Event == "thinking" {
			sawThinking = true
		}
		if e.Event == "message" {
			final = e.Text
		}
		if e.Session != "" {
			sid = e.Session
		}
	}
	if !sawThinking || final != "the real answer" {
		t.Fatalf("thinking=%v final=%q", sawThinking, final)
	}
	if strings.Contains(final, "think") {
		t.Fatalf("reasoning leaked into the reply: %q", final)
	}
	// Persisted: user + thinking + assistant; the NEXT request must carry
	// only user/assistant (no "thinking" role on the wire).
	h, err := ReadHistory(wd, sid)
	if err != nil || len(h.Messages) != 3 || h.Messages[1].Role != "thinking" {
		t.Fatalf("history = %+v err=%v", h.Messages, err)
	}
	out.Reset()
	if err := RunTurn(context.Background(), &out, TurnOpts{
		WorkingDir: wd, Project: "p", Prompt: "and?", ResumeID: sid,
		BaseURL: srv.URL + "/v1",
	}); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(body, []byte(`"role":"thinking"`)) {
		t.Fatal("thinking role leaked into the request")
	}
}

func TestRunTurnToolLoopStreamsProposalAndFeedsResult(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	wd := t.TempDir()
	var bodies [][]byte
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := new(bytes.Buffer)
		_, _ = b.ReadFrom(r.Body)
		bodies = append(bodies, append([]byte(nil), b.Bytes()...))
		w.Header().Set("Content-Type", "text/event-stream")
		requests++
		if requests == 1 {
			// Name and arguments split across chunks, as OpenAI-compatible
			// servers are allowed to stream them.
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call-7\",\"function\":{\"name\":\"read_\",\"arguments\":\"{\\\"path\\\":\"}}]}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"name\":\"file\",\"arguments\":\"\\\"README.md\\\"}\"}}]}}],\"usage\":{\"prompt_tokens\":11,\"completion_tokens\":3}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"I read it.\"}}],\"usage\":{\"prompt_tokens\":19,\"completion_tokens\":4}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	var events []Event
	var calls []ToolCall
	err := RunTurnEvents(t.Context(), TurnOpts{
		WorkingDir: wd, Project: "fixture", Prompt: "read the readme", Model: "m", BaseURL: srv.URL,
		HandleTool: func(_ context.Context, call ToolCall) ToolResult {
			calls = append(calls, call)
			return ToolResult{Text: "contents from commandem"}
		},
	}, func(e Event) { events = append(events, e) })
	if err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0].ID != "call-7" || calls[0].Name != "read_file" || calls[0].Arguments != `{"path":"README.md"}` {
		t.Fatalf("calls = %+v", calls)
	}
	if len(bodies) != 2 || !bytes.Contains(bodies[0], []byte(`"tools"`)) ||
		!bytes.Contains(bodies[1], []byte(`"role":"tool"`)) || !bytes.Contains(bodies[1], []byte("contents from commandem")) {
		t.Fatalf("tool request/result did not round-trip: %q", bodies)
	}
	var sawTool, sawResult bool
	var terminal Event
	for _, e := range events {
		if e.Event == "tool" && e.ToolID == "call-7" {
			sawTool = true
		}
		if e.Event == "tool_result" && e.Text == "contents from commandem" {
			sawResult = true
		}
		if e.Event == "result" {
			terminal = e
		}
	}
	if !sawTool || !sawResult || terminal.UsageReported == nil || terminal.PromptTokens != 30 || terminal.OutputTokens != 7 {
		t.Fatalf("events = %+v", events)
	}
}

func TestBoundedGuidePreservesManagedDirectivesFromLongGuide(t *testing.T) {
	doc := "# Project architecture\n" + strings.Repeat("architecture detail\n", 1000) +
		"\n<!-- commandem:managed:start -->\n### Standing directives\n" +
		"## Isolate concurrent repository work\ncommandem workbench ls PROJECT\n" +
		"## Keep the roadmap current\ncommandem roadmap PROJECT\n" +
		"## Ask with options\noptions-multi\n" +
		"## Lessons from your own history\nold note\n<!-- commandem:managed:end -->\n"
	got := boundedGuide(doc, 600)
	if len(got) > 600 {
		t.Fatalf("bounded guide = %d bytes, want <= 600", len(got))
	}
	for _, want := range []string{"# Project architecture", "commandem workbench ls PROJECT", "commandem roadmap PROJECT", "options-multi"} {
		if !strings.Contains(got, want) {
			t.Errorf("bounded guide lost %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "old note") {
		t.Fatal("historical lesson displaced standing directives")
	}
}

func TestQwenTextToolFallbackUsesNormalToolLoop(t *testing.T) {
	const recorded = "I'll search for the function `ReadHistoryAt` in the Go files under `internal/sources/copilot` and then read the relevant file to find its declaration.\n\n<function=search>\n<parameter=glob>\ninternal/sources/copilot/**/*.go\n</parameter>\n<parameter=query>\nfunc ReadHistoryAt\n</parameter>\n</function>\n</tool_call>"
	const xml = "<function=search><parameter=query>fixture needle</parameter></function></tool_call>"
	for _, tc := range []struct {
		name, model, text, toolName string
		structured, chatOnly        bool
	}{
		{"recorded-shape", "qwen3-coder:30b", recorded, "search", false, false},
		{"without-wrapper", "qwen3-coder:30b", strings.TrimSuffix(xml, "</tool_call>"), "search", false, false},
		{"multiple-blocks", "qwen3-coder:30b", xml + "\n" + xml, "", false, false},
		{"structured-wins", "qwen3-coder:30b", xml, "read_file", true, false},
		{"quoted-prose", "qwen3-coder:30b", "Example: " + xml, "", false, false},
		{"trailing-prose", "qwen3-coder:30b", xml + " for example", "", false, false},
		{"unclosed", "qwen3-coder:30b", strings.Replace(xml, "</function>", "", 1), "", false, false},
		{"unknown-function", "qwen3-coder:30b", strings.Replace(xml, "function=search", "function=unknown", 1), "", false, false},
		{"duplicate-parameter", "qwen3-coder:30b", strings.Replace(xml, "</function>", "<parameter=query>other</parameter></function>", 1), "", false, false},
		{"other-model", "different", xml, "", false, false},
		{"chat-only", "qwen3-coder:30b", xml, "", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			requests := 0
			var continuation string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.Header().Set("Content-Type", "text/event-stream")
				send := func(delta map[string]any) {
					data, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": delta}}})
					fmt.Fprintf(w, "data: %s\n\n", data)
				}
				if requests == 1 {
					for start := 0; start < len(tc.text); start += 7 {
						send(map[string]any{"content": tc.text[start:min(start+7, len(tc.text))]})
					}
					if tc.structured {
						send(map[string]any{"tool_calls": []any{map[string]any{
							"index": 0, "id": "native", "function": map[string]string{"name": "read_file", "arguments": `{"path":"fixture.txt"}`},
						}}})
					}
				} else {
					var body bytes.Buffer
					_, _ = body.ReadFrom(r.Body)
					continuation = body.String()
					send(map[string]any{"content": "Finished."})
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer server.Close()

			opts := TurnOpts{WorkingDir: t.TempDir(), Project: "fixture", Prompt: "Find the fixture", Model: tc.model, BaseURL: server.URL}
			var calls []ToolCall
			if !tc.chatOnly {
				opts.HandleTool = func(_ context.Context, call ToolCall) ToolResult {
					calls = append(calls, call)
					return ToolResult{Text: "synthetic gated result"}
				}
			}
			var visible strings.Builder
			if err := RunTurnEvents(t.Context(), opts, func(e Event) {
				if e.Event == "delta" {
					visible.WriteString(e.Text)
				}
			}); err != nil {
				t.Fatal(err)
			}
			if tc.toolName == "" {
				if len(calls) != 0 || requests != 1 || visible.String() != tc.text {
					t.Fatalf("ordinary text was changed or invoked a tool: %q, calls=%+v", visible.String(), calls)
				}
				return
			}
			if len(calls) != 1 || calls[0].Name != tc.toolName || requests != 2 || !strings.Contains(continuation, "synthetic gated result") {
				t.Fatalf("tool loop did not receive exactly one %s: calls=%+v requests=%d", tc.toolName, calls, requests)
			}
			wantArgs, wantText := `{"query":"fixture needle"}`, "Finished."
			if tc.name == "recorded-shape" {
				wantArgs = `{"glob":"internal/sources/copilot/**/*.go","query":"func ReadHistoryAt"}`
				prose, _, _ := strings.Cut(recorded, "<function=")
				wantText = prose + wantText
			}
			if !tc.structured && (calls[0].Arguments != wantArgs || visible.String() != wantText) {
				t.Fatalf("fallback did not convert the tool call: %+v, visible=%q", calls[0], visible.String())
			}
		})
	}
}
