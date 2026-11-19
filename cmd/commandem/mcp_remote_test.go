package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/mcp"
	"github.com/CommandemAI/commandem/internal/memory"
)

// remoteFixture registers alpha and beta (each with a lesson), mints one token
// scoped to alpha and one to beta, and returns an enabled handler.
type remoteFixture struct {
	srv         *remoteMCPServer
	alpha, beta string // raw secrets
}

func newRemoteFixture(t *testing.T) *remoteFixture {
	t.Helper()
	home := mcpHermetic(t)
	registerMCPProject(t, home, "alpha", "alpha-marker")
	registerMCPProject(t, home, "beta", "beta-marker")
	if _, err := memory.Add(memory.Entry{Project: "alpha", Text: "alpha lesson about retries"}); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Add(memory.Entry{Project: "beta", Text: "beta lesson about retries"}); err != nil {
		t.Fatal(err)
	}
	a, _, err := mintRemoteMCPToken("alpha-agent", []string{"alpha"}, nil, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := mintRemoteMCPToken("beta-agent", []string{"beta"}, nil, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	return &remoteFixture{srv: newRemoteMCPServer(true, ""), alpha: a, beta: b}
}

func (f *remoteFixture) do(method, token, body string, hdr map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, remoteMCPPath, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	f.srv.ServeHTTP(rec, req)
	return rec
}

func (f *remoteFixture) rpc(t *testing.T, token, body string) mcp.Response {
	t.Helper()
	rec := f.do(http.MethodPost, token, body, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var r mcp.Response
	if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
		t.Fatalf("decode: %v\n%s", err, rec.Body.String())
	}
	return r
}

func toolCall(name, args string) string {
	return fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, args)
}

func resultText(t *testing.T, r mcp.Response) string {
	t.Helper()
	if r.Error != nil {
		t.Fatalf("rpc error: %+v", r.Error)
	}
	b, _ := json.Marshal(r.Result)
	return string(b)
}

func TestRemoteMCPRequiresAuth(t *testing.T) {
	f := newRemoteFixture(t)
	body := toolCall("commandem_status", `{}`)
	if rec := f.do(http.MethodPost, "", body, nil); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("no token: %d %v", rec.Code, rec.Header())
	}
	if rec := f.do(http.MethodPost, "cmdmcp_wrong", body, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong token: %d", rec.Code)
	}
	// A token in the URL is not a credential.
	req := httptest.NewRequest(http.MethodPost, remoteMCPPath+"?token="+f.alpha, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("query-string token accepted: %d", rec.Code)
	}
	if rec := f.do(http.MethodPost, f.alpha, body, nil); rec.Code != http.StatusOK {
		t.Fatalf("valid token: %d", rec.Code)
	}
}

func TestRemoteMCPNormalCall(t *testing.T) {
	f := newRemoteFixture(t)
	r := f.rpc(t, f.alpha, toolCall("commandem_status", `{}`))
	if r.Error != nil || !strings.Contains(resultText(t, r), "alpha") {
		t.Fatalf("status over HTTP: %+v", r)
	}
	init := f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":2,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}`)
	if init.Error != nil {
		t.Fatalf("initialize: %+v", init.Error)
	}
	// A notification takes 202 and no body.
	if rec := f.do(http.MethodPost, f.alpha, `{"jsonrpc":"2.0","method":"notifications/initialized"}`, nil); rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification: %d %q", rec.Code, rec.Body.String())
	}
}

