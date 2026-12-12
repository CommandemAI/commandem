// Package acpserver lets Commandem be an Agent Client Protocol AGENT for
// editors (Zed, JetBrains, ...). It is a thin stdio bridge: each ACP session
// is one Commandem chat, and this package only translates vocabularies.
// Guardrails, gate, receipts and directives stay in the chat engine. See
// the commandem acp agent design note (internal).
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
	"net/url"
	"strings"
	"sync"

	"github.com/CommandemAI/commandem/internal/safeerr"
)

// Plan is the resolved session: which project, engine and posture a new
// editor session maps to. It is also what `acp serve --dry-run` prints.
type Plan struct {
	Project    string   `json:"project"`
	WorkingDir string   `json:"working_dir"`
	Engine     string   `json:"engine"`
	Account    string   `json:"account,omitempty"`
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
	Pattern   string `json:"pattern,omitempty"`
	Message   string `json:"message,omitempty"`
}

// Chat is one running Commandem chat, the underlying agent seam.
type Chat interface {
	Events() <-chan Event // closed when the chat exits
	Send(text string) error
	Interrupt() error
	Decide(confirmID string, d Decision) error
	Close() error
}

// Decision answers a chat confirm. Scope is "" for a one-time answer, else
// "session", "project" or "global" with the Pattern to save (the chat gate
// does the saving and still lets owner deny and ask rules win).
type Decision struct {
	Allow   bool
	Scope   string
	Pattern string
}

// Prefs is the editor-session preference store (acp_serve.json in production).
type Prefs interface {
	Load() State
	Save(State) error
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
	// Register registers an unregistered folder as a project and returns its
	// plan. nil disables the registration offer.
	Register func(cwd string) (Plan, error)
	// Override applies a per-session agent/account choice from the editor,
	// refusing one the project does not allow. nil refuses any override.
	Override func(p Plan, agent, account string) (Plan, error)
	// Prefs holds the saved answers (auto-register, editor buffers, declined
	// folders). nil behaves as defaults and saves nothing.
	Prefs Prefs

	readText bool // client advertised fs.readTextFile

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
	ready     chan struct{} // closed when setup finished (chat started or failed)
	setupMsg  string        // the remote-safe reason setup failed (empty when it did not)
}

