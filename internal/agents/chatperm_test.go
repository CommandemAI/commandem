package agents

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/interactionevents"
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

// waitConfirm returns the next CONFIRM event, skipping the others the gate
// interleaves (confirm_resolved retiring a prior card, system disclosures).
func waitConfirm(t *testing.T, ev <-chan ChatEvent) ChatEvent {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case e := <-ev:
			if e.Event == "confirm" {
				return e
			}
		case <-deadline:
			t.Fatal("no confirm event emitted")
			return ChatEvent{}
		}
	}
}

func TestPermGateAllowAndDeny(t *testing.T) {
	ev := make(chan ChatEvent, 8)
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state) // sandbox approval registry and lifecycle journal
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "testproj", false)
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
	g.resolve("tu1", "allow", "", "", "")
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
	g.resolve("tu2", "garbage-not-allow", "nope", "", "")
	if d := readDecision(t, c2); d.Decision != "deny" {
		t.Errorf("non-allow decision = %q want deny (fail-closed)", d.Decision)
	}
	c2.Close()

	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(state, "interaction_go.jsonl"))
	if stats.Unique != 6 {
		t.Fatalf("approval lifecycle stats=%+v events=%+v", stats, evidence)
	}
	resolved := map[string]interactionevents.Event{}
	for _, event := range evidence {
		if event.Stage == "resolved" {
			resolved[event.ApprovalID] = event
		}
	}
	if resolved["tu1"].Outcome != "allow" || resolved["tu1"].Source != "desktop_chat" || resolved["tu1"].Scope != "once" {
		t.Fatalf("allow evidence=%+v", resolved["tu1"])
	}
	if resolved["tu2"].Outcome != "deny" || resolved["tu2"].ActionClass != "file_change" {
		t.Fatalf("deny evidence=%+v", resolved["tu2"])
	}
}

func TestPermGateTimeoutEvidence(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	g, err := newPermGate(func(ChatEvent) {}, "testproj", false)
	if err != nil {
		t.Fatal(err)
	}
	g.approvalTimeout = time.Millisecond
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)
	conn := dialHook(t, g, `{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"timeout-1"}`)
	if decision := readDecision(t, conn); decision.Decision != "deny" {
		t.Fatalf("timeout decision=%+v", decision)
	}
	_ = conn.Close()
	interactionevents.FlushApprovalJournal()
	evidence, stats := interactionevents.Read(filepath.Join(state, "interaction_go.jsonl"))
	if stats.Unique != 3 || evidence[2].Stage != "expired" || evidence[2].Outcome != "timeout" || evidence[2].Source != "timeout" {
		t.Fatalf("Claude timeout evidence=%+v stats=%+v", evidence, stats)
	}
}

func TestDiffForTool(t *testing.T) {
	// Edit -> old as `- `, new as `+ `.
	d := diffForTool("Edit", json.RawMessage(`{"file_path":"x.go","old_string":"a\nb","new_string":"a\nc"}`))
	if d != "- a\n- b\n+ a\n+ c" {
		t.Errorf("Edit diff = %q", d)
	}
	// Write -> content as additions.
	d = diffForTool("Write", json.RawMessage(`{"file_path":"n.txt","content":"hello\nworld"}`))
	if d != "+ hello\n+ world" {
		t.Errorf("Write diff = %q", d)
	}
	// MultiEdit -> each edit concatenated.
	d = diffForTool("MultiEdit", json.RawMessage(`{"edits":[{"old_string":"x","new_string":"y"}]}`))
	if d != "- x\n+ y" {
		t.Errorf("MultiEdit diff = %q", d)
	}
	// Bash and unknown tools -> no diff.
	if d := diffForTool("Bash", json.RawMessage(`{"command":"ls"}`)); d != "" {
		t.Errorf("Bash diff should be empty, got %q", d)
	}
	// Bounded: a huge edit is capped with an omitted-count line.
	big := make([]byte, 0)
	for i := 0; i < 100; i++ {
		big = append(big, []byte("line\n")...)
	}
	in, _ := json.Marshal(map[string]string{"content": string(big)})
	d = diffForTool("Write", in)
	if !strings.Contains(d, "more lines)") {
		t.Errorf("large diff should be bounded with an omitted-count line, got:\n%s", d)
	}
}

