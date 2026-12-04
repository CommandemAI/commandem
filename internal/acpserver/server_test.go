package acpserver

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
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
	decisions map[string]Decision
	decided   chan struct{}
	interrupt chan struct{}
	onSend    func(c *fakeChat, text string)
	sendErr   error // when set, Send fails with it
}

func newFakeChat() *fakeChat {
	return &fakeChat{events: make(chan Event, 32), decisions: map[string]Decision{},
		decided: make(chan struct{}, 8), interrupt: make(chan struct{}, 1)}
}
func (c *fakeChat) Events() <-chan Event { return c.events }
func (c *fakeChat) Send(text string) error {
	if c.sendErr != nil {
		return c.sendErr
	}
	c.mu.Lock()
	c.sent = append(c.sent, text)
	c.mu.Unlock()
	if c.onSend != nil {
		go c.onSend(c, text)
	}
	return nil
}
func (c *fakeChat) Interrupt() error { c.interrupt <- struct{}{}; return nil }
func (c *fakeChat) Decide(id string, d Decision) error {
	c.mu.Lock()
	c.decisions[id] = d
	c.mu.Unlock()
	c.decided <- struct{}{}
	return nil
}
func (c *fakeChat) Close() error { return nil }

type fakeBackend struct {
	chat  *fakeChat
	plans []Plan
}

// tmu guards fakeBackend.plans and the registered-folder slices, which the
// server's setup goroutine writes while the test reads.
var tmu sync.Mutex

func (b *fakeBackend) n() int { tmu.Lock(); defer tmu.Unlock(); return len(b.plans) }
func lenOf(s *[]string) int   { tmu.Lock(); defer tmu.Unlock(); return len(*s) }

func (b *fakeBackend) Start(_ context.Context, p Plan) (Chat, error) {
	tmu.Lock()
	defer tmu.Unlock()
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
	return startServerWith(t, func(s *Server) { s.Backend = b; s.Deny = deny })
}

func startServerWith(t *testing.T, cfg func(*Server)) *client {
	t.Helper()
	cr, sw, err := os.Pipe() // server -> client; buffered like a real stdio pipe
	if err != nil {
		t.Fatal(err)
	}
	sr, cw := io.Pipe() // client -> server
	s := &Server{In: sr, Out: sw,
		Resolve: func(cwd string) (Plan, error) {
			return Plan{Project: "Demo", WorkingDir: cwd, Engine: "claude", Mode: "default",
				Disclosure: "Commandem: Demo on claude, default mode."}, nil
		}}
	cfg(s)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Serve(ctx); close(done) }()
	t.Cleanup(func() { cancel(); cw.Close(); sw.Close(); <-done })
	sc := bufio.NewScanner(cr)
	sc.Buffer(make([]byte, 0, 1<<16), 1<<22)
	return &client{t: t, in: cw, out: sc}
}

type memPrefs struct {
	mu sync.Mutex
	st State
}

func (m *memPrefs) Load() State { m.mu.Lock(); defer m.mu.Unlock(); return m.st }
func (m *memPrefs) Save(s State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.st = s
	return nil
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
		d1, ok := ch.decisions["c1"]
		got := d1.Allow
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
	d9, ok := ch.decisions["c9"]
	got := d9.Allow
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
		d2, seen := ch.decisions["c2"]
		allow := d2.Allow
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
	allow := ch.decisions["c2"].Allow
	ch.mu.Unlock()
	if allow {
		t.Fatal("a cancelled permission outcome must deny")
	}
}

// serverRequest waits for a server-to-client request of method and answers it.
func serverRequest(t *testing.T, c *client, method string, result any) map[string]any {
	t.Helper()
	for {
		m := c.read()
		if m["method"] == method {
			c.write(map[string]any{"jsonrpc": "2.0", "id": m["id"], "result": result})
			return m
		}
		c.notes = append(c.notes, m)
	}
}

func selected(option string) map[string]any {
	return map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": option}}
}

