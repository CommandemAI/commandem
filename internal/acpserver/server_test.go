package acpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeChat is the fake underlying agent: a scripted chat event stream.
type fakeChat struct {
	events    chan Event
	mu        sync.Mutex
	sent      []string
	decisions map[string]bool
	decided   chan struct{}
	interrupt chan struct{}
	onSend    func(c *fakeChat, text string)
}

func newFakeChat() *fakeChat {
	return &fakeChat{events: make(chan Event, 32), decisions: map[string]bool{},
		decided: make(chan struct{}, 8), interrupt: make(chan struct{}, 1)}
}
func (c *fakeChat) Events() <-chan Event { return c.events }
func (c *fakeChat) Send(text string) error {
	c.mu.Lock()
	c.sent = append(c.sent, text)
	c.mu.Unlock()
	if c.onSend != nil {
		go c.onSend(c, text)
	}
	return nil
}
func (c *fakeChat) Interrupt() error { c.interrupt <- struct{}{}; return nil }
func (c *fakeChat) Decide(id string, allow bool) error {
	c.mu.Lock()
	c.decisions[id] = allow
	c.mu.Unlock()
	c.decided <- struct{}{}
	return nil
}
func (c *fakeChat) Close() error { return nil }

type fakeBackend struct {
	chat  *fakeChat
	plans []Plan
}

func (b *fakeBackend) Start(_ context.Context, p Plan) (Chat, error) {
	b.plans = append(b.plans, p)
	return b.chat, nil
}

// client drives a Server over pipes like an editor would.
type client struct {
	t    *testing.T
	in   io.WriteCloser
	out  *bufio.Scanner
	next int
	// frames the client read while waiting for a response
	notes []map[string]any
}

func startServer(t *testing.T, b Backend, deny func(dir, tool, input string) string) *client {
	t.Helper()
	cr, sw, err := os.Pipe() // server -> client; buffered like a real stdio pipe
	if err != nil {
		t.Fatal(err)
	}
	sr, cw := io.Pipe() // client -> server
	s := &Server{In: sr, Out: sw, Backend: b,
		Resolve: func(cwd string) (Plan, error) {
			return Plan{Project: "Demo", WorkingDir: cwd, Engine: "claude", Mode: "default",
				Disclosure: "Commandem: Demo on claude, default mode."}, nil
		},
		Deny: deny}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); cw.Close(); sw.Close(); <-done })
	sc := bufio.NewScanner(cr)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<22)
	return &client{t: t, in: cw, out: sc}
}

func (c *client) write(v any) {
	c.t.Helper()
	b, _ := json.Marshal(v)
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		c.t.Fatal(err)
	}
}

func (c *client) read() map[string]any {
	c.t.Helper()
	ch := make(chan map[string]any, 1)
	go func() {
		if c.out.Scan() {
			var m map[string]any
			_ = json.Unmarshal(c.out.Bytes(), &m)
			ch <- m
		} else {
			ch <- nil
		}
	}()
	select {
	case m := <-ch:
		if m == nil {
			c.t.Fatal("server closed stdout")
		}
		return m
	case <-time.After(5 * time.Second):
		c.t.Fatal("timed out waiting for a frame")
	}
	return nil
}

// call sends a request and returns its response, collecting notifications.
func (c *client) call(method string, params any) map[string]any {
	c.t.Helper()
	c.next++
	id := c.next
	c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params})
	return c.awaitResponse(id)
}

func (c *client) awaitResponse(id int) map[string]any {
	c.t.Helper()
	for {
		m := c.read()
		if m["method"] == nil && m["id"] != nil && int(m["id"].(float64)) == id {
			return m
		}
		c.notes = append(c.notes, m)
	}
}

func (c *client) updates() []map[string]any {
	var out []map[string]any
	for _, m := range c.notes {
		if m["method"] == "session/update" {
			out = append(out, m["params"].(map[string]any)["update"].(map[string]any))
		}
	}
	return out
}

func newSession(t *testing.T, c *client) string {
	t.Helper()
	c.call("initialize", map[string]any{"protocolVersion": 1})
	r := c.call("session/new", map[string]any{"cwd": "/work/demo", "mcpServers": []any{}})
	res, ok := r["result"].(map[string]any)
	if !ok {
		t.Fatalf("session/new failed: %v", r)
	}
	return res["sessionId"].(string)
}

