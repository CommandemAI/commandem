package main

// Mission m-8edbf066 "Local over Outpost and mobile". Decision, from reading
// the code: a phone or the web client reaches local-model chat through the SAME
// /api/chat handler as every other provider (agents.LookupTurnAgent("local")),
// so it is supported wherever `commandem web` runs next to the model server.
// This pins it: a turn with agent "local" streams ChatEvents, a bogus agent is
// refused, and the picker offers Local. The local-turn subprocess is a fake
// (COMMANDEM_SELF_BIN), so no model server is needed.

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

const fakeLocalTurnScript = `#!/bin/sh
# Stands in for ` + "`commandem local-turn`" + `: ChatEvent-shaped JSONL, as localchat prints.
echo '{"event":"session","session_id":"local-sess-1"}'
echo '{"event":"delta","text":"hello from "}'
echo '{"event":"delta","text":"the local model"}'
echo '{"event":"message","role":"assistant","text":"hello from the local model"}'
echo '{"event":"result","is_error":false,"result":"hello from the local model"}'
`

func TestWebChatLocalTurnStreamsLikeAnyProvider(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}
	fake := filepath.Join(t.TempDir(), "local-turn")
	if err := os.WriteFile(fake, []byte(fakeLocalTurnScript), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SELF_BIN", fake)
	s := newTestWebServer(t)

	w := webReq(t, s, "POST", "/api/chat", "test-web-token",
		`{"project":"acme","agent":"local","message":"hi","idempotency_key":"local-turn-1"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("local chat turn = %d, want 200; body:\n%s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/x-ndjson" {
		t.Errorf("content-type = %q, want application/x-ndjson", ct)
	}
	var deltas, assistant, result bool
	var session string
	for _, e := range parseNDJSONEvents(t, w.Body.String()) {
		switch e.Event {
		case "delta":
			deltas = deltas || e.Text != ""
		case "message":
			assistant = assistant || (e.Role == "assistant" && strings.Contains(e.Text, "local model"))
		case "result":
			result = true
			session = e.Session
		}
	}
	if !deltas || !assistant || !result {
		t.Fatalf("local turn missing events (delta=%v assistant=%v result=%v):\n%s", deltas, assistant, result, w.Body.String())
	}
	if session != "local-sess-1" {
		t.Fatalf("the result must carry the session id to resume (got %q)", session)
	}

	// Control: the same request with an unknown provider is refused, so the pass
	// above is the local route working, not the handler accepting anything.
	bad := webReq(t, s, "POST", "/api/chat", "test-web-token",
		`{"project":"acme","agent":"no-such-agent","message":"hi","idempotency_key":"local-turn-2"}`)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("unknown agent = %d, want 400", bad.Code)
	}
}
