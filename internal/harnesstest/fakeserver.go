// Package harnesstest is the black-box instrument behind `commandem model
// --stress`: a scripted OpenAI-compatible server, a driver that runs the real
// binary against it, and pure checkers over the resulting trace.
//
// Import rule (enforced by TestImportRule): this package imports neither
// internal/agents nor internal/localchat. A checker that shared the product's
// decoder would let a parser bug acquit itself.
package harnesstest

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Request is one recorded POST /v1/chat/completions body.
type Request struct {
	N      int // 1-based request number across the whole scenario
	Body   []byte
	Parsed map[string]any
	Model  string
}

// Reply scripts one response. SSE holds JSON payloads, each sent as a
// `data: <payload>` line; [DONE] follows unless NoDone. Raw, when set, replaces
// the whole body byte for byte.
type Reply struct {
	Status int    // 0 means 200
	Body   string // body for a non-200 status
	SSE    []string
	Raw    string
	NoDone bool
	// Stall keeps the connection open and silent for this long after the SSE
	// lines (or until the client goes away).
	Stall time.Duration
	// Drop closes the connection without a clean end after the SSE lines.
	Drop bool
}

// Script answers requests. It is called with each request in arrival order.
type Script func(Request) Reply

// Server is the loopback stub. Everything it sends is also recorded, so a
// checker can parse the wire independently of the product.
type Server struct {
	URL string // base URL including /v1

	ln     net.Listener
	srv    *http.Server
	mu     sync.Mutex
	reqs   []Request
	sent   [][]byte // exact bytes sent per request
	script Script
	models []string
	done   chan struct{}
}

// NewServer starts the stub on a loopback port.
func NewServer(script Script, models ...string) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{ln: ln, script: script, models: models, done: make(chan struct{})}
	s.URL = "http://" + ln.Addr().String() + "/v1"
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/models", s.handleModels)
	mux.HandleFunc("/v1/chat/completions", s.handleChat)
	s.srv = &http.Server{Handler: mux}
	go func() { _ = s.srv.Serve(ln) }()
	return s, nil
}

// Close stops the server and releases any stalled handler.
func (s *Server) Close() {
	select {
	case <-s.done:
	default:
		close(s.done)
	}
	_ = s.srv.Close()
}

// Requests returns a copy of the recorded requests.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request(nil), s.reqs...)
}

// Sent returns the exact response bytes sent for each request.
func (s *Server) Sent() [][]byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([][]byte(nil), s.sent...)
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	data := []map[string]any{}
	for _, m := range s.models {
		data = append(data, map[string]any{"id": m, "object": "model"})
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": data})
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	req := Request{Body: body}
	_ = json.Unmarshal(body, &req.Parsed)
	if m, ok := req.Parsed["model"].(string); ok {
		req.Model = m
	}
	s.mu.Lock()
	req.N = len(s.reqs) + 1
	s.reqs = append(s.reqs, req)
	s.sent = append(s.sent, nil)
	idx := len(s.sent) - 1
	s.mu.Unlock()

	reply := s.script(req)
	var sent strings.Builder
	record := func() {
		s.mu.Lock()
		s.sent[idx] = []byte(sent.String())
		s.mu.Unlock()
	}
	defer record()

	if reply.Status != 0 && reply.Status != http.StatusOK {
		w.WriteHeader(reply.Status)
		_, _ = io.WriteString(w, reply.Body)
		sent.WriteString(reply.Body)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.WriteHeader(http.StatusOK)
	fl, _ := w.(http.Flusher)
	write := func(p string) {
		sent.WriteString(p)
		_, _ = io.WriteString(w, p)
		if fl != nil {
			fl.Flush()
		}
	}
	if reply.Raw != "" {
		write(reply.Raw)
	} else {
		for _, p := range reply.SSE {
			write("data: " + p + "\n\n")
		}
	}
	if reply.Drop {
		if hj, ok := w.(http.Hijacker); ok {
			if c, _, err := hj.Hijack(); err == nil {
				_ = c.Close()
			}
		}
		return
	}
	if reply.Stall > 0 {
		select {
		case <-time.After(reply.Stall):
		case <-r.Context().Done():
		case <-s.done:
		}
		return
	}
	if !reply.NoDone && reply.Raw == "" {
		write("data: [DONE]\n\n")
	}
}

// ---- SSE builders -------------------------------------------------------

func chunk(delta map[string]any, finish any) string {
	b, _ := json.Marshal(map[string]any{"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}}})
	return string(b)
}

// Content is a plain text delta.
func Content(s string) string { return chunk(map[string]any{"content": s}, nil) }

// Reasoning is a `delta.reasoning` text delta (Ollama shape).
func Reasoning(s string) string { return chunk(map[string]any{"reasoning": s}, nil) }

// ReasoningContent is a `delta.reasoning_content` text delta (vLLM shape).
func ReasoningContent(s string) string { return chunk(map[string]any{"reasoning_content": s}, nil) }

// CallPart is one tool-call fragment at an index. Empty ID/Name/Args are
// omitted from the chunk, so a call can be split across several parts.
type CallPart struct {
	Index int
	ID    string
	Name  string
	Args  string
}

// ToolCall renders a tool-call chunk with string arguments.
func ToolCall(p CallPart) string {
	fn := map[string]any{}
	if p.Name != "" {
		fn["name"] = p.Name
	}
	if p.Args != "" {
		fn["arguments"] = p.Args
	}
	tc := map[string]any{"index": p.Index, "function": fn}
	if p.ID != "" {
		tc["id"] = p.ID
		tc["type"] = "function"
	}
	return chunk(map[string]any{"tool_calls": []any{tc}}, nil)
}

// ToolCallObject renders a chunk whose function.arguments is a JSON object, not
// a string (the drift shape some servers emit).
func ToolCallObject(index int, id, name, objectJSON string) string {
	return fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":%q,"type":"function","function":{"name":%q,"arguments":%s}}]},"finish_reason":null}]}`, index, id, name, objectJSON)
}

// ContentParts renders a chunk whose content is an array of parts.
func ContentParts(text string) string {
	b, _ := json.Marshal(text)
	return fmt.Sprintf(`{"choices":[{"index":0,"delta":{"content":[{"type":"text","text":%s}]},"finish_reason":null}]}`, b)
}

// Usage renders a usage-only chunk.
func Usage(prompt, completion int) string {
	return fmt.Sprintf(`{"choices":[],"usage":{"prompt_tokens":%d,"completion_tokens":%d}}`, prompt, completion)
}

// Say answers with plain text.
func Say(text string) Reply { return Reply{SSE: []string{Content(text)}} }

// Call is a complete, well-formed call.
type Call struct{ ID, Name, Args string }

// Calls answers with one message of complete tool calls, indexes 0..n-1.
func Calls(cs ...Call) Reply {
	var sse []string
	for i, c := range cs {
		sse = append(sse, ToolCall(CallPart{Index: i, ID: c.ID, Name: c.Name, Args: c.Args}))
	}
	return Reply{SSE: sse}
}

// Seq plays replies in order; once exhausted it keeps returning the last one.
func Seq(replies ...Reply) Script {
	return func(r Request) Reply {
		i := r.N - 1
		if i >= len(replies) {
			i = len(replies) - 1
		}
		return replies[i]
	}
}

// Forever answers every request with the same reply.
func Forever(r Reply) Script { return func(Request) Reply { return r } }