func TestSessionOverrideRespectsProject(t *testing.T) {
	b := &fakeBackend{chat: newFakeChat()}
	c := startServerWith(t, func(s *Server) {
		s.Backend = b
		s.Override = func(p Plan, agent, account string) (Plan, error) {
			if agent == "gemini" {
				return p, errors.New("project does not allow gemini")
			}
			if agent != "" {
				p.Engine = agent
			}
			p.Account = account
			return p, nil
		}
	})
	c.call("initialize", map[string]any{"protocolVersion": 1})
	r := c.call("session/new", map[string]any{"cwd": "/w", "_meta": map[string]any{"commandem": map[string]any{"agent": "codex", "account": "work"}}})
	if r["result"] == nil || len(b.plans) != 1 || b.plans[0].Engine != "codex" || b.plans[0].Account != "work" {
		t.Fatalf("override not applied: %v %+v", r, b.plans)
	}
	r = c.call("session/new", map[string]any{"cwd": "/w", "_meta": map[string]any{"commandem": map[string]any{"agent": "gemini"}}})
	if r["error"] == nil || !strings.Contains(r["error"].(map[string]any)["message"].(string), "does not allow") || len(b.plans) != 1 {
		t.Fatalf("a disallowed agent must be refused and not started: %v", r)
	}
	// No override at all keeps the project default.
	c.call("session/new", map[string]any{"cwd": "/w"})
	if b.plans[1].Engine != "claude" {
		t.Fatalf("default engine changed: %+v", b.plans[1])
	}
}

func TestAlwaysAllowSavesAtChosenScope(t *testing.T) {
	for _, tc := range []struct{ option, scope string }{
		{"allow_session", "session"}, {"allow_project", "project"}, {"allow_global", "global"}} {
		ch := newFakeChat()
		ch.onSend = func(c *fakeChat, _ string) {
			c.events <- Event{Kind: "confirm", ConfirmID: "c1", Tool: "Bash", ToolInput: "git push origin main", Pattern: "git push"}
			<-c.decided
			c.events <- Event{Kind: "result"}
		}
		c := startServer(t, &fakeBackend{chat: ch}, nil)
		sid := newSession(t, c)
		c.next++
		id := c.next
		c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt",
			"params": map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "push"}}}})
		req := serverRequest(t, c, "session/request_permission", selected(tc.option))
		offered := map[string]bool{}
		for _, o := range req["params"].(map[string]any)["options"].([]any) {
			offered[o.(map[string]any)["optionId"].(string)] = true
		}
		for _, want := range []string{"allow_once", "allow_session", "allow_project", "allow_global", "reject_once"} {
			if !offered[want] {
				t.Fatalf("option %s not offered: %v", want, offered)
			}
		}
		c.awaitResponse(id)
		ch.mu.Lock()
		d := ch.decisions["c1"]
		ch.mu.Unlock()
		if !d.Allow || d.Scope != tc.scope || d.Pattern != "git push" {
			t.Fatalf("%s: decision %+v", tc.option, d)
		}
	}
}

func TestOwnerDenyBeatsAlwaysAllow(t *testing.T) {
	ch := newFakeChat()
	ch.onSend = func(c *fakeChat, _ string) {
		c.events <- Event{Kind: "confirm", ConfirmID: "c1", Tool: "Bash", ToolInput: "git push", Pattern: "git push"}
		<-c.decided
		c.events <- Event{Kind: "result"}
	}
	c := startServer(t, &fakeBackend{chat: ch}, func(string, string, string) string { return "owner deny" })
	sid := newSession(t, c)
	r := c.call("session/prompt", map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "x"}}})
	if r["result"] == nil || ch.decisions["c1"].Allow || ch.decisions["c1"].Scope != "" {
		t.Fatalf("owner deny must not be savable as allow: %+v", ch.decisions["c1"])
	}
}

func unregistered(registered *[]string) func(*Server) {
	return func(s *Server) {
		s.Resolve = func(cwd string) (Plan, error) {
			tmu.Lock()
			defer tmu.Unlock()
			for _, r := range *registered {
				if r == cwd {
					return Plan{Project: "P", WorkingDir: cwd, Engine: "claude", Disclosure: "ok"}, nil
				}
			}
			return Plan{}, ErrNoProject
		}
		s.Register = func(cwd string) (Plan, error) {
			tmu.Lock()
			*registered = append(*registered, cwd)
			tmu.Unlock()
			return Plan{Project: "P", WorkingDir: cwd, Engine: "claude", Disclosure: "Registered."}, nil
		}
	}
}

