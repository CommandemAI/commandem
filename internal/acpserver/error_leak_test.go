package acpserver

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"

	"github.com/CommandemAI/commandem/internal/errleak"
)

type failingBackend struct{ err error }

func (b failingBackend) Start(context.Context, Plan) (Chat, error) { return nil, b.err }

// An ACP client (an editor) gets JSON-RPC errors and session updates. None may
// carry a path, a trace, a token or a raw Go error: each failure becomes a
// fixed message and the detail stays in the local log.
func TestACPErrorsNeverLeakInternalDetail(t *testing.T) {
	_, pathErr := os.Open("/Users/someone/.config/commandem/secret-token.json")
	leaky := func(what string) error {
		return errors.New(what + ": " + pathErr.Error() + " goroutine 1 [running] Bearer abcdefgh12345678")
	}
	prompt := func(sid string) map[string]any {
		return map[string]any{"sessionId": sid, "prompt": []any{map[string]any{"type": "text", "text": "hi"}}}
	}
	check := func(t *testing.T, what string, v any, notes []map[string]any) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"frame": v, "notes": notes})
		if f := errleak.Check(string(b), "secret-token.json"); len(f) != 0 {
			t.Errorf("%s leaks %v: %s", what, f, b)
		}
	}

	t.Run("resolve error", func(t *testing.T) {
		c := startServerWith(t, func(s *Server) {
			s.Backend = &fakeBackend{chat: newFakeChat()}
			s.Resolve = func(string) (Plan, error) { return Plan{}, leaky("resolve") }
		})
		c.call("initialize", map[string]any{"protocolVersion": 1})
		r := c.call("session/new", map[string]any{"cwd": "/work/demo"})
		if r["error"] == nil {
			t.Fatalf("fixture did not fail: %v", r)
		}
		check(t, "session/new resolve error", r, c.notes)
	})
	t.Run("override error", func(t *testing.T) {
		c := startServerWith(t, func(s *Server) {
			s.Backend = &fakeBackend{chat: newFakeChat()}
			s.Override = func(Plan, string, string) (Plan, error) { return Plan{}, leaky("override") }
		})
		c.call("initialize", map[string]any{"protocolVersion": 1})
		r := c.call("session/new", map[string]any{"cwd": "/work/demo", "_meta": map[string]any{"commandem": map[string]any{"agent": "codex"}}})
		check(t, "session/new override error", r, c.notes)
	})
	t.Run("backend start error", func(t *testing.T) {
		c := startServerWith(t, func(s *Server) { s.Backend = failingBackend{leaky("start")} })
		c.call("initialize", map[string]any{"protocolVersion": 1})
		r := c.call("session/new", map[string]any{"cwd": "/work/demo"})
		if r["error"] == nil {
			t.Fatalf("fixture did not fail: %v", r)
		}
		check(t, "session/new start error", r, c.notes)
	})
	t.Run("chat send error", func(t *testing.T) {
		ch := newFakeChat()
		c := startServer(t, &fakeBackend{chat: ch}, nil)
		sid := newSession(t, c)
		ch.sendErr = leaky("send")
		r := c.call("session/prompt", prompt(sid))
		if r["error"] == nil {
			t.Fatalf("fixture did not fail: %v", r)
		}
		check(t, "session/prompt send error", r, c.notes)
	})
	t.Run("chat error event", func(t *testing.T) {
		ch := newFakeChat()
		ch.onSend = func(c *fakeChat, _ string) {
			c.events <- Event{Kind: "error", Message: "open /Users/someone/.config/x: permission denied"}
		}
		c := startServer(t, &fakeBackend{chat: ch}, nil)
		sid := newSession(t, c)
		r := c.call("session/prompt", prompt(sid))
		if r["error"] == nil {
			t.Fatalf("fixture did not fail: %v", r)
		}
		check(t, "session/prompt error event", r, c.notes)
	})
	t.Run("register error", func(t *testing.T) {
		c := startServerWith(t, func(s *Server) {
			s.Backend = &fakeBackend{chat: newFakeChat()}
			s.Resolve = func(string) (Plan, error) { return Plan{}, ErrNoProject }
			s.Register = func(string) (Plan, error) { return Plan{}, leaky("register") }
			s.Prefs = &memPrefs{st: State{AutoRegister: true}}
		})
		c.call("initialize", map[string]any{"protocolVersion": 1})
		r := c.call("session/new", map[string]any{"cwd": "/work/new"})
		sid, _ := r["result"].(map[string]any)["sessionId"].(string)
		p := c.call("session/prompt", prompt(sid))
		check(t, "unregistered folder setup failure", p, c.notes)
	})
}
