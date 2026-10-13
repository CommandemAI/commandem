package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// serveLines runs Serve over in and decodes every output line, failing the
// test on any non-JSON line (stdout must stay pure JSON-RPC).
func serveLines(t *testing.T, in string, h Handlers) []Response {
	t.Helper()
	var out strings.Builder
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
	return got
}

func basicHandlers() Handlers {
	return Handlers{
		Name: "commandem", Version: "vX",
		ListTools:   func() []ToolDef { return nil },
		ListPrompts: func() []PromptDef { return nil },
		CallTool: func(_ context.Context, name string, _ json.RawMessage) ToolResult {
			if name == "boom" {
				panic("handler exploded")
			}
			return TextResult("ok:" + name)
		},
		GetPrompt: func(string, map[string]string) (PromptGetResult, *RPCError) { return PromptGetResult{}, nil },
	}
}

// An oversized line must be answered -32600 and the server must keep serving
// the following requests. It used to exit with bufio.ErrTooLong.
func TestServeOversizedLineContinues(t *testing.T) {
	// Over the real 1 MiB default, the same bound the old scanner died on.
	big := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"x","arguments":{"body":"` +
		strings.Repeat("x", MaxLineBytes+1024) + `"}}}`
	in := big + "\n" + `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"after"}}` + "\n"
	got := serveLines(t, in, basicHandlers())
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2 (server must survive the oversized line)", len(got))
	}
	if got[0].Error == nil || got[0].Error.Code != -32600 {
		t.Errorf("oversized line must be -32600, got %+v", got[0].Error)
	}
	if string(got[1].ID) != "2" || got[1].Error != nil {
		t.Errorf("request after the oversized line was not served: %+v", got[1])
	}
}

// ping answers an empty result object, not method-not-found.
func TestServePing(t *testing.T) {
	var out strings.Builder
	in := `{"jsonrpc":"2.0","id":7,"method":"ping"}` + "\n"
	if err := Serve(context.Background(), strings.NewReader(in), &out, basicHandlers()); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(out.String()); got != `{"jsonrpc":"2.0","id":7,"result":{}}` {
		t.Errorf("ping must return an empty result, got %s", got)
	}
}

// A panicking handler is answered -32603 and the loop keeps serving.
func TestServeRecoversHandlerPanic(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"boom"}}` + "\n" +
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"fine"}}` + "\n"
	got := serveLines(t, in, basicHandlers())
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2", len(got))
	}
	if got[0].Error == nil || got[0].Error.Code != -32603 || got[0].Result != nil {
		t.Errorf("panic must be -32603 with no result, got %+v", got[0])
	}
	if got[1].Error != nil {
		t.Errorf("server did not continue after a panic: %+v", got[1])
	}
}

// A batch array and a request with no method are Invalid Requests (-32600),
// not parse errors or method-not-found.
func TestServeInvalidRequests(t *testing.T) {
	in := `[{"jsonrpc":"2.0","id":1,"method":"ping"}]` + "\n" + `{"jsonrpc":"2.0","id":5}` + "\n"
	got := serveLines(t, in, basicHandlers())
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2", len(got))
	}
	for i, r := range got {
		if r.Error == nil || r.Error.Code != -32600 {
			t.Errorf("response %d: want -32600, got %+v", i, r.Error)
		}
	}
}
