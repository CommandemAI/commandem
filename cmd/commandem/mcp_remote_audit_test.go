package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/project"
)

func TestRemoteMCPTokenWithOnlyInvalidToolsFailsClosed(t *testing.T) {
	f := newRemoteFixture(t)
	st, _ := loadRemoteMCPTokens()
	for i := range st.Tokens {
		if st.Tokens[i].Name == "alpha-agent" {
			st.Tokens[i].Tools = []string{"commandem_open", "bogus", "plugin_x"}
		}
	}
	if err := saveRemoteMCPTokens(st); err != nil {
		t.Fatal(err)
	}
	rec := f.do("POST", f.alpha, toolCall("commandem_status", `{}`), nil)
	if rec.Code != 401 {
		t.Fatalf("a token whose tools are all invalid must be refused, got %d", rec.Code)
	}
}

func TestRemoteMCPUnauthenticatedFloodCannotExhaustATokenBudget(t *testing.T) {
	f := newRemoteFixture(t)
	body := toolCall("commandem_status", `{}`)
	// Behind a tunnel every client shares one source address. A flood with no
	// valid token must not lock out the real client.
	limited := 0
	for i := 0; i < 400; i++ {
		if rec := f.do("POST", "cmdmcp_guess", body, nil); rec.Code == 429 {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("unauthenticated failures are not rate limited at all")
	}
	if rec := f.do("POST", f.alpha, body, nil); rec.Code != 200 {
		t.Fatalf("valid token locked out by an unauthenticated flood: %d", rec.Code)
	}
}

func TestRemoteMCPAuthenticatedTrafficIsLimitedPerToken(t *testing.T) {
	f := newRemoteFixture(t)
	body := `{"jsonrpc":"2.0","id":1,"method":"ping"}`
	got429 := false
	for i := 0; i < remoteMCPRatePerMin+20; i++ {
		if rec := f.do("POST", f.alpha, body, nil); rec.Code == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("a valid token is not rate limited")
	}
	if rec := f.do("POST", f.beta, body, nil); rec.Code != 200 {
		t.Fatalf("one token's budget must not drain another's: %d", rec.Code)
	}
}

func TestRemoteMCPUnauthenticatedCallerLearnsNothingFromGates(t *testing.T) {
	f := newRemoteFixture(t)
	body := toolCall("commandem_status", `{}`)
	// A bad Origin without a token is 401, not 403 (no gate oracle).
	if rec := f.do("POST", "", body, map[string]string{"Origin": "https://evil.example"}); rec.Code != 401 {
		t.Fatalf("bad origin, no token: want 401 got %d", rec.Code)
	}
	// The 403 "disabled" gate also answers after auth.
	f.srv.allowDispatch = false
	if rec := f.do("POST", "", body, nil); rec.Code != 401 {
		t.Fatalf("disabled, no token: want 401 got %d", rec.Code)
	}
	// An authenticated caller does see the gates.
	if rec := f.do("POST", f.alpha, body, nil); rec.Code != 403 {
		t.Fatalf("disabled, valid token: want 403 got %d", rec.Code)
	}
	f.srv.allowDispatch = true
	if rec := f.do("POST", f.alpha, body, map[string]string{"Origin": "https://evil.example"}); rec.Code != 403 {
		t.Fatalf("bad origin, valid token: want 403 got %d", rec.Code)
	}
}

func TestRemoteMCPExposureRefusesPlainHTTPOffLoopback(t *testing.T) {
	cases := []struct {
		name                                  string
		loopback, external, insecure, withTLS bool
		wantErr                               bool
	}{
		{"loopback plain ok", true, false, false, false, false},
		{"external needs the flag", false, false, false, true, true},
		{"external plain http refused", false, true, false, false, true},
		{"external with tls ok", false, true, false, true, false},
		{"external explicit insecure ok", false, true, true, false, false},
	}
	for _, c := range cases {
		err := remoteMCPExposureError(c.loopback, c.external, c.insecure, c.withTLS)
		if (err != nil) != c.wantErr {
			t.Errorf("%s: err=%v wantErr=%v", c.name, err, c.wantErr)
		}
	}
	if err := remoteMCPExposureError(false, true, false, false); err == nil || !strings.Contains(err.Error(), "--insecure-http") {
		t.Errorf("refusal must name the opt-out: %v", err)
	}
}

// shimSubprocesses puts recording stand-ins for every tool the status fan-out
// could run ahead of the real ones, and returns a func reporting what ran.
func shimSubprocesses(t *testing.T) func() string {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "spawned.log")
	for _, n := range []string{"git", "gh", "claude", "code", "pgrep", "ps", "lsof", "osascript", "codex", "gemini"} {
		script := "#!/bin/sh\necho " + n + " >> " + marker + "\nexit 0\n"
		if err := os.WriteFile(filepath.Join(dir, n), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() string { b, _ := os.ReadFile(marker); return string(b) }
}

func TestRemoteMCPStatusNeverRunsTheFleetFanOut(t *testing.T) {
	f := newRemoteFixture(t)
	spawned := shimSubprocesses(t)
	cache.Invalidate()
	for _, uri := range []string{"", "commandem://status"} {
		var r string
		if uri == "" {
			r = resultText(t, f.rpc(t, f.alpha, toolCall("commandem_status", `{}`)))
		} else {
			r = resultText(t, f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"`+uri+`"}}`))
		}
		if !strings.Contains(r, "alpha") {
			t.Errorf("%q: status lost the project list on a cold cache: %s", uri, r)
		}
	}
	if got := spawned(); got != "" {
		t.Fatalf("a remote status request spawned subprocesses:\n%s", got)
	}
}

func TestRemoteMCPStatusServesStaleCacheWithItsAge(t *testing.T) {
	f := newRemoteFixture(t)
	spawned := shimSubprocesses(t)
	old := time.Now().Add(-2 * time.Hour).UTC()
	// cache.Write stamps "now", so write the aged file directly.
	raw, _ := json.Marshal(&cache.Entry{Timestamp: old, Projects: []project.Project{
		{Name: "alpha", WorkingDir: "/Users/owner/Code/alpha"},
		{Name: "beta", WorkingDir: "/Users/owner/Code/beta"},
	}})
	if err := os.WriteFile(cache.Path(), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_status", `{}`)))
	if !strings.Contains(r, "stale") || !strings.Contains(r, old.Format(time.RFC3339)) {
		t.Errorf("an old snapshot must say it is stale and as of when: %s", r)
	}
	if strings.Contains(r, "beta") {
		t.Errorf("scope leak: %s", r)
	}
	if strings.Contains(r, "/Users/owner") {
		t.Errorf("absolute working_dir leaked remotely: %s", r)
	}
	if got := spawned(); got != "" {
		t.Fatalf("subprocesses spawned: %s", got)
	}
}

func TestRemoteMCPRecallNeverCallsTheEmbeddingEndpoint(t *testing.T) {
	f := newRemoteFixture(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`{"data":[{"embedding":[0.1,0.2,0.3]}]}`))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_EMBED_MODEL", "some-model")
	t.Setenv("COMMANDEM_EMBED_URL", srv.URL)
	t.Setenv("COMMANDEM_EMBED_KEY", "owner-secret-key")
	for _, call := range []string{
		toolCall("commandem_recall", `{"query":"retries lesson","limit":10}`),
		`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"commandem://memory"}}`,
	} {
		_ = f.rpc(t, f.alpha, call)
	}
	r := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_recall", `{"query":"retries lesson","limit":10}`)))
	if !strings.Contains(r, "alpha lesson") {
		t.Errorf("local term-overlap recall should still answer: %s", r)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("the caller's query was sent to the embedding endpoint %d time(s)", n)
	}
}

func TestRemoteMCPScopedTokenNeverSeesUntaggedOrFleetWideItems(t *testing.T) {
	f := newRemoteFixture(t)
	if _, err := memory.Add(memory.Entry{Text: "untagged lesson about retries"}); err != nil {
		t.Fatal(err)
	}
	st, err := board.Open()
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []board.Message{
		{From: "beta", To: board.ToAll, Body: "fleet-wide broadcast marker"},
		{From: "", To: board.ToAll, Body: "owner broadcast marker"},
		{From: "beta", To: "alpha", Body: "addressed to alpha marker"},
	} {
		if _, err := st.Post(m); err != nil {
			t.Fatal(err)
		}
	}
	recall := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_recall", `{"query":"retries lesson","limit":10}`)))
	if strings.Contains(recall, "untagged lesson about") {
		t.Errorf("untagged lesson reached a scoped remote token: %s", recall)
	}
	mem := resultText(t, f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"commandem://memory"}}`))
	if strings.Contains(mem, "untagged lesson about") {
		t.Errorf("untagged lesson in the memory resource: %s", mem)
	}
	for _, args := range []string{`{}`, `{"project":"alpha"}`} {
		b := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_board", args)))
		if strings.Contains(b, "broadcast marker") {
			t.Errorf("board %s leaked a fleet-wide post: %s", args, b)
		}
		if !strings.Contains(b, "addressed to alpha marker") {
			t.Errorf("board %s lost a message addressed to the token's project: %s", args, b)
		}
	}
}
