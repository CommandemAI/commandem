package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/testleak"
)

// slowClaudeScript emits a complete turn (init -> delta -> assistant -> result)
// but spreads it out past a short WriteTimeout, so a test can prove whether the
// server truncates a long-running streamed turn. Mirrors fakeClaudeScript's
// wire shape; the only difference is the artificial pacing.
const slowClaudeScript = `#!/bin/sh
IFS= read -r turn || true
case "$turn" in
  *'"type":"user"'*) ;;
  *) printf '%s\n' 'expected structured user-turn envelope' >&2; exit 9 ;;
esac
printf '%s\n' '{"type":"system","subtype":"init","session_id":"slow-e2e-session","model":"claude-fake","slash_commands":["help"]}'
sleep 0.35
printf '%s\n' '{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"Hello"}}}'
sleep 0.35
printf '%s\n' '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"Hello from the slow fake claude."}]}}'
printf '%s\n' '{"type":"result","subtype":"success","total_cost_usd":0,"is_error":false,"result":"Hello from the slow fake claude.","stop_reason":"end_turn","session_id":"slow-e2e-session","usage":{"input_tokens":5,"output_tokens":7}}'
`

func writeSlowFakeClaude(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "claude-slow")
	if err := os.WriteFile(path, []byte(slowClaudeScript), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestWebChatSurvivesServerWriteTimeout reproduces the production topology
// (buildWebServer's *http.Server, not the bare httptest.NewServer(handler)
// every other /api/chat test uses) with a SHORT WriteTimeout standing in for
// the real 150s ceiling, and a turn whose total duration exceeds it -- an
// ordinary agent turn with a couple of tool calls, or any turn where the
// mobile-only approve=true interactive-approval wait takes a moment, both
// routinely exceed 150s in the field. Before the fix, net/http's
// WriteTimeout is an ABSOLUTE deadline from when the request's headers were
// read (confirmed against the stdlib directly, not just read off the doc
// comment), so it fires mid-stream regardless of how recently the handler
// wrote: the connection is cut and the client never sees the "result" event
// that would let it render a reply. GET-only endpoints (session reads) never
// hit this because they finish in milliseconds, which is exactly why a
// paired phone can VIEW a transcript but not successfully SEND into it. The
// desktop menubar proxy is unaffected because it talks to claude over a
// direct process pipe, never through this HTTP server.
func TestWebChatSurvivesServerWriteTimeout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "acme-slow")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "acme-slow", WorkingDir: repo}); err != nil {
		t.Fatalf("register: %v", err)
	}
	slow := writeSlowFakeClaude(t)
	testleak.WaitForGroupExit(t, slow) // children may still write under HOME when the body returns
	t.Setenv("COMMANDEM_CLAUDE_BIN", slow)

	srv := newWebServer(webConfig{
		Token: "test-web-token", BinPath: "/usr/bin/true",
		Interval: 5 * time.Second, Rate: 600, AllowDispatch: true,
	})

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	// Stand-in for buildWebServer's 150s production WriteTimeout, shortened so
	// the test runs fast: the total slowClaudeScript turn (~700ms) comfortably
	// exceeds this 250ms ceiling the same way a real multi-tool-call or
	// human-approval turn comfortably exceeds 150s.
	httpSrv := &http.Server{Handler: srv, WriteTimeout: 250 * time.Millisecond}
	go func() { _ = httpSrv.Serve(ln) }()
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = httpSrv.Shutdown(ctx)
	}()

	url := "http://" + ln.Addr().String() + "/api/chat"
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url,
		strings.NewReader(`{"project":"acme-slow","message":"hi","idempotency_key":"slow-turn-1"}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer test-web-token")
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request did not complete: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if !strings.Contains(string(body), `"event":"result"`) {
		t.Fatalf("a turn that runs past the server's WriteTimeout must still "+
			"deliver its result event (the fix clears the per-connection write "+
			"deadline for the streaming chat handler); got body:\n%s", body)
	}
}