func TestRemoteMCPFloorToolRefusedEvenIfAllowlisted(t *testing.T) {
	f := newRemoteFixture(t)
	// Mint refuses a floor tool by name...
	if _, _, err := mintRemoteMCPToken("x", []string{"alpha"}, []string{"open"}, 0, true); err == nil {
		t.Fatal("mint accepted commandem_open")
	}
	// ...and a hand-edited store that lists it still cannot call it.
	st, _ := loadRemoteMCPTokens()
	for i := range st.Tokens {
		if st.Tokens[i].Name == "alpha-agent" {
			st.Tokens[i].Tools = []string{"commandem_open", "commandem_board_post", "commandem_monitor", "plugin_x", "commandem_status"}
		}
	}
	if err := saveRemoteMCPTokens(st); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"commandem_open", "commandem_board_post", "commandem_monitor", "commandem_approvals", "plugin_x", "commandem_search", "commandem_roadmap"} {
		r := f.rpc(t, f.alpha, toolCall(name, `{}`))
		if r.Error == nil || r.Error.Code != -32601 {
			t.Errorf("%s: want -32601, got %+v", name, r)
		}
	}
	list := resultText(t, f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	for _, bad := range []string{"commandem_open", "board_post", "monitor", "approvals", "plugin_", "commandem_search"} {
		if strings.Contains(list, bad) {
			t.Errorf("tools/list leaks %s: %s", bad, list)
		}
	}
}

func TestRemoteMCPToolsSubsetNarrowsPerToken(t *testing.T) {
	f := newRemoteFixture(t)
	if _, _, err := mintRemoteMCPToken("only-status", []string{"alpha"}, []string{"status"}, 0, false); err != nil {
		t.Fatal(err)
	}
	secret, _, err := mintRemoteMCPToken("only-status", []string{"alpha"}, []string{"status"}, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if r := f.rpc(t, secret, toolCall("commandem_recall", `{"query":"retries"}`)); r.Error == nil || r.Error.Code != -32601 {
		t.Fatalf("recall must be refused for a status-only token: %+v", r)
	}
	if r := f.rpc(t, secret, toolCall("commandem_status", `{}`)); r.Error != nil {
		t.Fatalf("status: %+v", r.Error)
	}
}

func TestRemoteMCPProjectScopeEnforced(t *testing.T) {
	f := newRemoteFixture(t)
	status := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_status", `{}`)))
	if strings.Contains(status, "beta") {
		t.Errorf("alpha token sees beta in status: %s", status)
	}
	recall := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_recall", `{"query":"retries lesson","limit":10}`)))
	if !strings.Contains(recall, "alpha lesson") || strings.Contains(recall, "beta lesson") {
		t.Errorf("recall not clamped: %s", recall)
	}
	// Asking for the other project by name resolves against the clamped set only.
	board := f.rpc(t, f.alpha, toolCall("commandem_board", `{"project":"beta"}`))
	if board.Error == nil && !strings.Contains(resultText(t, board), "isError") {
		t.Errorf("board for out-of-scope project was served: %s", resultText(t, board))
	}
	// Resources: memory is clamped; anything but status/memory reads as unknown.
	mem := resultText(t, f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"commandem://memory"}}`))
	if strings.Contains(mem, "beta lesson") {
		t.Errorf("memory resource leaks beta: %s", mem)
	}
	for _, uri := range []string{"commandem://roadmap/alpha", "commandem://projects", "commandem://roadmap", "file:///etc/passwd", "http://127.0.0.1/"} {
		r := f.rpc(t, f.alpha, fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":%q}}`, uri))
		if r.Error == nil || !strings.Contains(r.Error.Message, "unknown resource") {
			t.Errorf("%s: want unknown resource, got %+v", uri, r)
		}
	}
	list := resultText(t, f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"resources/list"}`))
	if strings.Contains(list, "commandem://roadmap") || strings.Contains(list, "commandem://projects") || strings.Contains(list, "commandem://recipes") || !strings.Contains(list, "commandem://status") {
		t.Errorf("resources/list: %s", list)
	}
	// Prompts: none.
	if p := resultText(t, f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"prompts/list"}`)); !strings.Contains(p, `"prompts":[]`) {
		t.Errorf("prompts/list: %s", p)
	}
	if r := f.rpc(t, f.alpha, `{"jsonrpc":"2.0","id":1,"method":"prompts/get","params":{"name":"x"}}`); r.Error == nil || r.Error.Code != -32601 {
		t.Errorf("prompts/get: %+v", r)
	}
}

