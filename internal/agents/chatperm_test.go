package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

// dialHook opens a fake "hook" connection and sends a tool request,
// returning the connection for reading the decision back.
func dialHook(t *testing.T, g *permGate, payload string) net.Conn {
	t.Helper()
	c, err := net.Dial("unix", g.sock)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	if _, err := c.Write([]byte(payload + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	return c
}

func readDecision(t *testing.T, c net.Conn) permDecision {
	t.Helper()
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	line, err := bufio.NewReader(c).ReadBytes('\n')
	if err != nil && len(line) == 0 {
		t.Fatalf("read decision: %v", err)
	}
	var d permDecision
	if err := json.Unmarshal(line, &d); err != nil {
		t.Fatalf("decode decision %q: %v", line, err)
	}
	return d
}

func waitConfirm(t *testing.T, ev <-chan ChatEvent) ChatEvent {
	t.Helper()
	select {
	case e := <-ev:
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("no confirm event emitted")
		return ChatEvent{}
	}
}

func TestPermGateAllowAndDeny(t *testing.T) {
	ev := make(chan ChatEvent, 8)
	g, err := newPermGate(func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)

	// Allow path: confirm event carries the parsed request; an allow
	// decision routes back to the hook.
	c := dialHook(t, g,
		`{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"tu1"}`)
	e := waitConfirm(t, ev)
	if e.Event != "confirm" || e.ConfirmID != "tu1" || e.Tool != "Bash" || e.ToolInput != "echo hi" {
		t.Fatalf("bad confirm event: %+v", e)
	}
	g.resolve("tu1", "allow", "")
	if d := readDecision(t, c); d.Decision != "allow" {
		t.Errorf("decision = %q want allow", d.Decision)
	}
	c.Close()

	// Deny path + fail-closed: anything not "allow" becomes deny.
	c2 := dialHook(t, g,
		`{"tool_name":"Write","tool_input":{"file_path":"/x"},"tool_use_id":"tu2"}`)
	e2 := waitConfirm(t, ev)
	if e2.Tool != "Write" || e2.ToolInput != "/x" {
		t.Fatalf("bad confirm event: %+v", e2)
	}
	g.resolve("tu2", "garbage-not-allow", "nope")
	if d := readDecision(t, c2); d.Decision != "deny" {
		t.Errorf("non-allow decision = %q want deny (fail-closed)", d.Decision)
	}
	c2.Close()
}

func TestPermGateCtxCancelDenies(t *testing.T) {
	ev := make(chan ChatEvent, 8)
	g, err := newPermGate(func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	go g.serve(ctx)

	c := dialHook(t, g,
		`{"tool_name":"Bash","tool_input":{"command":"rm -rf /"},"tool_use_id":"tu3"}`)
	waitConfirm(t, ev)
	cancel() // chat ended before the user decided
	if d := readDecision(t, c); d.Decision != "deny" {
		t.Errorf("ctx cancel decision = %q want deny", d.Decision)
	}
	c.Close()
}

func TestPermGateCloseDrainsPendingToDeny(t *testing.T) {
	ev := make(chan ChatEvent, 8)
	g, err := newPermGate(func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	ctx := context.Background()
	go g.serve(ctx)

	c := dialHook(t, g,
		`{"tool_name":"Edit","tool_input":{"file_path":"/a"},"tool_use_id":"tu4"}`)
	waitConfirm(t, ev)
	g.close() // shutdown must not strand an in-flight prompt
	if d := readDecision(t, c); d.Decision != "deny" {
		t.Errorf("close decision = %q want deny", d.Decision)
	}
	c.Close()
	// Idempotent + socket removed.
	g.close()
	if _, err := net.Dial("unix", g.sock); err == nil {
		t.Error("socket still connectable after close")
	}
}

func TestPermGateMalformedRequestDenies(t *testing.T) {
	ev := make(chan ChatEvent, 8)
	g, err := newPermGate(func(e ChatEvent) { ev <- e })
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()
	go g.serve(context.Background())

	c := dialHook(t, g, `not even json`)
	if d := readDecision(t, c); d.Decision != "deny" {
		t.Errorf("malformed request decision = %q want deny", d.Decision)
	}
	c.Close()
}

func TestSettingsJSON(t *testing.T) {
	g, err := newPermGate(func(ChatEvent) {})
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()

	s := g.settingsJSON("/path/to/polaris")
	var cfg struct {
		Hooks struct {
			PreToolUse []struct {
				Matcher string `json:"matcher"`
				Hooks   []struct {
					Type    string `json:"type"`
					Command string `json:"command"`
					Timeout int    `json:"timeout"`
				} `json:"hooks"`
			} `json:"PreToolUse"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal([]byte(s), &cfg); err != nil {
		t.Fatalf("settingsJSON is not valid JSON: %v\n%s", err, s)
	}
	if len(cfg.Hooks.PreToolUse) != 1 || len(cfg.Hooks.PreToolUse[0].Hooks) != 1 {
		t.Fatalf("unexpected hook shape: %s", s)
	}
	pt := cfg.Hooks.PreToolUse[0]
	if pt.Matcher != interactiveApprovalMatcher {
		t.Errorf("matcher = %q want %q", pt.Matcher, interactiveApprovalMatcher)
	}
	h := pt.Hooks[0]
	if h.Type != "command" || h.Timeout != hookMatcherTimeoutSecs {
		t.Errorf("hook type/timeout = %q/%d", h.Type, h.Timeout)
	}
	if !strings.Contains(h.Command, "__chat-permission-hook --sock") ||
		!strings.Contains(h.Command, g.sock) ||
		!strings.Contains(h.Command, "/path/to/polaris") {
		t.Errorf("hook command malformed: %q", h.Command)
	}
}

func TestPreviewToolInput(t *testing.T) {
	tests := []struct {
		tool, raw, want string
	}{
		{"Bash", `{"command":"ls -la","description":"list"}`, "ls -la"},
		{"Edit", `{"file_path":"/tmp/x.go"}`, "/tmp/x.go"},
		{"Write", `{"file_path":"a.txt"}`, "a.txt"},
		{"NotebookEdit", `{"notebook_path":"nb.ipynb"}`, "nb.ipynb"},
		{"Glob", `{"pattern":"**/*.go"}`, `{"pattern":"**/*.go"}`}, // fallthrough -> raw
		{"Bash", `{"command":"a\nb"}`, "a b"},                      // newlines flattened
	}
	for _, tc := range tests {
		got := previewToolInput(tc.tool, json.RawMessage(tc.raw))
		if got != tc.want {
			t.Errorf("previewToolInput(%s,%s) = %q want %q", tc.tool, tc.raw, got, tc.want)
		}
	}
	long := `{"command":"` + strings.Repeat("x", 500) + `"}`
	if got := previewToolInput("Bash", json.RawMessage(long)); len([]rune(got)) != 201 {
		t.Errorf("expected 200 chars + ellipsis, got %d runes", len([]rune(got)))
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/polaris":   `'/usr/bin/polaris'`,
		"/has space/polaris": `'/has space/polaris'`,
		"/wei'rd/p":          `'/wei'\''rd/p'`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q want %q", in, got, want)
		}
	}
}
