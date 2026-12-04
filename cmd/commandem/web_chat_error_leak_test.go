package main

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/errleak"
	"github.com/CommandemAI/commandem/internal/registry"
)

// The phone's chat stream is NDJSON relayed from the agent. An agent failure
// (a crash with a stderr message, an error result) must reach the phone as a
// fixed message: the raw text can name file paths, tokens or Go error strings.
func TestWebChatTurnErrorsNeverLeakAgentDetail(t *testing.T) {
	for name, script := range map[string]string{
		"crash with stderr path": "#!/bin/sh\ncat >/dev/null &\necho 'claude: open /Users/someone/.claude/secret-token.json: permission denied goroutine 7 [running] Bearer abcdefgh12345678' >&2\nexit 1\n",
		"error result":           "#!/bin/sh\ncat >/dev/null &\necho '{\"type\":\"result\",\"subtype\":\"error_during_execution\",\"is_error\":true,\"result\":\"read /Users/someone/.claude/secret-token.json: no such file or directory\",\"session_id\":\"s\"}'\nexit 1\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			repo := filepath.Join(home, "acme")
			if err := os.MkdirAll(repo, 0o755); err != nil {
				t.Fatal(err)
			}
			if _, err := registry.Register(registry.ProjectConfig{Name: "acme", WorkingDir: repo}); err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(t.TempDir(), "claude")
			if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			s := newTestWebServer(t)
			w := webReq(t, s, "POST", "/api/chat", "test-web-token", `{"project":"acme","message":"hi","idempotency_key":"leak-`+name[:3]+`"}`)
			if w.Code != http.StatusOK {
				t.Fatalf("turn = %d: %s", w.Code, w.Body.String())
			}
			if f := errleak.Check(w.Body.String(), home, "secret-token.json"); len(f) != 0 {
				t.Fatalf("chat stream leaks %v:\n%s", f, w.Body.String())
			}
		})
	}
}
