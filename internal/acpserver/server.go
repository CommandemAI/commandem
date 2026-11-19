// Package acpserver lets Commandem be an Agent Client Protocol AGENT for
// editors (Zed, JetBrains, ...). It is a thin stdio bridge: each ACP session
// is one Commandem chat, and this package only translates vocabularies.
// Guardrails, gate, receipts and directives stay in the chat engine. See
// docs/design-commandem-acp-agent.md.
//
// stdio only: nothing here listens or dials. stdout carries protocol frames
// and nothing else.
package acpserver

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
)

// Plan is the resolved session: which project, engine and posture a new
// editor session maps to. It is also what `acp serve --dry-run` prints.
type Plan struct {
	Project    string   `json:"project"`
	WorkingDir string   `json:"working_dir"`
	Engine     string   `json:"engine"`
	Mode       string   `json:"mode"`
	Argv       []string `json:"argv,omitempty"`
	Disclosure string   `json:"disclosure"`
}

// Event is one line of the chat's JSONL event stream, reduced to what the
// bridge translates.
type Event struct {
	Kind      string `json:"event"`
	Text      string `json:"text,omitempty"`
	Role      string `json:"role,omitempty"`
	Tool      string `json:"tool,omitempty"`
	ToolID    string `json:"tool_id,omitempty"`
	ToolInput string `json:"tool_input,omitempty"`
	ToolError bool   `json:"tool_error,omitempty"`
	ConfirmID string `json:"confirm_id,omitempty"`
	Message   string `json:"message,omitempty"`
}

// Chat is one running Commandem chat, the underlying agent seam.
type Chat interface {
	Events() <-chan Event // closed when the chat exits
	Send(text string) error
	Interrupt() error
	Decide(confirmID string, allow bool) error
	Close() error
}

// Backend starts a chat for a plan.
type Backend interface {
	Start(ctx context.Context, p Plan) (Chat, error)
}

// Server is one ACP agent connection over stdio.
type Server struct {
	In      io.Reader
	Out     io.Writer
	Backend Backend
	// Resolve maps an editor cwd to a session plan (a registered project).
	Resolve func(cwd string) (Plan, error)
	// Deny re-tests a gated call against owner policy and returns a non-empty
	// reason when it is denied. nil means no extra check.
	Deny func(workingDir, tool, input string) string

	wmu      sync.Mutex
	mu       sync.Mutex
	sessions map[string]*session
	pending  map[string]chan json.RawMessage // outgoing request id -> reply
	nextOut  int
}

type session struct {
	id        string
	plan      Plan
	chat      Chat
	busy      bool
	cancelled bool
}

type frame struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

const (
	errMethodNotFound = -32601
	errInvalidParams  = -32602
	errInternal       = -32603
)

func (s *Server) send(v map[string]any) {
	v["jsonrpc"] = "2.0"
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_, _ = s.Out.Write(append(b, '\n'))
}

func (s *Server) reply(id json.RawMessage, result any) {
	s.send(map[string]any{"id": id, "result": result})
}

func (s *Server) fail(id json.RawMessage, code int, msg string) {
	s.send(map[string]any{"id": id, "error": map[string]any{"code": code, "message": msg}})
}

func (s *Server) update(sid string, u map[string]any) {
	s.send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": sid, "update": u}})
}

func textChunk(kind, text string) map[string]any {
	return map[string]any{"sessionUpdate": kind, "content": map[string]any{"type": "text", "text": text}}
}

// Serve reads frames until the input closes or ctx ends.
func (s *Server) Serve(ctx context.Context) error {
	s.sessions = map[string]*session{}
	s.pending = map[string]chan json.RawMessage{}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer func() {
		s.mu.Lock()
		for _, se := range s.sessions {
			_ = se.chat.Close()
		}
		s.mu.Unlock()
	}()
	sc := bufio.NewScanner(s.In)
	sc.Buffer(make([]byte, 0, 1<<16), 16<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var f frame
		if err := json.Unmarshal([]byte(line), &f); err != nil {
			s.fail(json.RawMessage("null"), -32700, "parse error")
			continue
		}
		switch {
		case f.Method == "":
			s.routeResponse(f)
		default:
			s.dispatch(ctx, f)
		}
	}
	return sc.Err()
}

