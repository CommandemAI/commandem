package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func testHandlers() Handlers {
	return Handlers{
		Name: "t", Version: "0",
		ListTools:   func() []ToolDef { return []ToolDef{} },
		ListPrompts: func() []PromptDef { return []PromptDef{} },
		CallTool: func(_ context.Context, name string, _ json.RawMessage) ToolResult {
			if name == "boom" {
				panic("secret-path /Users/owner/Code/private leaked")
			}
			return ToolResult{Content: []TextContent{{Type: "text", Text: "ok"}}}
		},
		AllowTool: func(name string) bool { return name != "denied" },
	}
}

func TestHandleRequest(t *testing.T) {
	h := testHandlers()
	ctx := context.Background()
	cases := []struct {
		name, body string
		wantNil    bool
		wantCode   int
	}{
		{"empty body is a parse error", "  ", false, -32700},
		{"garbage is a parse error", "{nope", false, -32700},
		{"batch is invalid", `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, false, -32600},
		{"notification has no response", `{"jsonrpc":"2.0","method":"notifications/initialized"}`, true, 0},
		{"ping answers", `{"jsonrpc":"2.0","id":1,"method":"ping"}`, false, 0},
		{"unknown method", `{"jsonrpc":"2.0","id":1,"method":"nope"}`, false, -32601},
		{"denied tool never reaches CallTool", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"denied","arguments":{}}}`, false, -32601},
		{"allowed tool", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{}}}`, false, 0},
	}
	for _, c := range cases {
		r := HandleRequest(ctx, []byte(c.body), h)
		if c.wantNil {
			if r != nil {
				t.Errorf("%s: want nil, got %+v", c.name, r)
			}
			continue
		}
		if r == nil {
			t.Fatalf("%s: nil response", c.name)
		}
		got := 0
		if r.Error != nil {
			got = r.Error.Code
		}
		if got != c.wantCode {
			t.Errorf("%s: code %d want %d (%+v)", c.name, got, c.wantCode, r.Error)
		}
	}
}

func TestHandleRequestPanicIsGenericToTheCaller(t *testing.T) {
	r := HandleRequest(context.Background(),
		[]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"boom","arguments":{}}}`), testHandlers())
	if r == nil || r.Error == nil || r.Error.Code != -32603 {
		t.Fatalf("want -32603, got %+v", r)
	}
	if strings.Contains(r.Error.Message, "secret-path") || strings.Contains(r.Error.Message, "/Users/") {
		t.Fatalf("panic text leaked to the caller: %q", r.Error.Message)
	}
}
