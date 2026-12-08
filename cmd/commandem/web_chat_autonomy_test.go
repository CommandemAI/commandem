package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestWebChatFullAutonomyUsesWatchedTransport(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	repo := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "xp-tier", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	bin, argv := filepath.Join(home, "codex-fake"), filepath.Join(home, "argv")
	if err := os.WriteFile(bin, []byte(`#!/bin/sh
printf '%s\n' "$@" > "$XP_FIXTURE_ARGV"
if [ "$1" = app-server ]; then
  XP_FIXTURE_CHILD=1 exec "$XP_FIXTURE_TEST_BIN" -test.run '^TestXPWatchedCodexFixture$'
fi
printf '%s\n' '{"type":"thread.started","thread_id":"xp-codex-thread"}' '{"type":"turn.completed","usage":{}}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	t.Setenv("XP_FIXTURE_ARGV", argv)
	t.Setenv("XP_FIXTURE_POLICY", filepath.Join(home, "policy-trace"))
	t.Setenv("XP_FIXTURE_TEST_BIN", os.Args[0])
	if err := os.WriteFile(support.Path("settings.toml"), []byte("autonomy = \"full\"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	readArgv := func() string {
		t.Helper()
		data, err := os.ReadFile(argv)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(argv); err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	agent, ok := agents.LookupTurnAgent("codex")
	if !ok {
		t.Fatal("Codex unavailable")
	}
	desktop := agents.ChatOpts{
		Project: "xp-tier", WorkingDir: repo, Mode: "bypassPermissions",
		Autonomy: agents.AutonomyFull, InteractiveApproval: true,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := agents.ChatViaAgent(ctx, agent, desktop, strings.NewReader("{\"text\":\"hello\"}\n"), io.Discard); err != nil {
		t.Fatal(err)
	}
	desktopArgv := readArgv()
	if !strings.HasPrefix(desktopArgv, "app-server\n") {
		t.Fatalf("desktop control missed watched transport:\n%s", desktopArgv)
	}
	readPolicy := func() string {
		t.Helper()
		path := filepath.Join(home, "policy-trace")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	desktopPolicy := readPolicy()
	if desktopPolicy != "untrusted danger-full-access" {
		t.Fatalf("desktop watched policy = %q", desktopPolicy)
	}
	s := newTestWebServer(t)
	remoteCtx, cancelRemote := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancelRemote()
	req := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(
		`{"project":"xp-tier","agent":"codex","mode":"bypassPermissions","autonomy":"full","approve":true,"message":"hello","idempotency_key":"xp-full"}`)).WithContext(remoteCtx)
	req.Header.Set("Authorization", "Bearer test-web-token")
	req.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("remote chat = %d: %s", w.Code, w.Body.String())
	}
	if remoteArgv := readArgv(); !strings.HasPrefix(remoteArgv, "app-server\n") {
		t.Fatalf("remote argv differs from desktop watched transport:\n%s", remoteArgv)
	}
	if remotePolicy := readPolicy(); remotePolicy != desktopPolicy {
		t.Fatalf("remote watched policy = %q, want %q", remotePolicy, desktopPolicy)
	}
	if !strings.Contains(w.Body.String(), `"event":"result"`) {
		t.Fatalf("remote turn did not complete: %s", w.Body.String())
	}
}

func TestWebChatAutonomyRequiresOwnerOptInAndApproval(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	s := newTestWebServer(t)
	for _, tc := range []struct {
		name string
		body string
		want int
	}{
		{"no approval channel", `{"agent":"codex","message":"hi","mode":"bypassPermissions","autonomy":"full"}`, http.StatusBadRequest},
		{"no owner preference", `{"agent":"codex","message":"hi","mode":"bypassPermissions","autonomy":"full","approve":true,"idempotency_key":"new-tier"}`, http.StatusForbidden},
		{"unknown tier", `{"agent":"codex","message":"hi","mode":"bypassPermissions","autonomy":"unknown"}`, http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := webReq(t, s, http.MethodPost, "/api/chat", "test-web-token", tc.body)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}

// TestXPWatchedCodexFixture supplies the paid provider's stdio boundary.
func TestXPWatchedCodexFixture(t *testing.T) {
	if os.Getenv("XP_FIXTURE_CHILD") != "1" {
		return
	}
	dec, enc := json.NewDecoder(os.Stdin), json.NewEncoder(os.Stdout)
	for {
		var call struct {
			ID     json.RawMessage
			Method string
			Params struct {
				ApprovalPolicy string
				Sandbox        string
			}
		}
		if err := dec.Decode(&call); err != nil {
			os.Exit(0)
		}
		reply := func(result any) {
			if err := enc.Encode(map[string]any{"id": call.ID, "result": result}); err != nil {
				os.Exit(2)
			}
		}
		switch call.Method {
		case "initialize":
			reply(map[string]string{"userAgent": "xp-fixture"})
		case "thread/start":
			if err := os.WriteFile(os.Getenv("XP_FIXTURE_POLICY"), []byte(call.Params.ApprovalPolicy+" "+call.Params.Sandbox), 0600); err != nil {
				os.Exit(3)
			}
			reply(map[string]any{"thread": map[string]string{"id": "xp-codex-thread"}})
		case "turn/start":
			reply(map[string]any{"turn": map[string]string{"id": "xp-turn"}})
			if err := enc.Encode(map[string]any{
				"method": "turn/completed",
				"params": map[string]any{"threadId": "xp-codex-thread", "turn": map[string]string{"id": "xp-turn", "status": "completed"}},
			}); err != nil {
				os.Exit(4)
			}
		}
	}
}