func (s *Server) routeResponse(f frame) {
	s.mu.Lock()
	ch := s.pending[string(f.ID)]
	delete(s.pending, string(f.ID))
	s.mu.Unlock()
	if ch == nil {
		return
	}
	if f.Error != nil {
		ch <- nil
		return
	}
	ch <- f.Result
}

func (s *Server) dispatch(ctx context.Context, f frame) {
	notification := len(f.ID) == 0
	switch f.Method {
	case "initialize":
		// The client's fs and terminal capabilities are deliberately ignored:
		// the underlying agent works inside Commandem's confinement.
		s.reply(f.ID, map[string]any{
			"protocolVersion": 1,
			"agentCapabilities": map[string]any{
				"loadSession":        false,
				"promptCapabilities": map[string]any{"image": false, "audio": false, "embeddedContext": false},
			},
			"agentInfo":   map[string]any{"name": "commandem", "title": "Commandem", "version": "slice-1"},
			"authMethods": []any{},
		})
	case "session/new":
		s.sessionNew(ctx, f)
	case "session/prompt":
		// Run off the read loop so session/cancel and permission replies
		// keep flowing while a turn is in flight.
		go s.sessionPrompt(ctx, f)
	case "session/cancel":
		var p struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(f.Params, &p)
		if se := s.lookup(p.SessionID); se != nil {
			_ = se.chat.Interrupt()
			s.mu.Lock()
			se.cancelled = true
			s.mu.Unlock()
		}
	default:
		if !notification {
			s.fail(f.ID, errMethodNotFound, "method not found: "+f.Method)
		}
	}
}

func (s *Server) lookup(id string) *session {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[id]
}

func (s *Server) sessionNew(ctx context.Context, f frame) {
	var p struct {
		Cwd string `json:"cwd"`
	}
	if err := json.Unmarshal(f.Params, &p); err != nil || p.Cwd == "" {
		s.fail(f.ID, errInvalidParams, "session/new needs a cwd")
		return
	}
	plan, err := s.Resolve(p.Cwd)
	if err != nil {
		s.fail(f.ID, errInvalidParams, err.Error())
		return
	}
	chat, err := s.Backend.Start(ctx, plan)
	if err != nil {
		s.fail(f.ID, errInternal, "could not start a Commandem chat: "+err.Error())
		return
	}
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	id := "cmd-" + hex.EncodeToString(raw[:])
	s.mu.Lock()
	s.sessions[id] = &session{id: id, plan: plan, chat: chat}
	s.mu.Unlock()
	s.reply(f.ID, map[string]any{"sessionId": id})
	s.update(id, textChunk("agent_message_chunk", plan.Disclosure))
}