// TestPermGateRegistryAndSocketDecision exercises the cross-project
// inbox path: emitting a confirm publishes an approvals.Entry, and a
// decision delivered over the SOCKET (as `commandem approve-tool` does,
// possibly from another process) resolves the pending hook — then the
// registry entry is cleaned up.
func TestPermGateRegistryAndSocketDecision(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // sandbox the approvals registry write
	// Drain the queued approval-lifecycle rows (recordApproval -> the
	// process-wide async interactionevents writer, defaultApprovalQueue)
	// before HOME and its directory are torn down. Without this, the
	// background writer goroutine can still be mid os.MkdirAll/Append into
	// this test's own temp HOME when t.TempDir()'s RemoveAll cleanup runs
	// concurrently, intermittently failing with "directory not empty"
	// ("passes alone" because the writer usually drains fast with no
	// cross-test queue backlog; fails under package-wide contention).
	t.Cleanup(interactionevents.FlushApprovalJournal)
	ev := make(chan ChatEvent, 8)
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "myproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go g.serve(ctx)

	// A gated tool arrives; the confirm event fires.
	hook := dialHook(t, g,
		`{"tool_name":"Bash","tool_input":{"command":"go test ./..."},"tool_use_id":"tuX"}`)
	defer hook.Close()
	if e := waitConfirm(t, ev); e.ConfirmID != "tuX" {
		t.Fatalf("bad confirm: %+v", e)
	}

	// The approval is now visible in the cross-project registry.
	list, _ := approvals.List()
	if len(list) != 1 || list[0].ID != "tuX" || list[0].Project != "myproj" ||
		list[0].Tool != "Bash" || list[0].Socket != g.sock {
		t.Fatalf("registry entry missing/wrong: %+v", list)
	}

	// Authenticate the actual published offer before resolving it. The nonce
	// is live request authority and must be retired with that offer.
	g.mu.Lock()
	publishedNonce := g.nonces["tuX"]
	g.mu.Unlock()
	if list[0].Nonce == "" || publishedNonce != list[0].Nonce {
		t.Fatal("gate published no matching nonce for the pending approval")
	}

	// Deliver the decision over the socket (the inbox / approve-tool path).
	dc, derr := net.Dial("unix", g.sock)
	if derr != nil {
		t.Fatalf("dial decision: %v", derr)
	}
	defer dc.Close()
	// The nonce comes from the 0600 registry entry -- the legitimate path
	// every approval surface takes (audit H1: an allow without it is
	// refused; this is a same-user nonce check, not physical-owner proof).
	msg := fmt.Sprintf(`{"type":"decision","id":"tuX","decision":"allow","nonce":%q}`+"\n", list[0].Nonce)
	if _, err := dc.Write([]byte(msg)); err != nil {
		t.Fatalf("write decision: %v", err)
	}

	// The hook handler unblocks with the allow.
	if d := readDecision(t, hook); d.Decision != "allow" {
		t.Errorf("hook decision = %q, want allow", d.Decision)
	}

	// The chat pane's card retires too: an EXTERNAL answer (inbox /
	// notification center / phone) must emit confirm_resolved, or the chat
	// keeps showing a card that was already decided (owner report
	// 2026-09-13; the codex bridge had this, the claude gate did not).
	resolvedDeadline := time.Now().Add(2 * time.Second)
	resolved := false
	for !resolved && time.Now().Before(resolvedDeadline) {
		select {
		case e := <-ev:
			if e.Event == "confirm_resolved" && e.ConfirmID == "tuX" {
				resolved = true
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !resolved {
		t.Error("no confirm_resolved for the externally-answered card")
	}

	// Resolved authority is removed together; separate opposed receivers
	// exercise missing and wrong nonces against an actual live offer.
	g.mu.Lock()
	_, nonceRemains := g.nonces["tuX"]
	g.mu.Unlock()
	if nonceRemains {
		t.Error("gate retained nonce authority after resolution")
	}

	// And the registry entry is reconciled away once resolved.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if l, _ := approvals.List(); len(l) == 0 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("registry entry not removed after the decision resolved")
}

func TestPermGateCtxCancelDenies(t *testing.T) {
	ev := make(chan ChatEvent, 8)
	t.Setenv("COMMANDEM_HOME", t.TempDir()) // sandbox registry and asynchronous journal
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "testproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// This test has one real hook. Join its handler before restoring the
	// state directory: reading the deny does not join post-decision cleanup,
	// and closing serve's listener does not join detached handlers either.
	handlerDone := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		g.close()
		select {
		case <-handlerDone:
		case <-time.After(5 * time.Second):
			t.Error("cancelled hook did not finish before test state cleanup")
		}
		interactionevents.FlushApprovalJournal()
	})
	go func() {
		defer close(handlerDone)
		if conn, err := g.ln.Accept(); err == nil {
			g.handle(ctx, conn)
		}
	}()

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
	t.Setenv("HOME", t.TempDir()) // sandbox the approvals registry write
	// Drain the queued terminal denial before HOME and its directory are torn down.
	t.Cleanup(interactionevents.FlushApprovalJournal)
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "testproj", false)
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
	t.Setenv("HOME", t.TempDir()) // sandbox the approvals registry write
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "testproj", false)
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
	t.Setenv("HOME", t.TempDir())
	g, err := newPermGate(func(ChatEvent) {}, "testproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()

	s := g.settingsJSON("/path/to/polaris", false)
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

// Under elevated approval, WebFetch is added to the matcher so the (now
// un-walled) web-fetch tool is caught by the gate; without it, WebFetch stays
// hard-denied and never needs to reach the hook. The Bash-based elevated tools
// already ride the existing "Bash" matcher, so only WebFetch is added.
func TestSettingsJSONElevatedMatcher(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	g, err := newPermGate(func(ChatEvent) {}, "testproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	defer g.close()

	getMatcher := func(s string) string {
		var cfg struct {
			Hooks struct {
				PreToolUse []struct {
					Matcher string `json:"matcher"`
				} `json:"PreToolUse"`
			} `json:"hooks"`
		}
		if err := json.Unmarshal([]byte(s), &cfg); err != nil || len(cfg.Hooks.PreToolUse) != 1 {
			t.Fatalf("bad settings JSON: %v\n%s", err, s)
		}
		return cfg.Hooks.PreToolUse[0].Matcher
	}

	if m := getMatcher(g.settingsJSON("/p", false)); strings.Contains(m, "WebFetch") {
		t.Errorf("non-elevated matcher should NOT include WebFetch: %q", m)
	}
	m := getMatcher(g.settingsJSON("/p", true))
	if !strings.Contains(m, "WebFetch") {
		t.Errorf("elevated matcher must include WebFetch: %q", m)
	}
	if !strings.Contains(m, "Bash") {
		t.Errorf("elevated matcher must still include the base tools: %q", m)
	}
}

func TestPreviewToolInput(t *testing.T) {
	tests := []struct {
		tool, raw, want string
	}{
		{"Bash", `{"command":"ls -la","description":"list"}`, "ls -la"},
		{"Read", `{"file_path":"/tmp/r.go"}`, "/tmp/r.go"}, // Read now shows a clean path, not raw JSON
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
	if got := previewToolInput("Bash", json.RawMessage(long)); len([]rune(got)) != 203 {
		t.Errorf("expected 200 chars + '...', got %d runes", len([]rune(got)))
	}
}

func TestToolFilePath(t *testing.T) {
	tests := []struct {
		tool, raw, want string
	}{
		{"Read", `{"file_path":"/abs/r.go"}`, "/abs/r.go"},
		{"Edit", `{"file_path":"/abs/x.go","old_string":"a"}`, "/abs/x.go"},
		{"Write", `{"file_path":"/abs/w.txt"}`, "/abs/w.txt"},
		{"NotebookEdit", `{"notebook_path":"/abs/nb.ipynb"}`, "/abs/nb.ipynb"},
		{"MultiEdit", `{"file_path":"/abs/m.go"}`, "/abs/m.go"},
		{"Bash", `{"command":"ls"}`, ""},            // not a file tool
		{"Grep", `{"pattern":"x","path":"/p"}`, ""}, // Grep excluded even with a path key
		{"Read", `{}`, ""},                  // no path key
		{"Read", `not json`, ""},            // malformed
		{"Read", `{"file_path":"   "}`, ""}, // whitespace-only trimmed to empty
	}
	for _, tc := range tests {
		if got := toolFilePath(tc.tool, json.RawMessage(tc.raw)); got != tc.want {
			t.Errorf("toolFilePath(%s,%s) = %q want %q", tc.tool, tc.raw, got, tc.want)
		}
	}
}

func TestShellQuote(t *testing.T) {
	cases := map[string]string{
		"/usr/bin/commandem": `'/usr/bin/commandem'`,
		"/has space/polaris": `'/has space/polaris'`,
		"/wei'rd/p":          `'/wei'\''rd/p'`,
	}
	for in, want := range cases {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %q want %q", in, got, want)
		}
	}
}

// CapBroker phase 0: document the socket-decision trust model. The nonce
// (published only in the 0600 approvals entry) is the auth; an allow without
// it is refused so a rogue same-uid process cannot answer the human's gate.
// Pins that model in place as the cap work builds a stricter socket beside it.
func TestSocketDecisionTrustModel(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	ev := make(chan ChatEvent, 8)
	g, err := newPermGate(func(e ChatEvent) { ev <- e }, "trustproj", false)
	if err != nil {
		t.Fatalf("newPermGate: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	// This test leaves the real hook pending after rejecting the forged
	// decision. Cancellation therefore writes its audit/registry cleanup.
	// Join both socket handlers before HOME is restored or TempDir removed;
	// closing the listener alone does not join serve()'s detached handlers.
	serverDone := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		g.close()
		select {
		case <-serverDone:
		case <-time.After(5 * time.Second):
			t.Error("socket handlers did not finish before test state cleanup")
		}
		interactionevents.FlushApprovalJournal()
	})
	go func() {
		var handlers sync.WaitGroup
		defer close(serverDone)
		defer handlers.Wait()
		for {
			conn, err := g.ln.Accept()
			if err != nil {
				return
			}
			handlers.Add(1)
			go func() {
				defer handlers.Done()
				g.handle(ctx, conn)
			}()
		}
	}()

	hook := dialHook(t, g,
		`{"tool_name":"Bash","tool_input":{"command":"echo hi"},"tool_use_id":"d1"}`)
	defer hook.Close()
	if e := waitConfirm(t, ev); e.ConfirmID != "d1" {
		t.Fatalf("bad confirm: %+v", e)
	}

	// An ALLOW with the WRONG nonce is refused over the socket (the
	// un-self-approvable property, still holding under the phase-0 changes).
	dc, derr := net.Dial("unix", g.sock)
	if derr != nil {
		t.Fatalf("dial: %v", derr)
	}
	defer dc.Close()
	if _, err := dc.Write([]byte(`{"type":"decision","id":"d1","decision":"allow","nonce":"wrong"}` + "\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buf := make([]byte, 256)
	n, _ := dc.Read(buf)
	if !strings.Contains(string(buf[:n]), "deny") {
		t.Errorf("unauthenticated allow was not refused: %q", buf[:n])
	}
}
