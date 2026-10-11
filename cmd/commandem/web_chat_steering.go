package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
)

const webCorrectionBytes = 256 * 1024

// HTTP submission is not provider acceptance. The original stream carries
// identified provider dispositions; a lost HTTP response is never auto-retried.
type webChatControl struct {
	mu       sync.Mutex
	server   *webServer
	owner    [32]byte
	provider string
	pw       *io.PipeWriter
	inputs   chan []byte
	ctx      context.Context
	closed   bool
	enabled  bool
	pending  int
	ids      map[string][32]byte
	resolved map[string]bool
	bytes    int
}

var mobileChatControls = struct {
	sync.Mutex
	entries map[string]*webChatControl
}{entries: map[string]*webChatControl{}}

func newWebChatControl(ctx context.Context, s *webServer, token, provider string, pw *io.PipeWriter, initial ...[]byte) *webChatControl {
	c := &webChatControl{server: s, owner: sha256.Sum256([]byte(token)), provider: provider, pw: pw, inputs: make(chan []byte, 64), ctx: ctx, pending: 1, ids: map[string][32]byte{}, resolved: map[string]bool{}}
	// Queue the original input before exposing this channel. An early correction
	// must not win a race against the initial pipe-writer goroutine.
	if len(initial) > 0 {
		c.inputs <- initial[0]
	}
	go func() {
		for {
			select {
			case line := <-c.inputs:
				if _, err := pw.Write(line); err != nil {
					return
				}
			case <-ctx.Done():
				return
			}
		}
	}()
	return c
}

func (c *webChatControl) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	_ = c.pw.Close()
}

// Called by the serialized output writer before forwarding a complete event.
func (c *webChatControl) observe(e map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	kind, _ := e["event"].(string)
	id, _ := e["user_message_id"].(string)
	if kind == "hello" {
		caps, _ := e["capabilities"].([]any)
		if c.provider == "claude" || (c.provider == "codex" && slices.Contains(caps, any("steer"))) {
			c.enabled = true
			e["capabilities"] = append(caps, "mobile_steer")
		}
	}
	switch kind {
	case "accepted_mid_turn", "steer_failed":
		// Claude's legacy accepted_mid_turn is proxy admission, not a successful
		// stdin write, and still owns a future result. Only Codex consumes it here.
		if kind == "steer_failed" || c.provider == "codex" {
			if _, ok := c.ids[id]; ok && !c.resolved[id] {
				c.resolved[id] = true
				c.pending--
			}
		}
	case "inputs_merged":
		if c.provider == "claude" {
			if n, ok := e["pending"].(float64); ok {
				c.pending -= int(n)
			}
		}
	case "result":
		c.pending--
	case "error":
		c.pending = 0
	}
	if c.pending <= 0 {
		c.closed = true
		_ = c.pw.Close()
	}
}

type webChatControlWriter struct {
	mu sync.Mutex
	w  io.Writer
	c  *webChatControl
}

func (w *webChatControlWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	// Proxy emitters write one complete NDJSON event per Write. Unknown output
	// is forwarded, never interpreted as a terminal by substring matching.
	var e map[string]any
	if json.Unmarshal(bytes.TrimSpace(p), &e) == nil {
		w.c.observe(e)
		encoded, err := json.Marshal(e)
		if err != nil {
			return 0, err
		}
		if _, err = w.w.Write(append(encoded, '\n')); err != nil {
			return 0, err
		}
		return len(p), nil
	}
	return w.w.Write(p)
}

func (s *webServer) handleChatSteer(w http.ResponseWriter, r *http.Request) {
	if !s.cfg.AllowDispatch {
		http.Error(w, `{"error":"chat is disabled"}`, http.StatusForbidden)
		return
	}
	var req struct {
		Key  string `json:"key"`
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, webCorrectionBytes+4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&req) != nil || dec.Decode(&struct{}{}) != io.EOF || strings.TrimSpace(req.Key) == "" || len(req.Key) > 128 || !validWebCorrectionID(req.ID) || strings.TrimSpace(req.Text) == "" || len(req.Text) > webCorrectionBytes || strings.HasPrefix(strings.TrimSpace(req.Text), "/") {
		http.Error(w, `{"error":"expected a bounded plain-text correction with key and id"}`, http.StatusBadRequest)
		return
	}
	mobileChatControls.Lock()
	c := mobileChatControls.entries[req.Key]
	mobileChatControls.Unlock()
	if c == nil || c.server != s || c.owner != sha256.Sum256([]byte(bearerToken(r))) {
		http.Error(w, `{"error":"no active correction channel"}`, http.StatusNotFound)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.ctx.Err() != nil || !c.enabled {
		http.Error(w, `{"error":"the turn is not accepting corrections"}`, http.StatusConflict)
		return
	}
	digest := sha256.Sum256([]byte(req.Text))
	if old, ok := c.ids[req.ID]; ok {
		if old != digest {
			http.Error(w, `{"error":"correction id already used for different text"}`, http.StatusConflict)
			return
		}
	} else {
		line, _ := json.Marshal(map[string]string{"type": "steer", "id": req.ID, "text": req.Text})
		if len(c.ids) >= 64 || c.bytes+len(line)+1 > 16*1024*1024 {
			http.Error(w, `{"error":"correction limit reached"}`, http.StatusTooManyRequests)
			return
		}
		select {
		case c.inputs <- append(line, '\n'):
			c.ids[req.ID] = digest
			c.pending++
			c.bytes += len(line) + 1
		default:
			http.Error(w, `{"error":"correction channel is full"}`, http.StatusTooManyRequests)
			return
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "submitted", "id": req.ID})
}

func validWebCorrectionID(id string) bool {
	if len(id) == 0 || len(id) > 128 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
