package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// The fallback is asserted as a LITERAL on purpose. It changed deliberately
// (MCP audit, 2026-10-13) from the oldest supported version (2024-11-05) to the
// latest (2025-06-18), because the spec says an unsupported request SHOULD be
// answered with the server's latest version. A symbolic DefaultProtocolVersion
// assertion would follow any future regression back to the oldest silently.
// 2025-03-26 is no longer echoed: it requires batch support we don't have.
func TestNegotiateProtocol(t *testing.T) {
	cases := []struct{ params, want string }{
		{`{"protocolVersion":"2025-06-18"}`, "2025-06-18"}, // supported -> echoed
		{`{"protocolVersion":"2024-11-05"}`, "2024-11-05"},
		{`{"protocolVersion":"2025-03-26"}`, "2025-06-18"}, // batch revision -> latest
		{`{"protocolVersion":"2025-11-25"}`, "2025-06-18"}, // unknown newer -> latest
		{`{"protocolVersion":"1999-01-01"}`, "2025-06-18"}, // unknown -> latest
		{`{}`, "2025-06-18"},
		{`not json`, "2025-06-18"},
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

// TestServeResources routes resources/list + resources/read to the handlers,
// advertises the resources capability in initialize, and reports a bad URI as a
// handler-supplied error.
func TestServeResources(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"commandem://status"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"commandem://bogus"}}`,
	}, "\n")

	var out strings.Builder
	h := Handlers{
		Name: "commandem", Version: "vX",
		ListTools:   func() []ToolDef { return nil },
		ListPrompts: func() []PromptDef { return nil },
		CallTool: func(context.Context, string, json.RawMessage) ToolResult {
			return TextResult("")
		},
		GetPrompt: func(string, map[string]string) (PromptGetResult, *RPCError) { return PromptGetResult{}, nil },
		ListResources: func() []ResourceDef {
			return []ResourceDef{{URI: "commandem://status", Name: "Status"}}
		},
		ReadResource: func(uri string) (ResourceReadResult, *RPCError) {
			if uri != "commandem://status" {
				return ResourceReadResult{}, &RPCError{Code: -32602, Message: "unknown resource: " + uri}
			}
			return ResourceReadResult{Contents: []ResourceContents{{URI: uri, Text: "{}"}}}, nil
		},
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
	if len(got) != 4 {
		t.Fatalf("got %d responses, want 4: %s", len(got), out.String())
	}
	// initialize must advertise the resources capability.
	initBytes, _ := json.Marshal(got[0].Result)
	if !strings.Contains(string(initBytes), `"resources"`) {
		t.Errorf("initialize did not advertise resources capability: %s", initBytes)
	}
	// resources/list carries the handler's resource.
	if !strings.Contains(out.String(), "commandem://status") {
		t.Errorf("resources/list did not route to the handler: %s", out.String())
	}
	// A bad URI surfaces as a JSON-RPC error, not a silent empty read.
	if got[3].Error == nil || got[3].Error.Code != -32602 {
		t.Errorf("bad resource URI must return -32602, got %+v", got[3].Error)
	}
}

// TestServeResourcesUnavailable verifies that with no resource handlers wired,
// the resources capability is NOT advertised and resources/* return
// method-not-found -- the primitive folds in additively.
func TestServeResourcesUnavailable(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/list"}`,
	}, "\n")
	var out strings.Builder
	h := Handlers{
		Name: "commandem", Version: "vX",
		ListTools:   func() []ToolDef { return nil },
		ListPrompts: func() []PromptDef { return nil },
		CallTool:    func(context.Context, string, json.RawMessage) ToolResult { return TextResult("") },
		GetPrompt:   func(string, map[string]string) (PromptGetResult, *RPCError) { return PromptGetResult{}, nil },
		// ListResources / ReadResource intentionally nil.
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
	initBytes, _ := json.Marshal(got[0].Result)
	if strings.Contains(string(initBytes), `"resources"`) {
		t.Errorf("resources capability must be absent with no handlers: %s", initBytes)
	}
	if got[1].Error == nil || got[1].Error.Code != -32601 {
		t.Errorf("resources/list with no handler must return -32601, got %+v", got[1].Error)
	}
}

// TestServeAllowTool pins the T4 allowlist transport contract: when
// Handlers.AllowTool is set, a tools/call for a name it refuses never reaches
// CallTool and comes back as a JSON-RPC -32601 (method not found), matching
// the error class an unlisted method already gets elsewhere in this file. A
// nil AllowTool (every other test in this file) must behave exactly as
// before -- every call reaches CallTool -- so the gate is strictly additive.
func TestServeAllowTool(t *testing.T) {
	in := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"allowed","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"blocked","arguments":{}}}`,
	}, "\n")
	var out strings.Builder
	var called []string
	h := Handlers{
		Name: "commandem", Version: "vX",
		ListTools:   func() []ToolDef { return nil },
		ListPrompts: func() []PromptDef { return nil },
		CallTool: func(_ context.Context, name string, _ json.RawMessage) ToolResult {
			called = append(called, name)
			return TextResult("ran:" + name)
		},
		GetPrompt: func(string, map[string]string) (PromptGetResult, *RPCError) { return PromptGetResult{}, nil },
		AllowTool: func(name string) bool { return name == "allowed" },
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
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2: %s", len(got), out.String())
	}
	if got[0].Error != nil {
		t.Errorf("allowed tool must not error, got %+v", got[0].Error)
	}
	if got[1].Error == nil || got[1].Error.Code != -32601 {
		t.Errorf("refused tool must return -32601, got %+v", got[1].Error)
	}
	if len(called) != 1 || called[0] != "allowed" {
		t.Errorf("CallTool must never run for a refused name, got calls: %v", called)
	}
}

// TestServeAllowToolNilMeansUnrestricted pins the back-compat half: with
// AllowTool nil (the zero value every pre-T4 Handlers literal has), every
// call reaches CallTool exactly as before the gate existed.
func TestServeAllowToolNilMeansUnrestricted(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"anything","arguments":{}}}`
	var out strings.Builder
	h := Handlers{
		Name: "commandem", Version: "vX",
		ListTools:   func() []ToolDef { return nil },
		ListPrompts: func() []PromptDef { return nil },
		CallTool: func(_ context.Context, name string, _ json.RawMessage) ToolResult {
			return TextResult("ran:" + name)
		},
		GetPrompt: func(string, map[string]string) (PromptGetResult, *RPCError) { return PromptGetResult{}, nil },
		// AllowTool intentionally nil.
	}
	if err := Serve(context.Background(), strings.NewReader(in), &out, h); err != nil {
		t.Fatalf("Serve: %v", err)
	}
	if !strings.Contains(out.String(), "ran:anything") {
		t.Errorf("a nil AllowTool must not block any call: %s", out.String())
	}
}
