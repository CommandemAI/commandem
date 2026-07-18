package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestNegotiateProtocol(t *testing.T) {
	cases := []struct{ params, want string }{
		{`{"protocolVersion":"2025-06-18"}`, "2025-06-18"}, // supported -> echoed
		{`{"protocolVersion":"2024-11-05"}`, "2024-11-05"},
		{`{"protocolVersion":"1999-01-01"}`, DefaultProtocolVersion}, // unknown -> default
		{`{}`, DefaultProtocolVersion},
		{`not json`, DefaultProtocolVersion},
	}
	for _, c := range cases {
		if got := NegotiateProtocol(json.RawMessage(c.params)); got != c.want {
			t.Errorf("NegotiateProtocol(%s) = %q, want %q", c.params, got, c.want)
		}
	}
}

// Serve routes initialize / tools/list / tools/call to the handlers and frames
// each as one JSON-RPC line; a notification (no id) gets no response.
func TestServe(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`, // notification: no response
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ping","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"nope"}`, // unknown method -> error
	}, "\n")

	var out strings.Builder
	h := Handlers{
		Name: "commandem", Version: "vX",
		ListTools:   func() []ToolDef { return []ToolDef{{Name: "ping"}} },
		ListPrompts: func() []PromptDef { return nil },
		CallTool: func(_ context.Context, name string, _ json.RawMessage) ToolResult {
			return TextResult("pong:" + name)
		},
		GetPrompt: func(string, map[string]string) (PromptGetResult, *RPCError) { return PromptGetResult{}, nil },
	}
	if err := Serve(context.Background(), strings.NewReader(in), &out, h); err != nil {
		t.Fatalf("Serve: %v", err)
	}

	var got []Response
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var r Response
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("bad response line %q: %v", line, err)
		}
		got = append(got, r)
	}
	// 4 responses (the notification produced none).
	if len(got) != 4 {
		t.Fatalf("got %d responses, want 4 (notification must be silent): %s", len(got), out.String())
	}
	if got[3].Error == nil || got[3].Error.Code != -32601 {
		t.Errorf("unknown method must return -32601, got %+v", got[3].Error)
	}
	// The tools/call response carries the handler's text result.
	if !strings.Contains(out.String(), "pong:ping") {
		t.Errorf("tools/call did not route to the handler: %s", out.String())
	}
}