func (se *session) isReady() bool {
	select {
	case <-se.ready:
		return true
	default:
		return false
	}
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
			if se.isReady() && se.chat != nil {
				_ = se.chat.Close()
			}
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
		var ip struct {
			ClientCapabilities struct {
				FS struct {
					ReadTextFile bool `json:"readTextFile"`
				} `json:"fs"`
			} `json:"clientCapabilities"`
		}
		_ = json.Unmarshal(f.Params, &ip)
		s.readText = ip.ClientCapabilities.FS.ReadTextFile
		// Terminals are never used (the agent runs commands inside Commandem's
		// confinement). fs/read_text_file is used read-only, and only for files
		// the editor attaches to a prompt, so unsaved buffers can be read.
		s.reply(f.ID, map[string]any{
			"protocolVersion": 1,
			"agentCapabilities": map[string]any{
				"loadSession":        false,
				"promptCapabilities": map[string]any{"image": false, "audio": false, "embeddedContext": true},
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
		if se := s.lookup(p.SessionID); se != nil && se.isReady() && se.chat != nil {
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

func (s *Server) prefs() State {
	if s.Prefs == nil {
		return State{}
	}
	return s.Prefs.Load()
}

func (s *Server) savePrefs(st State) {
	if s.Prefs != nil {
		_ = s.Prefs.Save(st)
	}
}

func (s *Server) sessionNew(ctx context.Context, f frame) {
	var p struct {
		Cwd  string `json:"cwd"`
		Meta struct {
			Commandem struct {
				Agent   string `json:"agent"`
				Account string `json:"account"`
			} `json:"commandem"`
		} `json:"_meta"`
	}
	if err := json.Unmarshal(f.Params, &p); err != nil || p.Cwd == "" {
		s.fail(f.ID, errInvalidParams, "session/new needs a cwd")
		return
	}
	override := func(plan Plan) (Plan, error) {
		agent, account := p.Meta.Commandem.Agent, p.Meta.Commandem.Account
		if agent == "" && account == "" {
			return plan, nil
		}
		if s.Override == nil {
			return plan, errors.New("this server does not accept an agent or account override")
		}
		return s.Override(plan, agent, account)
	}
	plan, err := s.Resolve(p.Cwd)
	if errors.Is(err, ErrNoProject) && s.Register != nil {
		s.setupUnregistered(ctx, f, p.Cwd, override)
		return
	}
	if err != nil {
		s.fail(f.ID, errInvalidParams, safeerr.Clean(err.Error(), "this folder could not be matched to a Commandem project"))
		return
	}
	if plan, err = override(plan); err != nil {
		s.fail(f.ID, errInvalidParams, safeerr.Clean(err.Error(), "that agent or account choice cannot be used"))
		return
	}
	chat, err := s.Backend.Start(ctx, plan)
	if err != nil {
		s.fail(f.ID, errInternal, "could not start a Commandem chat: "+safeerr.Clean(err.Error(), "see the Commandem log"))
		return
	}
	se := s.addSession(plan)
	se.chat = chat
	close(se.ready)
	s.reply(f.ID, map[string]any{"sessionId": se.id})
	s.update(se.id, textChunk("agent_message_chunk", plan.Disclosure))
}

func (s *Server) addSession(plan Plan) *session {
	var raw [8]byte
	_, _ = rand.Read(raw[:])
	id := "cmd-" + hex.EncodeToString(raw[:])
	se := &session{id: id, plan: plan, ready: make(chan struct{})}
	s.mu.Lock()
	s.sessions[id] = se
	s.mu.Unlock()
	return se
}

// setupUnregistered handles a folder that is not a registered project: reply
// with a session at once, then register (saved choice) or ask the editor. The
// first prompt waits for setup. An answered question is never asked again.
func (s *Server) setupUnregistered(ctx context.Context, f frame, cwd string, override func(Plan) (Plan, error)) {
	se := s.addSession(Plan{WorkingDir: cwd})
	s.reply(f.ID, map[string]any{"sessionId": se.id})
	go func() {
		defer close(se.ready)
		fail := func(err error, say string) {
			se.setupMsg = safeerr.Clean(err.Error(), "its setup failed; see the Commandem log")
			s.update(se.id, textChunk("agent_message_chunk", "Commandem: "+say+"\n"))
		}
		st := s.prefs()
		if st.Declined(cwd) {
			fail(ErrNoProject, "this folder is not registered (you declined earlier). Run `commandem add "+cwd+"` to use it.")
			return
		}
		if !st.AutoRegister {
			switch s.askRegister(ctx, se, cwd) {
			case "register_always":
				st.AutoRegister = true
				s.savePrefs(st)
			case "register_once":
			default:
				st.AddDeclined(cwd)
				s.savePrefs(st)
				fail(ErrNoProject, "folder not registered. Run `commandem add "+cwd+"` to use it.")
				return
			}
		}
		plan, err := s.Register(cwd)
		if err == nil {
			plan, err = override(plan)
		}
		if err != nil {
			fail(err, "could not register this folder: "+safeerr.Clean(err.Error(), "see the Commandem log"))
			return
		}
		chat, err := s.Backend.Start(ctx, plan)
		if err != nil {
			fail(err, "could not start a Commandem chat: "+safeerr.Clean(err.Error(), "see the Commandem log"))
			return
		}
		se.plan, se.chat = plan, chat
		s.update(se.id, textChunk("agent_message_chunk", plan.Disclosure))
	}()
}

func (s *Server) askRegister(ctx context.Context, se *session, cwd string) string {
	return s.askOptions(ctx, se.id, map[string]any{"toolCallId": "register-" + se.id,
		"title": "Register " + cwd + " as a Commandem project?", "kind": "other", "status": "pending"},
		[]any{
			map[string]any{"optionId": "register_once", "name": "Register this folder", "kind": "allow_once"},
			map[string]any{"optionId": "register_always", "name": "Always register new folders", "kind": "allow_always"},
			map[string]any{"optionId": "decline", "name": "Not now", "kind": "reject_once"},
		})
}

// buildPrompt flattens the prompt blocks into one chat turn. A resource_link
// to a file is read through the editor (fs/read_text_file) so unsaved changes
// are seen; this is read-only and obeys the editor_buffers preference. Other
// content types are refused, never dropped silently.
func (s *Server) buildPrompt(ctx context.Context, se *session, raw json.RawMessage) (string, error) {
	var p struct {
		Prompt []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			URI      string `json:"uri"`
			Name     string `json:"name"`
			Resource struct {
				URI  string `json:"uri"`
				Text string `json:"text"`
			} `json:"resource"`
		} `json:"prompt"`
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return "", err
	}
	var parts []string
	for _, b := range p.Prompt {
		switch b.Type {
		case "text":
			parts = append(parts, b.Text)
		case "resource":
			parts = append(parts, fmt.Sprintf("File %s (editor buffer):\n%s", fileURIPath(b.Resource.URI), b.Resource.Text))
		case "resource_link":
			path := fileURIPath(b.URI)
			if path == "" || !s.readText || s.prefs().EditorBuffersOff {
				parts = append(parts, "Attached file: "+firstNonEmpty(path, b.URI))
				continue
			}
			res := s.request(ctx, "fs/read_text_file", map[string]any{"sessionId": se.id, "path": path})
			var r struct {
				Content string `json:"content"`
			}
			if res == nil || json.Unmarshal(res, &r) != nil {
				parts = append(parts, "Attached file (could not read the editor buffer): "+path)
				continue
			}
			parts = append(parts, fmt.Sprintf("File %s (editor buffer, may include unsaved changes):\n%s", path, r.Content))
		default:
			return "", fmt.Errorf("content type %q is not supported yet; send text", b.Type)
		}
	}
	return strings.Join(parts, "\n"), nil
}

func fileURIPath(uri string) string {
	if !strings.HasPrefix(uri, "file://") {
		return ""
	}
	u, err := url.Parse(uri)
	if err != nil {
		return ""
	}
	return u.Path
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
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
	<-se.ready
	if se.setupMsg != "" || se.chat == nil {
		s.fail(f.ID, errInternal, "this session has no chat: "+se.setupMsg)
		return
	}
	text, err := s.buildPrompt(ctx, se, f.Params)
	if err != nil {
		s.fail(f.ID, errInvalidParams, safeerr.Clean(err.Error(), "the prompt could not be read"))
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
		s.fail(f.ID, errInternal, safeerr.Report("acp send prompt", err, "could not send the prompt to the Commandem chat"))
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
				s.fail(f.ID, errInternal, safeerr.Clean(ev.Message, "the Commandem chat reported an error"))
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
// anything but an explicit allow selection is a deny. "Always allow" is saved
// at the scope the user picks (the chat gate writes it; owner deny and ask
// rules still win there).
func (s *Server) confirm(ctx context.Context, se *session, ev Event) {
	if s.Deny != nil {
		if reason := s.Deny(se.plan.WorkingDir, ev.Tool, ev.ToolInput); reason != "" {
			_ = se.chat.Decide(ev.ConfirmID, Decision{})
			s.update(se.id, toolUpdate(ev.ToolID, "failed", "Refused: "+reason))
			return
		}
	}
	opts := []any{map[string]any{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"}}
	if ev.Pattern != "" {
		opts = append(opts,
			map[string]any{"optionId": "allow_session", "name": "Always allow (this session)", "kind": "allow_always"},
			map[string]any{"optionId": "allow_project", "name": "Always allow (this project)", "kind": "allow_always"},
			map[string]any{"optionId": "allow_global", "name": "Always allow (everywhere)", "kind": "allow_always"})
	}
	opts = append(opts, map[string]any{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"})
	choice := s.askOptions(ctx, se.id, map[string]any{"toolCallId": ev.ToolID, "title": toolTitle(ev),
		"kind": "other", "status": "pending"}, opts)
	d := Decision{}
	switch choice {
	case "allow_once":
		d.Allow = true
	case "allow_session", "allow_project", "allow_global":
		d = Decision{Allow: true, Scope: strings.TrimPrefix(choice, "allow_"), Pattern: ev.Pattern}
	}
	_ = se.chat.Decide(ev.ConfirmID, d)
}

// request sends an agent-to-client request and waits for its result. nil means
// an error reply or a stopped server.
func (s *Server) request(ctx context.Context, method string, params any) json.RawMessage {
	s.mu.Lock()
	s.nextOut++
	id := fmt.Sprintf("%d", s.nextOut)
	ch := make(chan json.RawMessage, 1)
	s.pending[id] = ch
	s.mu.Unlock()
	s.send(map[string]any{"id": json.Number(id), "method": method, "params": params})
	select {
	case <-ctx.Done():
		return nil
	case raw := <-ch:
		return raw
	}
}

// askOptions asks the editor to choose one option; "" means anything but a
// selection (cancel, error, closed editor).
func (s *Server) askOptions(ctx context.Context, sid string, toolCall map[string]any, options []any) string {
	raw := s.request(ctx, "session/request_permission", map[string]any{
		"sessionId": sid, "toolCall": toolCall, "options": options})
	var r struct {
		Outcome struct {
			Outcome  string `json:"outcome"`
			OptionID string `json:"optionId"`
		} `json:"outcome"`
	}
	if raw == nil || json.Unmarshal(raw, &r) != nil || r.Outcome.Outcome != "selected" {
		return ""
	}
	return r.Outcome.OptionID
}

// ErrNoProject is returned by resolvers when cwd is not a registered project.
var ErrNoProject = errors.New("no registered Commandem project contains this folder; run `commandem add <path>` first")