func promptText(raw json.RawMessage) (string, error) {
	var p struct {
		Prompt []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"prompt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	var parts []string
	for _, b := range p.Prompt {
		if b.Type != "text" {
			return "", fmt.Errorf("content type %q is not supported yet; send text", b.Type)
		}
		parts = append(parts, b.Text)
	}
	return strings.Join(parts, "\n"), nil
}

func (s *Server) sessionPrompt(ctx context.Context, f frame) {
	var p struct {
		SessionID string `json:"sessionId"`
	}
	_ = json.Unmarshal(f.Params, &p)
	se := s.lookup(p.SessionID)
	if se == nil {
		s.fail(f.ID, errInvalidParams, "unknown session")
		return
	}
	text, err := promptText(f.Params)
	if err != nil {
		s.fail(f.ID, errInvalidParams, err.Error())
		return
	}
	s.mu.Lock()
	if se.busy {
		s.mu.Unlock()
		s.fail(f.ID, errInvalidParams, "a prompt is already running in this session")
		return
	}
	se.busy = true
	se.cancelled = false
	s.mu.Unlock()
	defer func() { s.mu.Lock(); se.busy = false; s.mu.Unlock() }()

	if err := se.chat.Send(text); err != nil {
		s.fail(f.ID, errInternal, err.Error())
		return
	}
	events := se.chat.Events()
	for {
		select {
		case <-ctx.Done():
			s.fail(f.ID, errInternal, "server stopped")
			return
		case ev, ok := <-events:
			if !ok {
				s.fail(f.ID, errInternal, "the Commandem chat ended")
				return
			}
			switch ev.Kind {
			case "result":
				s.mu.Lock()
				was := se.cancelled
				se.cancelled = false
				s.mu.Unlock()
				reason := "end_turn"
				if was {
					reason = "cancelled"
				}
				s.reply(f.ID, map[string]any{"stopReason": reason})
				return
			case "error":
				s.fail(f.ID, errInternal, ev.Message)
				return
			default:
				s.translate(ctx, se, ev)
			}
		}
	}
}

func (s *Server) translate(ctx context.Context, se *session, ev Event) {
	switch ev.Kind {
	case "delta":
		s.update(se.id, textChunk("agent_message_chunk", ev.Text))
	case "message":
		if ev.Role == "" || ev.Role == "assistant" {
			s.update(se.id, textChunk("agent_message_chunk", ev.Text))
		}
	case "thinking":
		s.update(se.id, textChunk("agent_thought_chunk", ev.Text))
	case "notice":
		s.update(se.id, textChunk("agent_message_chunk", "Commandem: "+ev.Text+"\n"))
	case "tool":
		s.update(se.id, map[string]any{"sessionUpdate": "tool_call", "toolCallId": ev.ToolID,
			"title": toolTitle(ev), "kind": "other", "status": "in_progress"})
	case "tool_result":
		st := "completed"
		if ev.ToolError {
			st = "failed"
		}
		s.update(se.id, toolUpdate(ev.ToolID, st, ev.Text))
	case "confirm":
		s.confirm(ctx, se, ev)
	}
}

func toolTitle(ev Event) string {
	t := ev.Tool
	if ev.ToolInput != "" {
		t += ": " + ev.ToolInput
	}
	return t
}

func toolUpdate(id, status, text string) map[string]any {
	return map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": id, "status": status,
		"content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": text}}}}
}

// confirm settles a gated call. Owner deny wins before the editor is asked;
// anything but an explicit allow selection is a deny.
func (s *Server) confirm(ctx context.Context, se *session, ev Event) {
	if s.Deny != nil {
		if reason := s.Deny(se.plan.WorkingDir, ev.Tool, ev.ToolInput); reason != "" {
			_ = se.chat.Decide(ev.ConfirmID, false)
			s.update(se.id, toolUpdate(ev.ToolID, "failed", "Refused: "+reason))
			return
		}
	}
	allow := s.askEditor(ctx, se, ev)
	_ = se.chat.Decide(ev.ConfirmID, allow)
}

func (s *Server) askEditor(ctx context.Context, se *session, ev Event) bool {
	s.mu.Lock()
	s.nextOut++
	id := fmt.Sprintf("%d", s.nextOut)
	ch := make(chan json.RawMessage, 1)
	s.pending[id] = ch
	s.mu.Unlock()
	s.send(map[string]any{"id": json.Number(id), "method": "session/request_permission", "params": map[string]any{
		"sessionId": se.id,
		"toolCall": map[string]any{"toolCallId": ev.ToolID, "title": toolTitle(ev), "kind": "other",
			"status": "pending"},
		"options": []any{
			map[string]any{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
			map[string]any{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
		},
	}})
	select {
	case <-ctx.Done():
		return false
	case raw := <-ch:
		var r struct {
			Outcome struct {
				Outcome  string `json:"outcome"`
				OptionID string `json:"optionId"`
			} `json:"outcome"`
		}
		if raw == nil || json.Unmarshal(raw, &r) != nil {
			return false
		}
		return r.Outcome.Outcome == "selected" && r.Outcome.OptionID == "allow_once"
	}
}

// ErrNoProject is returned by resolvers when cwd is not a registered project.
var ErrNoProject = errors.New("no registered Commandem project contains this folder; run `commandem add <path>` first")
