package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestReadTranscriptMessages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "s.jsonl")
	// user (string content) + assistant (array content) + a system line (skipped)
	// + a torn line (skipped).
	lines := `{"type":"system","message":{"role":"system","content":"init"}}
{"type":"user","timestamp":"2026-07-08T10:00:00Z","message":{"role":"user","content":"hello there"}}
{"type":"assistant","timestamp":"2026-07-08T10:00:05Z","message":{"role":"assistant","content":[{"type":"text","text":"hi"},{"type":"tool_use","name":"bash"},{"type":"text","text":"back"}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"x"}]}}
{not json
`
	if err := os.WriteFile(path, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	msgs, err := readTranscriptMessages(path)
	if err != nil {
		t.Fatal(err)
	}
	// system skipped; the tool_result-only user turn is empty -> skipped;
	// torn line skipped. Left: 1 user + 1 assistant.
	if len(msgs) != 2 {
		t.Fatalf("got %d messages, want 2: %+v", len(msgs), msgs)
	}
	if msgs[0].Role != "user" || msgs[0].Text != "hello there" {
		t.Errorf("user msg = %+v", msgs[0])
	}
	// assistant text blocks concatenated, tool_use dropped.
	if msgs[1].Role != "assistant" || msgs[1].Text != "hi\nback" {
		t.Errorf("assistant msg = %+v", msgs[1])
	}
	if msgs[1].TS.IsZero() {
		t.Errorf("timestamp not parsed: %+v", msgs[1])
	}
}

func TestWebChatGatedByDispatch(t *testing.T) {
	// With AllowDispatch off, /api/chat must refuse (it spends quota).
	s := newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false })
	w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"x","message":"hi"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("chat without dispatch = %d, want 403", w.Code)
	}
}

func TestWebChatValidatesMessage(t *testing.T) {
	// Dispatch on, but an empty message is a 400 before any claude spawn.
	s := newTestWebServer(t)
	w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"x","message":"  "}`)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty message = %d, want 400", w.Code)
	}
}

func TestWebSessionsUnknownProject(t *testing.T) {
	s := newTestWebServer(t)
	w := webReq(t, s, "GET", "/api/sessions?project=definitely-not-a-project", "test-web-token", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("unknown project = %d, want 404", w.Code)
	}
}
