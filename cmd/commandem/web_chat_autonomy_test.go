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
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestWebChatFullAutonomyRequiresDesktopAuthority(t *testing.T) {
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
	if desktopPolicy != "untrusted workspace-write" { // Full keeps the sandbox without the explicit lift (owner 2026-12-05)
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
	if w.Code != http.StatusForbidden {
		t.Fatalf("remote chat = %d: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(argv); !os.IsNotExist(err) {
		t.Fatalf("refused request launched the provider: %v", err)
	}
	w = webReq(t, s, http.MethodPost, "/api/chat", "test-web-token",
		`{"project":"xp-tier","agent":"codex","mode":"default","message":"hello"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("ordinary remote chat = %d: %s", w.Code, w.Body.String())
	}
	audit, err := os.ReadFile(support.Path("policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, line := range strings.Split(string(audit), "\n") {
		var row map[string]any
		if json.Unmarshal([]byte(line), &row) == nil && row["event"] == "remote_chat_posture" {
			found = row["device"] == "static-token" && row["mode"] == "default" && row["tier"] == "standard"
		}
	}
	if !found {
		t.Fatal("missing remote posture audit for the accepted turn")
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

func TestWebChatRejectsUnwatchedModeBeforeProviderStarts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	repo := t.TempDir()
	if _, err := registry.Register(registry.ProjectConfig{Name: "xp-no-start", WorkingDir: repo}); err != nil {
		t.Fatal(err)
	}
	bin, marker := filepath.Join(repo, "fake-codex"), filepath.Join(repo, "provider-started")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf started > \"$XP_START_MARKER\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CODEX_BIN", bin)
	t.Setenv("XP_START_MARKER", marker)
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodPost, "/api/chat", "test-web-token",
		`{"project":"xp-no-start","agent":"codex","message":"fixture","mode":"bypassPermissions"}`)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", w.Code)
	}
	if !strings.Contains(w.Body.String(), "bypassPermissions") {
		t.Errorf("refusal did not name the mode: %s", w.Body.String())
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("provider must not run, stat = %v", err)
	}
}

func TestRemoteChatPostureValidation(t *testing.T) {
	for _, tc := range []struct {
		agent, mode string
		want        int
	}{
		{"codex", "bypassPermissions", http.StatusBadRequest},
		{"codex", "dontAsk", http.StatusBadRequest},
		{"codex", "auto", http.StatusBadRequest},
		{"gemini", "plan", http.StatusBadRequest},
		{"codex", "", 0},
		{"gemini", "default", 0},
		{"api:custom", "", 0},
		{"acp:custom", "default", 0},
		{"api:custom", "acceptEdits", http.StatusBadRequest},
		{"acp:custom", "bypassPermissions", http.StatusBadRequest},
		{"unknown-provider", "default", http.StatusBadRequest},
	} {
		t.Run(tc.agent+"/"+tc.mode, func(t *testing.T) {
			_, status := remoteChatAutonomy(contract.ChatTurnRequest{Mode: tc.mode}, tc.agent)
			if status != tc.want {
				t.Fatalf("status = %d, want %d", status, tc.want)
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