func TestUnregisteredFolderOffersRegisterAndRemembersAlways(t *testing.T) {
	var reg []string
	prefs := &memPrefs{}
	b := &fakeBackend{chat: newFakeChat()}
	c := startServerWith(t, func(s *Server) { unregistered(&reg)(s); s.Backend = b; s.Prefs = prefs })
	c.call("initialize", map[string]any{"protocolVersion": 1})
	r := c.call("session/new", map[string]any{"cwd": "/new/one"})
	if r["result"] == nil {
		t.Fatalf("session/new: %v", r)
	}
	req := serverRequest(t, c, "session/request_permission", selected("register_always"))
	opts := req["params"].(map[string]any)["options"].([]any)
	if len(opts) != 3 {
		t.Fatalf("want register / always / decline options: %v", opts)
	}
	// The disclosure follows registration; the chat started on the new project.
	for b.n() == 0 {
		c.read()
	}
	if lenOf(&reg) != 1 || !prefs.Load().AutoRegister {
		t.Fatalf("registered=%v prefs=%+v", reg, prefs.Load())
	}
	// A second new folder registers without asking: answered once, never again.
	c.call("session/new", map[string]any{"cwd": "/new/two"})
	for lenOf(&reg) < 2 {
		m := c.read()
		if m["method"] == "session/request_permission" {
			t.Fatal("asked again after Always register")
		}
	}
}

func TestUnregisteredDeclineIsRememberedAndPromptFails(t *testing.T) {
	var reg []string
	prefs := &memPrefs{}
	b := &fakeBackend{chat: newFakeChat()}
	c := startServerWith(t, func(s *Server) { unregistered(&reg)(s); s.Backend = b; s.Prefs = prefs })
	c.call("initialize", map[string]any{"protocolVersion": 1})
	r := c.call("session/new", map[string]any{"cwd": "/no/thanks"})
	sid := r["result"].(map[string]any)["sessionId"].(string)
	serverRequest(t, c, "session/request_permission", selected("decline"))
	p := c.call("session/prompt", map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "x"}}})
	if p["error"] == nil || lenOf(&reg) != 0 || b.n() != 0 {
		t.Fatalf("declined folder must not register or start a chat: %v %v", p, reg)
	}
	if !prefs.Load().Declined("/no/thanks") {
		t.Fatalf("decline not saved: %+v", prefs.Load())
	}
	// Same folder again: not asked.
	r = c.call("session/new", map[string]any{"cwd": "/no/thanks"})
	sid = r["result"].(map[string]any)["sessionId"].(string)
	p = c.call("session/prompt", map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "x"}}})
	for _, m := range c.notes {
		if m["method"] == "session/request_permission" {
			t.Fatal("asked again after a decline")
		}
	}
	if p["error"] == nil {
		t.Fatalf("second prompt should fail: %v", p)
	}
}

func TestEditorBufferReadAndPreference(t *testing.T) {
	for _, off := range []bool{false, true} {
		ch := newFakeChat()
		ch.onSend = func(c *fakeChat, _ string) { c.events <- Event{Kind: "result"} }
		prefs := &memPrefs{st: State{EditorBuffersOff: off}}
		c := startServerWith(t, func(s *Server) { s.Backend = &fakeBackend{chat: ch}; s.Prefs = prefs })
		c.call("initialize", map[string]any{"protocolVersion": 1,
			"clientCapabilities": map[string]any{"fs": map[string]any{"readTextFile": true}}})
		r := c.call("session/new", map[string]any{"cwd": "/work/demo"})
		sid := r["result"].(map[string]any)["sessionId"].(string)
		c.next++
		id := c.next
		c.write(map[string]any{"jsonrpc": "2.0", "id": id, "method": "session/prompt", "params": map[string]any{
			"sessionId": sid, "prompt": []any{
				map[string]any{"type": "text", "text": "review"},
				map[string]any{"type": "resource_link", "uri": "file:///work/demo/a.go", "name": "a.go"}}}})
		asked := false
		if !off {
			req := serverRequest(t, c, "fs/read_text_file", map[string]any{"content": "UNSAVED EDIT"})
			asked = true
			if req["params"].(map[string]any)["path"] != "/work/demo/a.go" {
				t.Fatalf("wrong path: %v", req)
			}
		}
		c.awaitResponse(id)
		for _, m := range c.notes {
			if m["method"] == "fs/read_text_file" && off {
				t.Fatal("buffer read despite the preference being off")
			}
		}
		ch.mu.Lock()
		sent := strings.Join(ch.sent, "\n")
		ch.mu.Unlock()
		if asked && !strings.Contains(sent, "UNSAVED EDIT") {
			t.Fatalf("buffer content not sent to the agent: %q", sent)
		}
		if off && (strings.Contains(sent, "UNSAVED") || !strings.Contains(sent, "/work/demo/a.go")) {
			t.Fatalf("off: should mention the path only: %q", sent)
		}
	}
}