func TestHandshake(t *testing.T) {
	c := startServer(t, &fakeBackend{chat: newFakeChat()}, nil)
	r := c.call("initialize", map[string]any{"protocolVersion": 1,
		"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true}, "terminal": true}})
	res := r["result"].(map[string]any)
	if res["protocolVersion"].(float64) != 1 {
		t.Fatalf("protocolVersion: %v", res)
	}
	caps := res["agentCapabilities"].(map[string]any)
	if caps["loadSession"] != false {
		t.Fatalf("loadSession must be false in slice 1: %v", caps)
	}
	if info := res["agentInfo"].(map[string]any); info["name"] != "commandem" {
		t.Fatalf("agentInfo: %v", info)
	}
	r = c.call("no/such", nil)
	if r["error"] == nil || r["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown method should be -32601: %v", r)
	}
}

func TestSessionNewResolvesAndDisclosesPosture(t *testing.T) {
	b := &fakeBackend{chat: newFakeChat()}
	c := startServer(t, b, nil)
	sid := newSession(t, c)
	if sid == "" || len(b.plans) != 1 || b.plans[0].Project != "Demo" || b.plans[0].WorkingDir != "/work/demo" {
		t.Fatalf("plan not resolved from cwd: %+v", b.plans)
	}
	// The disclosure arrives as the first update.
	u := c.read()
	text := u["params"].(map[string]any)["update"].(map[string]any)["content"].(map[string]any)["text"].(string)
	if !strings.Contains(text, "Commandem: Demo on claude") {
		t.Fatalf("missing posture disclosure: %q", text)
	}
}

func TestPromptStreamsReply(t *testing.T) {
	ch := newFakeChat()
	ch.onSend = func(c *fakeChat, _ string) {
		c.events <- Event{Kind: "delta", Text: "Hel"}
		c.events <- Event{Kind: "delta", Text: "lo"}
		c.events <- Event{Kind: "result"}
	}
	c := startServer(t, &fakeBackend{chat: ch}, nil)
	sid := newSession(t, c)
	r := c.call("session/prompt", map[string]any{"sessionId": sid,
		"prompt": []any{map[string]any{"type": "text", "text": "hi"}}})
	if got := r["result"].(map[string]any)["stopReason"]; got != "end_turn" {
		t.Fatalf("stopReason: %v (%v)", got, r)
	}
	var streamed string
	for _, u := range c.updates() {
		if u["sessionUpdate"] == "agent_message_chunk" {
			streamed += u["content"].(map[string]any)["text"].(string)
		}
	}
	if !strings.HasSuffix(streamed, "Hello") {
		t.Fatalf("streamed text: %q", streamed)
	}
	if len(ch.sent) != 1 || ch.sent[0] != "hi" {
		t.Fatalf("prompt not forwarded: %v", ch.sent)
	}
}

func TestCancelStopsPrompt(t *testing.T) {
	ch := newFakeChat() // never replies: the turn hangs until cancelled
	c := startServer(t, &fakeBackend{chat: ch}, nil)
	sid := newSession(t, c)
	c.next++
	id := c.next
	c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt",
		"params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "slow"}}}})
	// session/cancel is a notification: no id.
	time.Sleep(50 * time.Millisecond)
	c.write(map[string]any{"jsonrpc": "2.0", "method": "session/cancel", "params": map[string]any{"sessionId": sid}})
	select {
	case <-ch.interrupt:
	case <-time.After(3 * time.Second):
		t.Fatal("cancel did not interrupt the chat")
	}
	ch.events <- Event{Kind: "result"} // the chat winds the turn down after the interrupt
	r := c.awaitResponse(id)
	if got := r["result"].(map[string]any)["stopReason"]; got != "cancelled" {
		t.Fatalf("stopReason: %v", got)
	}
}

// answerPermission waits for the server's permission request and replies.
func answerPermission(t *testing.T, c *client, optionID string) map[string]any {
	t.Helper()
	for {
		m := c.read()
		if m["method"] == "session/request_permission" {
			c.write(map[string]any{"jsonrpc": "2.0", "id": m["id"],
				"result": map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": optionID}}})
			return m
		}
		c.notes = append(c.notes, m)
	}
}

func TestFloorActionAsksEditor(t *testing.T) {
	for _, tc := range []struct {
		option string
		allow  bool
	}{{"allow_once", true}, {"reject_once", false}} {
		ch := newFakeChat()
		ch.onSend = func(c *fakeChat, _ string) {
			c.events <- Event{Kind: "confirm", ConfirmID: "c1", Tool: "Bash", ToolID: "t1", ToolInput: "git push origin main"}
			<-c.decided
			c.events <- Event{Kind: "result"}
		}
		c := startServer(t, &fakeBackend{chat: ch}, func(string, string, string) string { return "" })
		sid := newSession(t, c)
		c.next++
		id := c.next
		c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt",
			"params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "push"}}}})
		req := answerPermission(t, c, tc.option)
		params := req["params"].(map[string]any)
		if params["sessionId"] != sid || params["toolCall"] == nil || len(params["options"].([]any)) < 2 {
			t.Fatalf("bad permission request: %v", params)
		}
		c.awaitResponse(id)
		ch.mu.Lock()
		got, ok := ch.decisions["c1"]
		ch.mu.Unlock()
		if !ok || got != tc.allow {
			t.Fatalf("option %s: decision = %v (recorded %v), want %v", tc.option, got, ok, tc.allow)
		}
	}
}

func TestOwnerDenyRefusesWithoutAsking(t *testing.T) {
	ch := newFakeChat()
	ch.onSend = func(c *fakeChat, _ string) {
		c.events <- Event{Kind: "confirm", ConfirmID: "c9", Tool: "Bash", ToolID: "t9", ToolInput: "rm -rf /"}
		<-c.decided
		c.events <- Event{Kind: "result"}
	}
	c := startServer(t, &fakeBackend{chat: ch}, func(dir, tool, input string) string {
		if strings.HasPrefix(input, "rm -rf") {
			return `denied by owner rule "rm -rf"`
		}
		return ""
	})
	sid := newSession(t, c)
	c.next++
	id := c.next
	c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt",
		"params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "wipe"}}}})
	for {
		m := c.read()
		if m["method"] == "session/request_permission" {
			t.Fatalf("editor was asked about an owner-denied action: %v", m)
		}
		if m["id"] != nil && m["method"] == nil && int(m["id"].(float64)) == id {
			break
		}
		c.notes = append(c.notes, m)
	}
	ch.mu.Lock()
	got, ok := ch.decisions["c9"]
	ch.mu.Unlock()
	if !ok || got {
		t.Fatalf("owner deny must answer deny: decided=%v allow=%v", ok, got)
	}
	var told bool
	for _, u := range c.updates() {
		if u["sessionUpdate"] == "tool_call_update" && strings.Contains(u["content"].([]any)[0].(map[string]any)["content"].(map[string]any)["text"].(string), "denied by owner") {
			told = true
		}
	}
	if !told {
		t.Fatalf("editor was not told why: %v", c.updates())
	}
}

func TestEditorClosedMeansDeny(t *testing.T) {
	ch := newFakeChat()
	ch.onSend = func(c *fakeChat, _ string) {
		c.events <- Event{Kind: "confirm", ConfirmID: "c2", Tool: "Bash", ToolInput: "git push"}
		<-c.decided
		c.events <- Event{Kind: "result"}
	}
	c := startServer(t, &fakeBackend{chat: ch}, nil)
	sid := newSession(t, c)
	c.next++
	c.write(map[string]any{"jsonrpc": "2.0", "id": c.next, "method": "session/prompt",
		"params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "x"}}}})
	for {
		m := c.read()
		if m["method"] == "session/request_permission" {
			// Cancelled outcome: never an allow.
			c.write(map[string]any{"jsonrpc": "2.0", "id": m["id"],
				"result": map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}})
			break
		}
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		ch.mu.Lock()
		allow, seen := ch.decisions["c2"]
		ch.mu.Unlock()
		if seen && !allow {
			return
		}
		if seen || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ch.mu.Lock()
	allow := ch.decisions["c2"]
	ch.mu.Unlock()
	if allow {
		t.Fatal("a cancelled permission outcome must deny")
	}
}
