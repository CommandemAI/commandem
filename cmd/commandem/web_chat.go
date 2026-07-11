package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// The remote chat surface: retrieve + resume Claude chats over the same
// bearer-auth'd, Tailscale-frontable HTTP server as the rest of /api. Every
// session stays ON THIS MACHINE (~/.claude transcripts); these endpoints only
// read them and stream a resumed turn -- nothing syncs to a cloud, so the
// local-first / data-sovereignty contract is intact. Transport-agnostic: the
// handlers don't know or care whether the reader reached them over Tailscale,
// a Cloudflare Tunnel, WireGuard, or the LAN.
//
//   GET  /api/sessions?project=X            list a project's chat sessions
//   GET  /api/session?project=X&id=Y        one session's messages (transcript)
//   POST /api/chat  {project,resume,message} resume + send a turn, stream NDJSON
//
// /api/chat is MUTATING (it spawns claude and spends your subscription quota),
// so it rides the same AllowDispatch gate + >=32-char token as /api/dispatch.

// --- GET /api/sessions: list a project's chat sessions (read-only) ---

func (s *webServer) handleSessions(w http.ResponseWriter, r *http.Request) {
	p, code := resolveProject(r.URL.Query().Get("project"))
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	sessions, err := claude.Sessions(p.WorkingDir)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"project": p.Name, "sessions": sessions})
}

// --- GET /api/session: one session's messages (read-only transcript) ---

type webChatMessage struct {
	Role string    `json:"role"` // user | assistant
	Text string    `json:"text"`
	TS   time.Time `json:"ts,omitempty"`
}

func (s *webServer) handleSessionMessages(w http.ResponseWriter, r *http.Request) {
	p, code := resolveProject(r.URL.Query().Get("project"))
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		http.Error(w, `{"error":"missing id"}`, http.StatusBadRequest)
		return
	}
	path, ok := claude.SessionPath(p.WorkingDir, id)
	if !ok {
		http.Error(w, `{"error":"session not found"}`, http.StatusNotFound)
		return
	}
	msgs, err := readTranscriptMessages(path)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{"project": p.Name, "id": id, "messages": msgs})
}

// readTranscriptMessages parses a claude session .jsonl into user/assistant
// text turns. It is deliberately minimal (text content only; tool_use / tool_
// result and system lines are skipped) -- enough for a phone to render the
// conversation before resuming it. Torn trailing lines are ignored.
func readTranscriptMessages(path string) ([]webChatMessage, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var out []webChatMessage
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
	for sc.Scan() {
		var line struct {
			Type    string    `json:"type"`
			Ts      time.Time `json:"timestamp"`
			Message struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal(sc.Bytes(), &line); err != nil {
			continue // torn / non-JSON line
		}
		if line.Type != "user" && line.Type != "assistant" {
			continue
		}
		text := extractText(line.Message.Content)
		if strings.TrimSpace(text) == "" {
			continue
		}
		role := line.Message.Role
		if role == "" {
			role = line.Type
		}
		out = append(out, webChatMessage{Role: role, Text: text, TS: line.Ts})
	}
	return out, nil
}

// extractText pulls the concatenated text from a claude content field, which is
// either a plain string or an array of {type:"text",text:...} blocks.
func extractText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(raw, &blocks) != nil {
		return ""
	}
	var b strings.Builder
	for _, bl := range blocks {
		if bl.Type == "text" && bl.Text != "" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(bl.Text)
		}
	}
	return b.String()
}

// --- POST /api/chat: resume a session + send one turn, stream NDJSON ---

type webChatRequest struct {
	Project string `json:"project"`
	Resume  string `json:"resume"` // session id to continue; "" starts fresh
	Message string `json:"message"`
	Mode    string `json:"mode"`  // "" -> default
	Model   string `json:"model"` // "" -> claude default
	Effort  string `json:"effort"`
}

func (s *webServer) handleChat(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		http.Error(w, `{"error":"chat is disabled; start the server with --allow-dispatch"}`, http.StatusForbidden)
		return
	}
	var req webChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, `{"error":"invalid JSON body"}`, http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		http.Error(w, `{"error":"missing message"}`, http.StatusBadRequest)
		return
	}
	p, code := resolveProject(req.Project)
	if code != 0 {
		http.Error(w, `{"error":"project not found"}`, http.StatusNotFound)
		return
	}

	// Stream the ChatEvent NDJSON straight to the response as claude produces
	// it. One HTTP request = one turn: we feed exactly the message then EOF, so
	// the proxy runs the turn, streams events (including the new session id for
	// the client to resume next time), and returns. The turn is bounded by the
	// request context (the client can cancel by disconnecting).
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("X-Accel-Buffering", "no") // defeat proxy buffering (nginx)
	fw := &flushWriter{w: w}

	ctx := r.Context()
	err := agents.Chat(ctx, agents.ChatOpts{
		Project:    p.Name,
		WorkingDir: p.WorkingDir,
		Mode:       req.Mode,
		ResumeID:   req.Resume,
		Model:      req.Model,
		Effort:     req.Effort,
	}, strings.NewReader(req.Message+"\n"), fw)
	if err != nil && ctx.Err() == nil {
		// The stream already started (status 200 sent), so surface the error as
		// a final NDJSON error event rather than an HTTP code.
		enc := json.NewEncoder(fw)
		_ = enc.Encode(map[string]string{"event": "error", "message": err.Error()})
	}
}

// flushWriter flushes after every write so NDJSON events reach the phone as
// they're produced, not buffered until the turn ends.
type flushWriter struct{ w http.ResponseWriter }

func (fw *flushWriter) Write(b []byte) (int, error) {
	n, err := fw.w.Write(b)
	if f, ok := fw.w.(http.Flusher); ok {
		f.Flush()
	}
	return n, err
}

// writeJSON is the shared JSON responder for the read endpoints.
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// --- GET /api/health: authenticated capability probe --------------------
//
// The client reachability contract (the app must never lie about why it's
// dead): a TIMEOUT means the Mac is unreachable; /healthz 204 (unauthenticated)
// means the server is up; a 401 HERE means the token is bad; a 200 confirms the
// token AND tells the client what this server can do (allow_dispatch gates the
// chat composer + dispatch buttons client-side). `now` lets the client detect
// clock skew when rendering snapshot ages.
func (s *webServer) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{
		"ok":             true,
		"app":            "commandem",
		"version":        resolveVersion(),
		"allow_dispatch": s.cfg.AllowDispatch,
		"now":            time.Now().UTC().Format(time.RFC3339),
	})
}

// --- POST /api/pair: exchange a one-time pairing code for a device token ---

func (s *webServer) handlePair(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Code string `json:"code"`
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || strings.TrimSpace(req.Code) == "" {
		http.Error(w, `{"error":"invalid pairing request"}`, http.StatusBadRequest)
		return
	}
	suggested, ok := consumePairing(strings.TrimSpace(req.Code))
	if !ok {
		// Deliberately generic: no signal whether a pairing is armed at all.
		http.Error(w, `{"error":"pairing failed"}`, http.StatusForbidden)
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = suggested
	}
	token, finalName, err := mintDeviceToken(name)
	if err != nil {
		http.Error(w, fmt.Sprintf(`{"error":%q}`, err.Error()), http.StatusInternalServerError)
		return
	}
	writeJSON(w, map[string]any{
		"token": token, "name": finalName,
		"allow_dispatch": s.cfg.AllowDispatch,
	})
}
