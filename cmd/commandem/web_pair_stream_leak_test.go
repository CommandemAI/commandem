package main

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/errleak"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Pairing is the one unauthenticated door. Hostile input, a store that cannot
// be written, and an oversized body must each answer with a fixed message.
func TestWebPairingEndpointsNeverLeakInternalDetail(t *testing.T) {
	root := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "CFFIXED_USER_HOME"} {
		t.Setenv(key, root)
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	s := newTestWebServer(t)
	check := func(what string, w interface{ String() string }, status int) {
		t.Helper()
		if f := errleak.Check(w.String(), root); len(f) != 0 {
			t.Errorf("%s (status %d) leaks %v: %s", what, status, f, w.String())
		}
	}
	for _, body := range []string{
		`{"code":"123456","name":"../../etc/passwd"}`,
		`{"code":"123456","name":"` + strings.Repeat("n", 5000) + `"}`,
		"{\"code\":\"\xff\xfe\",\"name\":\"x\"}",
		`{"code":123}`, `[]`, `{`, strings.Repeat("x", 40000),
	} {
		for _, route := range []string{"/api/pair", "/api/pair/preflight"} {
			w := webReq(t, s, http.MethodPost, route, "", body)
			check("POST "+route, w.Body, w.Code)
		}
	}
	// Armed pairing, but the device roster cannot be written: minting fails.
	code, err := armPairing("phone", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(devicesPath())
	if err := os.MkdirAll(filepath.Join(devicesPath(), "blocker"), 0o700); err != nil {
		t.Fatal(err)
	}
	w := webReq(t, s, http.MethodPost, "/api/pair", "", `{"code":"`+code+`","name":"phone"}`)
	check("POST /api/pair with an unwritable roster", w.Body, w.Code)
}

// A chat turn on the local engine streams NDJSON from `local-turn`. When that
// engine reports a failure, the event that reaches the phone must be clean,
// the same as for the cloud agents.
func TestWebLocalChatErrorEventNeverLeaks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "acme")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	fake := filepath.Join(t.TempDir(), "local-turn")
	script := "#!/bin/sh\necho '{\"event\":\"error\",\"message\":\"local model: dial tcp 127.0.0.1:1: connect: connection refused; open /Users/someone/.commandem/models.json: no such file or directory\"}'\n"
	if err := os.WriteFile(fake, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SELF_BIN", fake)
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodPost, "/api/chat", "test-web-token",
		`{"project":"acme","agent":"local","message":"hi","idempotency_key":"local-err-1"}`)
	if f := errleak.Check(w.Body.String(), home); len(f) != 0 {
		t.Fatalf("local chat stream leaks %v:\n%s", f, w.Body.String())
	}
}