func TestRemoteMCPConcurrentTokensDoNotBleed(t *testing.T) {
	f := newRemoteFixture(t)
	var wg sync.WaitGroup
	errs := make(chan string, 40)
	for i := 0; i < 20; i++ {
		for _, c := range []struct{ tok, want, other string }{{f.alpha, "alpha lesson", "beta lesson"}, {f.beta, "beta lesson", "alpha lesson"}} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				rec := f.do(http.MethodPost, c.tok, toolCall("commandem_recall", `{"query":"retries lesson","limit":10}`), nil)
				body := rec.Body.String()
				if !strings.Contains(body, c.want) || strings.Contains(body, c.other) {
					errs <- body
				}
			}()
		}
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("scope bleed: %s", e)
	}
	if activeMCPAllowlist != nil {
		t.Fatal("global allowlist not restored")
	}
}

func TestRemoteMCPOversizeRefused(t *testing.T) {
	f := newRemoteFixture(t)
	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"pad":"` + strings.Repeat("x", remoteMCPMaxBody+10) + `"}}`
	if rec := f.do(http.MethodPost, f.alpha, big, nil); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize: %d", rec.Code)
	}
	// Chunked (unknown length) is bounded too.
	req := httptest.NewRequest(http.MethodPost, remoteMCPPath, strings.NewReader(big))
	req.ContentLength = -1
	req.Header.Set("Authorization", "Bearer "+f.alpha)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	f.srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("chunked oversize: %d", rec.Code)
	}
}

func TestRemoteMCPLoopbackDefault(t *testing.T) {
	if !remoteMCPLoopback(remoteMCPDefaultListen) {
		t.Fatalf("default %s is not loopback", remoteMCPDefaultListen)
	}
	for listen, want := range map[string]bool{
		"127.0.0.1:1": true, "[::1]:1": true, "localhost:1": true,
		"0.0.0.0:1": false, ":1": false, "192.168.1.5:1": false, "example.com:1": false, "garbage": false,
	} {
		if got := remoteMCPLoopback(listen); got != want {
			t.Errorf("remoteMCPLoopback(%q)=%v want %v", listen, got, want)
		}
	}
}

func TestRemoteMCPMethodsOriginAndGate(t *testing.T) {
	f := newRemoteFixture(t)
	for _, m := range []string{http.MethodGet, http.MethodDelete, http.MethodPut} {
		if rec := f.do(m, f.alpha, "", nil); rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s: %d", m, rec.Code)
		}
	}
	body := toolCall("commandem_status", `{}`)
	if rec := f.do(http.MethodPost, f.alpha, body, map[string]string{"Origin": "https://evil.example"}); rec.Code != http.StatusForbidden {
		t.Errorf("foreign origin: %d", rec.Code)
	}
	f.srv.origin = "https://mac.example.ts.net"
	if rec := f.do(http.MethodPost, f.alpha, body, map[string]string{"Origin": "https://mac.example.ts.net"}); rec.Code != http.StatusOK {
		t.Errorf("matching origin: %d", rec.Code)
	}
	if rec := f.do(http.MethodPost, f.alpha, body, map[string]string{"MCP-Protocol-Version": "1999-01-01"}); rec.Code != http.StatusBadRequest {
		t.Errorf("bad protocol version: %d", rec.Code)
	}
	if rec := f.do(http.MethodPost, f.alpha, body, map[string]string{"Content-Type": "text/plain"}); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("content type: %d", rec.Code)
	}
	if rec := f.do(http.MethodPost, f.alpha, body, nil); rec.Code != http.StatusOK {
		t.Errorf("no Origin header must pass: %d", rec.Code)
	}
	// Disabled gate refuses even a perfectly valid token, with its own message.
	f.srv.allowDispatch = false
	rec := f.do(http.MethodPost, f.alpha, body, nil)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "--allow-dispatch") {
		t.Errorf("gate: %d %s", rec.Code, rec.Body.String())
	}
	// Other paths are not routed.
	req := httptest.NewRequest(http.MethodPost, "/api/status", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+f.alpha)
	r2 := httptest.NewRecorder()
	f.srv.allowDispatch = true
	f.srv.ServeHTTP(r2, req)
	if r2.Code != http.StatusNotFound {
		t.Errorf("other path: %d", r2.Code)
	}
}

func TestRemoteMCPRateLimited(t *testing.T) {
	f := newRemoteFixture(t)
	got429 := false
	for i := 0; i < remoteMCPRatePerMin+20; i++ {
		// Unauthenticated floods are limited too.
		if rec := f.do(http.MethodPost, "", `{}`, nil); rec.Code == http.StatusTooManyRequests {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("no 429 after a flood")
	}
}

func TestRemoteTokenHashOnlyAndPerms(t *testing.T) {
	f := newRemoteFixture(t)
	data, err := os.ReadFile(remoteMCPTokensPath())
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte(f.alpha)) || bytes.Contains(data, []byte(strings.TrimPrefix(f.alpha, remoteMCPTokenPrefix))) {
		t.Fatal("raw token on disk")
	}
	fi, _ := os.Stat(remoteMCPTokensPath())
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", fi.Mode().Perm())
	}
}

func TestRemoteTokenRevokeTakesEffectWithoutRestart(t *testing.T) {
	f := newRemoteFixture(t)
	body := toolCall("commandem_status", `{}`)
	if rec := f.do(http.MethodPost, f.alpha, body, nil); rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
	if found, err := revokeRemoteMCPToken("alpha-agent"); err != nil || !found {
		t.Fatal(found, err)
	}
	if rec := f.do(http.MethodPost, f.alpha, body, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token still works: %d", rec.Code)
	}
	if rec := f.do(http.MethodPost, f.beta, body, nil); rec.Code != http.StatusOK {
		t.Fatalf("other token broke: %d", rec.Code)
	}
}

func TestRemoteTokenFailsClosedWithoutScope(t *testing.T) {
	f := newRemoteFixture(t)
	for _, projects := range [][]string{nil, {}, {"*"}, {""}} {
		st, _ := loadRemoteMCPTokens()
		for i := range st.Tokens {
			if st.Tokens[i].Name == "alpha-agent" {
				st.Tokens[i].Projects = projects
			}
		}
		if err := saveRemoteMCPTokens(st); err != nil {
			t.Fatal(err)
		}
		if rec := f.do(http.MethodPost, f.alpha, toolCall("commandem_status", `{}`), nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("projects=%q served: %d", projects, rec.Code)
		}
	}
}

func TestRemoteTokenMintRefusals(t *testing.T) {
	mcpHermetic(t)
	registerMCPProject(t, os.Getenv("HOME"), "alpha", "m")
	for name, c := range map[string]struct {
		n string
		p []string
	}{
		"wildcard":   {"w", []string{"*"}},
		"no scope":   {"w", nil},
		"unknown":    {"w", []string{"nope"}},
		"bad name":   {"Bad Name!", []string{"alpha"}},
		"empty name": {"", []string{"alpha"}},
	} {
		if _, _, err := mintRemoteMCPToken(c.n, c.p, nil, 0, true); err == nil {
			t.Errorf("%s: mint accepted", name)
		}
	}
	if _, _, err := mintRemoteMCPToken("ok", []string{"alpha"}, nil, 0, true); err != nil {
		t.Fatal(err)
	}
	if _, _, err := mintRemoteMCPToken("ok", []string{"alpha"}, nil, 0, true); err == nil {
		t.Error("duplicate name accepted")
	}
	// Dry run writes nothing.
	before, _ := os.ReadFile(remoteMCPTokensPath())
	if _, _, err := mintRemoteMCPToken("drafty", []string{"alpha"}, nil, 0, false); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(remoteMCPTokensPath())
	if !bytes.Equal(before, after) {
		t.Error("dry run wrote the store")
	}
}

func TestRemoteTokenExpiry(t *testing.T) {
	f := newRemoteFixture(t)
	secret, _, err := mintRemoteMCPToken("short", []string{"alpha"}, nil, time.Hour, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := authenticateRemoteMCP(secret, time.Now()); !ok {
		t.Fatal("fresh ttl token refused")
	}
	if _, ok := authenticateRemoteMCP(secret, time.Now().Add(2*time.Hour)); ok {
		t.Fatal("expired token accepted")
	}
	_ = f
}

func TestRemoteMCPSurfaceNeverExceedsStdioDefault(t *testing.T) {
	if len(mcpRemoteDefaultTools) != 3 {
		t.Fatalf("remote set is exactly three tools, got %d", len(mcpRemoteDefaultTools))
	}
	for name := range mcpRemoteDefaultTools {
		if !mcpProjectClampAwareTools[name] {
			t.Errorf("%s is not project-clamp aware", name)
		}
		if mcpToolHardExcluded(name) {
			t.Errorf("%s is hard-excluded", name)
		}
	}
	if len(mcpRemoteDefaultTools) >= len(mcpProjectClampAwareTools) {
		t.Error("remote set must stay narrower than the stdio clamp-aware set")
	}
}

// S1: no remote tool takes a URL or path argument.
func TestRemoteMCPToolsAcceptNoURLOrPathArguments(t *testing.T) {
	re := regexp.MustCompile(`(?i)(url|uri|href|path|file|dir|endpoint|host)`)
	for _, d := range mcpBuiltinToolDefinitions() {
		if !mcpRemoteDefaultTools[d.Name] {
			continue
		}
		b, _ := json.Marshal(d.InputSchema)
		var s struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		_ = json.Unmarshal(b, &s)
		for prop := range s.Properties {
			if re.MatchString(prop) {
				t.Errorf("%s has a URL/path-like argument %q: review against threat row S1", d.Name, prop)
			}
		}
	}
}

// T6: the exposed tools make no outbound network call.
type canaryTransport struct{ t *testing.T }

func (c canaryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.t.Errorf("outbound HTTP call to %s", r.URL)
	return nil, fmt.Errorf("blocked")
}

func TestRemoteMCPToolsNeverMakeOutboundCalls(t *testing.T) {
	f := newRemoteFixture(t)
	prev := http.DefaultTransport
	http.DefaultTransport = canaryTransport{t}
	defer func() { http.DefaultTransport = prev }()
	for _, c := range []string{
		toolCall("commandem_status", `{}`),
		toolCall("commandem_recall", `{"query":"retries"}`),
		toolCall("commandem_board", `{}`),
		`{"jsonrpc":"2.0","id":1,"method":"resources/read","params":{"uri":"commandem://status"}}`,
	} {
		f.do(http.MethodPost, f.alpha, c, nil)
	}
}

// LOG1: the token never reaches a log sink or any response body.
func TestRemoteMCPNeverLogsToken(t *testing.T) {
	f := newRemoteFixture(t)
	var sink bytes.Buffer
	log.SetOutput(&sink)
	defer log.SetOutput(os.Stderr)
	for _, tok := range []string{f.alpha, "cmdmcp_deadbeef-not-a-token"} {
		for _, m := range []string{http.MethodPost, http.MethodGet} {
			rec := f.do(m, tok, toolCall("commandem_status", `{}`), nil)
			if strings.Contains(rec.Body.String(), tok) {
				t.Errorf("response echoes token")
			}
		}
	}
	if strings.Contains(sink.String(), f.alpha) || strings.Contains(sink.String(), "cmdmcp_") {
		t.Errorf("token in log output: %s", sink.String())
	}
}

// PI1: free-text results keep the existing untrusted-content framing.
func TestRemoteMCPBoardCarriesContentNotice(t *testing.T) {
	f := newRemoteFixture(t)
	if txt := resultText(t, f.rpc(t, f.alpha, toolCall("commandem_board", `{}`))); !strings.Contains(txt, "content_notice") {
		t.Errorf("board lost its content_notice: %s", txt)
	}
}

func TestRemoteMCPDisclosureNamesExposure(t *testing.T) {
	for _, want := range []string{"read only", "leave this machine", "loopback", "revoke"} {
		if !strings.Contains(remoteMCPDisclosure, want) {
			t.Errorf("disclosure missing %q", want)
		}
	}
}
