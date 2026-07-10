package agents

import (
	"testing"
	"time"
)

// Real codex-cli 0.135 `exec --json` output lines (captured; see the multi-agent
// proxy memory). The adapter must map these to the shared ChatEvent protocol.
func TestCodexMapEvent(t *testing.T) {
	now := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	a := codexAgent{}

	// thread.started -> no visible event, returns the session id to resume.
	evts, sid := a.MapEvent([]byte(`{"type":"thread.started","thread_id":"019f4a46-e6ca-7620-9c65-67e504f10a4f"}`), now)
	if len(evts) != 0 || sid != "019f4a46-e6ca-7620-9c65-67e504f10a4f" {
		t.Fatalf("thread.started: events=%d sid=%q, want 0 events + the thread id", len(evts), sid)
	}

	// turn.started -> nothing.
	if evts, _ := a.MapEvent([]byte(`{"type":"turn.started"}`), now); len(evts) != 0 {
		t.Errorf("turn.started: got %d events, want 0", len(evts))
	}

	// item.completed / agent_message -> an assistant message.
	evts, _ = a.MapEvent([]byte(`{"type":"item.completed","item":{"id":"item_0","type":"agent_message","text":"pong"}}`), now)
	if len(evts) != 1 || evts[0].Event != "message" || evts[0].Role != "assistant" || evts[0].Text != "pong" {
		t.Fatalf("agent_message mapped wrong: %+v", evts)
	}

	// turn.completed -> a result carrying the token usage.
	evts, _ = a.MapEvent([]byte(`{"type":"turn.completed","usage":{"input_tokens":12357,"cached_input_tokens":9600,"output_tokens":5,"reasoning_output_tokens":0}}`), now)
	if len(evts) != 1 || evts[0].Event != "result" || evts[0].PromptTokens != 12357 || evts[0].OutputTokens != 5 {
		t.Fatalf("turn.completed mapped wrong: %+v", evts)
	}

	// An unknown item type still surfaces as a tool row (nothing dropped).
	evts, _ = a.MapEvent([]byte(`{"type":"item.completed","item":{"type":"command_execution","command":"go test ./..."}}`), now)
	if len(evts) != 1 || evts[0].Event != "tool" || evts[0].Tool != "command_execution" || evts[0].ToolInput != "go test ./..." {
		t.Fatalf("command_execution mapped wrong: %+v", evts)
	}

	// A malformed line degrades to nothing, never a panic.
	if evts, _ := a.MapEvent([]byte(`{not json`), now); len(evts) != 0 {
		t.Errorf("malformed line: got %d events, want 0", len(evts))
	}
}

func TestCodexCommandShape(t *testing.T) {
	a := codexAgent{}
	// First turn: fresh exec with the full-access sandbox + the prompt.
	first := a.Command(t.Context(), "/repo", "", "do the thing", "")
	args := first.Args
	if !hasSeq(args, "exec", "--json") || !contains(args, "danger-full-access") || args[len(args)-1] != "do the thing" {
		t.Errorf("first-turn args wrong: %v", args)
	}
	if first.Dir != "/repo" {
		t.Errorf("cmd.Dir = %q, want /repo", first.Dir)
	}
	// Resume turn: `exec resume --json <id> <prompt>`, no -s/-m (exec-only).
	res := a.Command(t.Context(), "/repo", "sess-1", "keep going", "")
	if !hasSeq(res.Args, "exec", "resume", "--json") || !contains(res.Args, "sess-1") {
		t.Errorf("resume args wrong: %v", res.Args)
	}
	if contains(res.Args, "-s") || contains(res.Args, "danger-full-access") {
		t.Errorf("resume must not carry -s/sandbox (exec-only): %v", res.Args)
	}
}

func TestLookupTurnAgent(t *testing.T) {
	for _, name := range []string{"codex", "CODEX", "gemini", "Gemini"} {
		if _, ok := LookupTurnAgent(name); !ok {
			t.Errorf("%q should resolve (case-insensitive)", name)
		}
	}
	if _, ok := LookupTurnAgent("nope"); ok {
		t.Error("unknown agent should not resolve")
	}
}

// TestGeminiMapEvent covers the docs-grounded gemini stream-json schema
// (init/message/tool_use/tool_result/result), incl. the two lines really
// captured from gemini-cli 0.44 (init + user message).
func TestGeminiMapEvent(t *testing.T) {
	now := time.Date(2026, 7, 10, 0, 0, 0, 0, time.UTC)
	a := geminiAgent{}

	// init (REAL capture) -> session id, no visible event.
	evts, sid := a.MapEvent([]byte(`{"type":"init","timestamp":"t","session_id":"b64614bd-d7c1","model":"gemini-2.5-flash"}`), now)
	if len(evts) != 0 || sid != "b64614bd-d7c1" {
		t.Fatalf("init: events=%d sid=%q", len(evts), sid)
	}
	// user message (REAL capture) -> skipped (client already showed it).
	if evts, _ := a.MapEvent([]byte(`{"type":"message","role":"user","content":"hi"}`), now); len(evts) != 0 {
		t.Errorf("user message should be skipped, got %+v", evts)
	}
	// assistant delta -> a streaming delta.
	evts, _ = a.MapEvent([]byte(`{"type":"message","role":"assistant","content":"po","delta":true}`), now)
	if len(evts) != 1 || evts[0].Event != "delta" || evts[0].Text != "po" {
		t.Fatalf("assistant delta mapped wrong: %+v", evts)
	}
	// assistant non-delta -> a complete message.
	evts, _ = a.MapEvent([]byte(`{"type":"message","role":"assistant","content":"pong"}`), now)
	if len(evts) != 1 || evts[0].Event != "message" || evts[0].Text != "pong" {
		t.Fatalf("assistant message mapped wrong: %+v", evts)
	}
	// tool_use + tool_result.
	evts, _ = a.MapEvent([]byte(`{"type":"tool_use","tool_name":"Bash","tool_id":"b1","parameters":{"command":"ls"}}`), now)
	if len(evts) != 1 || evts[0].Event != "tool" || evts[0].Tool != "Bash" || evts[0].ToolID != "b1" {
		t.Fatalf("tool_use mapped wrong: %+v", evts)
	}
	evts, _ = a.MapEvent([]byte(`{"type":"tool_result","tool_id":"b1","status":"error","output":"boom"}`), now)
	if len(evts) != 1 || evts[0].Event != "tool_result" || !evts[0].ToolError || evts[0].Text != "boom" {
		t.Fatalf("tool_result mapped wrong: %+v", evts)
	}
	// result{stats} -> a result with tokens.
	evts, _ = a.MapEvent([]byte(`{"type":"result","status":"success","stats":{"input_tokens":50,"output_tokens":5,"total_tokens":55}}`), now)
	if len(evts) != 1 || evts[0].Event != "result" || evts[0].PromptTokens != 50 || evts[0].OutputTokens != 5 {
		t.Fatalf("result mapped wrong: %+v", evts)
	}
}

func hasSeq(ss []string, seq ...string) bool {
	for i := 0; i+len(seq) <= len(ss); i++ {
		ok := true
		for j, w := range seq {
			if ss[i+j] != w {
				ok = false
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
