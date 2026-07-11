package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestWebHealth(t *testing.T) {
	s := newTestWebServer(t)
	// authenticated: 200 with capabilities
	w := webReq(t, s, "GET", "/api/health", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("health = %d", w.Code)
	}
	if body := w.Body.String(); !strings.Contains(body, `"allow_dispatch":true`) || !strings.Contains(body, `"app":"commandem"`) {
		t.Errorf("health body missing capabilities: %s", body)
	}
	// bad token: 401 (the client's "token broken" state)
	w = webReq(t, s, "GET", "/api/health", "wrong", "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("health bad token = %d, want 401", w.Code)
	}
}

// The full pairing loop: arm a code -> exchange it at /api/pair -> the minted
// device token authenticates -> revocation kills it. Also: single-use codes,
// wrong-code burn, and 3-strike voiding.
func TestPairingLoop(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)

	// nothing armed -> generic 403
	w := webReq(t, s, "POST", "/api/pair", "", `{"code":"123456789"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("unarmed pair = %d, want 403", w.Code)
	}

	code, err := armPairing("iPhone", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// wrong code burns an attempt but pairing survives
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"000000000"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("wrong code = %d, want 403", w.Code)
	}
	// right code mints a token
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("pair = %d body=%s", w.Code, w.Body.String())
	}
	var resp struct {
		Token string `json:"token"`
		Name  string `json:"name"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Name != "iPhone" || len(resp.Token) != 64 {
		t.Fatalf("minted = %+v", resp)
	}
	// the code is single-use
	w = webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code reuse = %d, want 403", w.Code)
	}
	// the device token authenticates against the API
	w = webReq(t, s, "GET", "/api/health", resp.Token, "")
	if w.Code != http.StatusOK {
		t.Fatalf("device-token health = %d, want 200", w.Code)
	}
	// devices.json stores only the hash, never the token
	raw, _ := os.ReadFile(devicesPath())
	if strings.Contains(string(raw), resp.Token) {
		t.Fatal("plaintext token persisted in devices.json")
	}
	// revoke -> next request 401 (mtime cache invalidates)
	if code := pairRevoke("iPhone"); code != 0 {
		t.Fatalf("revoke exit = %d", code)
	}
	w = webReq(t, s, "GET", "/api/health", resp.Token, "")
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token = %d, want 401", w.Code)
	}
}

func TestPairingThreeStrikesVoids(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	s := newTestWebServer(t)
	code, err := armPairing("x", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		webReq(t, s, "POST", "/api/pair", "", `{"code":"999999999"}`)
	}
	// the real code is now void
	w := webReq(t, s, "POST", "/api/pair", "", `{"code":"`+code+`"}`)
	if w.Code != http.StatusForbidden {
		t.Fatalf("code after 3 failures = %d, want 403", w.Code)
	}
}
