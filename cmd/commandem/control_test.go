package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

// newTestServer returns a controlServer suitable for httptest.
// AuditPath is a temp file the test can read to assert audit entries
// landed; BinPath is "true" by default so verb exec produces exit 0
// and empty stdio without spawning real commandem.
func newTestServer(t *testing.T, opts ...func(*controlConfig)) (*controlServer, string) {
	t.Helper()
	auditPath := filepath.Join(t.TempDir(), "audit.jsonl")
	cfg := controlConfig{
		Token:        "secret-token",
		BinPath:      "/usr/bin/true",
		AuditPath:    auditPath,
		RatePerMin:   600,
		ReadOnlyOnly: true,
	}
	for _, o := range opts {
		o(&cfg)
	}
	return newControlServer(cfg), auditPath
}

// ---- healthz ---------------------------------------------------------------

func TestHealthzIsUnauthenticated(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", w.Code)
	}
}

func TestHealthzDoesNotAudit(t *testing.T) {
	s, audit := newTestServer(t)
	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", w.Code)
	}
	// healthz should not produce an audit entry.
	if data, err := os.ReadFile(audit); err == nil && len(data) > 0 {
		t.Errorf("healthz should not write audit; got: %s", data)
	}
}

// ---- auth enforcement ------------------------------------------------------

func TestAuthRequiredForVerbsList(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (no token)", w.Code)
	}
	if w.Header().Get("WWW-Authenticate") == "" {
		t.Error("missing WWW-Authenticate header on 401")
	}
}

func TestWrongTokenReturnsUnauthorized(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer not-the-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("status = %d, want 401 (wrong token)", w.Code)
	}
}

func TestConstantTimeBearer(t *testing.T) {
	s, _ := newTestServer(t)
	cases := []struct {
		name string
		hdr  string
		want int
	}{
		{"missing header", "", http.StatusUnauthorized},
		{"wrong prefix", "Token secret-token", http.StatusUnauthorized},
		{"correct", "Bearer secret-token", http.StatusOK},
		{"length-different", "Bearer secret-token-extra", http.StatusUnauthorized},
		{"length-same wrong byte", "Bearer secret-tokeX", http.StatusUnauthorized},
		{"empty bearer value", "Bearer ", http.StatusUnauthorized},
		{"bearer lowercase", "bearer secret-token", http.StatusUnauthorized},
		{"trailing whitespace in token", "Bearer secret-token  ", http.StatusOK},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", "/v1/verbs", nil)
			if c.hdr != "" {
				req.Header.Set("Authorization", c.hdr)
			}
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if w.Code != c.want {
				t.Errorf("status = %d, want %d", w.Code, c.want)
			}
		})
	}
}

func TestAuthFailureAudited(t *testing.T) {
	s, audit := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	req.RemoteAddr = "127.0.0.1:55000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	mustAuditContains(t, audit, `"decision":"unauthorized"`, `"path":"/v1/verbs"`)
}

func TestAuthRequiredBeforeRateLimit(t *testing.T) {
	// Auth check happens before rate limiting: an unauthenticated
	// request should get 401 even if the rate bucket is empty.
	s, _ := newTestServer(t, func(c *controlConfig) { c.RatePerMin = 1 })
	// Exhaust the bucket with an authenticated request.
	makeReq(t, s, "127.0.0.1:1", "secret-token", http.StatusOK)
	// Second authenticated request gets 429.
	makeReq(t, s, "127.0.0.1:1", "secret-token", http.StatusTooManyRequests)
	// Unauthenticated request from the same IP gets 401, not 429.
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.RemoteAddr = "127.0.0.1:1"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated request should get 401 even when rate-limited; got %d", w.Code)
	}
}

// ---- /v1/verbs listing -----------------------------------------------------

func TestVerbsListReturnsAllowlistedRead(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Verbs []string `json:"verbs"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	// Must include every read-only verb, must NOT include mutating
	// ones. The mutating set is the same security-critical line the
	// package comment names; if a future commit moves a verb across
	// the boundary, this test fails loudly.
	want := map[string]bool{
		"status": true, "projects": true, "log": true, "sessions": true,
		"config": true, "stats": true, "usage": true, "account": true,
		"queue": true, "history": true, "version": true,
	}
	gotSet := map[string]bool{}
	for _, v := range resp.Verbs {
		gotSet[v] = true
	}
	for v := range want {
		if !gotSet[v] {
			t.Errorf("verbs list missing %q", v)
		}
	}
	for _, m := range []string{
		"ask", "approve", "chat", "ack", "snooze", "run", "stop",
		"open", "kill", "runner", "sync", "brief", "add", "remove",
		"init", "migrate", "check", "update", "daemon",
	} {
		if gotSet[m] {
			t.Errorf("mutating verb %q must NOT be in /v1/verbs", m)
		}
	}
}

// TestAccountMutatingArgsForbidden pins the read-only-args guard: the
// `account` verb is allowlisted for `account status`, but `account
// login` spawns a Terminal and `account logout` clears the Claude
// session -- those mutating sub-actions must be refused on the control
// surface even though the verb name is allowlisted.
func TestAccountMutatingArgsForbidden(t *testing.T) {
	s, _ := newTestServer(t)
	post := func(args []string) int {
		body, _ := json.Marshal(map[string]any{"args": args})
		req := httptest.NewRequest("POST", "/v1/verbs/account", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer secret-token")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		return w.Code
	}
	for _, args := range [][]string{{"logout"}, {"login"}, {"status", "--evil"}, {"nonsense"}} {
		if code := post(args); code != http.StatusForbidden {
			t.Errorf("account %v: status = %d, want 403", args, code)
		}
	}
	// Read-only sub-action and its flag stay allowed (BinPath=/usr/bin/true
	// -> exit 0).
	for _, args := range [][]string{nil, {"status"}, {"--json"}, {"status", "--json"}} {
		if code := post(args); code != http.StatusOK {
			t.Errorf("account %v: status = %d, want 200", args, code)
		}
	}
}

// TestControlArgsAllowed unit-tests the pure guard.
func TestControlArgsAllowed(t *testing.T) {
	cases := []struct {
		verb string
		args []string
		want bool
	}{
		{"status", []string{"anything"}, true}, // unrestricted verb
		{"account", nil, true},
		{"account", []string{"status"}, true},
		{"account", []string{"--json"}, true},
		{"account", []string{"status", "--json"}, true},
		{"account", []string{"logout"}, false},
		{"account", []string{"login"}, false},
		{"account", []string{"status", "logout"}, false},
	}
	for _, c := range cases {
		if got := controlArgsAllowed(c.verb, c.args); got != c.want {
			t.Errorf("controlArgsAllowed(%q, %v) = %v, want %v", c.verb, c.args, got, c.want)
		}
	}
}

func TestVerbsListIsSorted(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp struct {
		Verbs []string `json:"verbs"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if !sort.StringsAreSorted(resp.Verbs) {
		t.Errorf("verbs list should be sorted; got %v", resp.Verbs)
	}
}

func TestVerbsListContentType(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestVerbsListCountMatchesAllowlist(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	var resp struct {
		Verbs []string `json:"verbs"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if len(resp.Verbs) != len(controlReadOnlyVerbs) {
		t.Errorf("verbs list has %d entries, want %d (mismatched with controlReadOnlyVerbs)",
			len(resp.Verbs), len(controlReadOnlyVerbs))
	}
}

func TestVerbsListAudited(t *testing.T) {
	s, audit := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.RemoteAddr = "127.0.0.1:55010"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	mustAuditContains(t, audit, `"decision":"ok"`, `"path":"/v1/verbs"`)
}

// ---- verb allowlist (forbidden) -------------------------------------------

func TestForbiddenForMutatingVerb(t *testing.T) {
	s, audit := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/verbs/ask", strings.NewReader(`{"args":["foo","do the thing"]}`))
	req.Header.Set("Authorization", "Bearer secret-token")
	req.RemoteAddr = "127.0.0.1:53000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Errorf("status = %d, want 403 (ask is mutating)", w.Code)
	}
	// The forbidden decision must hit the audit log too.
	mustAuditContains(t, audit, `"decision":"forbidden"`, `"verb":"ask"`)
}

func TestForbiddenForEveryMutatingVerb(t *testing.T) {
	mutating := []string{
		"open", "run", "stop", "ack", "snooze", "ask", "approve",
		"chat", "runner", "kill", "sync", "brief", "add", "remove",
		"init", "migrate", "check", "update", "daemon",
	}
	for _, verb := range mutating {
		t.Run(verb, func(t *testing.T) {
			s, _ := newTestServer(t)
			req := httptest.NewRequest("POST", "/v1/verbs/"+verb, nil)
			req.Header.Set("Authorization", "Bearer secret-token")
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if w.Code != http.StatusForbidden {
				t.Errorf("verb %q: status = %d, want 403", verb, w.Code)
			}
		})
	}
}

func TestReadOnlyOnlyFalseBypassesAllowlist(t *testing.T) {
	s, _ := newTestServer(t, func(c *controlConfig) {
		c.ReadOnlyOnly = false
	})
	// With ReadOnlyOnly disabled, a normally-forbidden verb should
	// attempt execution (and succeed with /usr/bin/true as BinPath).
	req := httptest.NewRequest("POST", "/v1/verbs/ask", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	// Should get 200 (exec succeeds), not 403.
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200 (ReadOnlyOnly=false bypasses allowlist)", w.Code)
	}
}

// ---- verb exec -------------------------------------------------------------

func TestOKForReadOnlyVerbWithFakeBinary(t *testing.T) {
	s, audit := newTestServer(t)
	body := bytes.NewBufferString(`{"args":["--json"]}`)
	req := httptest.NewRequest("POST", "/v1/verbs/version", body)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.RemoteAddr = "127.0.0.1:53001"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%s", w.Code, w.Body.String())
	}
	var resp controlExecResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Verb != "version" {
		t.Errorf("verb = %q, want version", resp.Verb)
	}
	// /usr/bin/true exits 0 with empty output; the response shape is
	// what we're pinning here, not the actual commandem behavior.
	if resp.ExitCode != 0 {
		t.Errorf("exit_code = %d, want 0", resp.ExitCode)
	}
	mustAuditContains(t, audit, `"decision":"ok"`, `"verb":"version"`)
}

func TestVerbExecEmptyBody(t *testing.T) {
	// POST with no body should succeed (args default to empty).
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/verbs/status", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (empty body)", w.Code)
	}
	var resp controlExecResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.Verb != "status" {
		t.Errorf("verb = %q, want status", resp.Verb)
	}
}

func TestVerbExecBadJSON(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/verbs/version",
		strings.NewReader(`{not json`))
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400 (bad JSON body)", w.Code)
	}
}

func TestVerbExecContentType(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/verbs/version", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	ct := w.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
}

func TestVerbExecNonExistentBinary(t *testing.T) {
	s, _ := newTestServer(t, func(c *controlConfig) {
		c.BinPath = "/nonexistent/polaris-binary"
	})
	req := httptest.NewRequest("POST", "/v1/verbs/version", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (exec error is in the JSON response, not HTTP status)", w.Code)
	}
	var resp controlExecResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.ExitCode == 0 {
		t.Error("exit_code should be non-zero for a missing binary")
	}
	if resp.Stderr == "" {
		t.Error("stderr should contain the exec error")
	}
}

func TestVerbExecFailingBinary(t *testing.T) {
	s, _ := newTestServer(t, func(c *controlConfig) {
		c.BinPath = "/usr/bin/false"
	})
	req := httptest.NewRequest("POST", "/v1/verbs/version", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (non-zero exit is in JSON, not HTTP)", w.Code)
	}
	var resp controlExecResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	if resp.ExitCode == 0 {
		t.Error("exit_code should be non-zero for /usr/bin/false")
	}
}

func TestVerbExecArgsPassedThrough(t *testing.T) {
	// Use /bin/echo to verify that args are forwarded to the
	// subprocess. The response stdout should contain the args.
	s, _ := newTestServer(t, func(c *controlConfig) {
		c.BinPath = "/bin/echo"
	})
	body := bytes.NewBufferString(`{"args":["hello","world"]}`)
	req := httptest.NewRequest("POST", "/v1/verbs/status", body)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	var resp controlExecResponse
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatal(err)
	}
	// /bin/echo "status" "hello" "world" -> "status hello world\n"
	if !strings.Contains(resp.Stdout, "hello") || !strings.Contains(resp.Stdout, "world") {
		t.Errorf("args not forwarded; stdout = %q", resp.Stdout)
	}
}

// ---- routing / 404 ---------------------------------------------------------

func TestUnknownRouteReturns404(t *testing.T) {
	s, audit := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/nonexistent", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.RemoteAddr = "127.0.0.1:55020"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404", w.Code)
	}
	mustAuditContains(t, audit, `"decision":"not_found"`)
}

func TestGetOnVerbExecPathReturns404(t *testing.T) {
	// GET /v1/verbs/status should 404 (verb exec requires POST).
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/v1/verbs/status", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("GET on verb exec path: status = %d, want 404", w.Code)
	}
}

func TestPostOnVerbsListReturns404(t *testing.T) {
	// POST /v1/verbs (without a verb name) should 404 since the
	// router only accepts GET on /v1/verbs.
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNotFound {
		t.Errorf("POST on /v1/verbs: status = %d, want 404", w.Code)
	}
}

func TestHealthzPostReturns401OrRoutesMismatch(t *testing.T) {
	// POST /healthz is not the healthz handler (which only matches
	// GET); it should fall through to auth check then 404/401.
	s, _ := newTestServer(t)
	req := httptest.NewRequest("POST", "/healthz", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	// Without auth it gets 401 before the 404 (auth gate is before routing).
	if w.Code != http.StatusUnauthorized {
		t.Errorf("POST /healthz without auth: status = %d, want 401", w.Code)
	}
}

// ---- rate limiting ---------------------------------------------------------

func TestRateLimitTrips(t *testing.T) {
	s, audit := newTestServer(t, func(c *controlConfig) { c.RatePerMin = 2 })
	for i := 0; i < 3; i++ {
		req := httptest.NewRequest("GET", "/v1/verbs", nil)
		req.Header.Set("Authorization", "Bearer secret-token")
		req.RemoteAddr = "127.0.0.1:54000"
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if i < 2 && w.Code != http.StatusOK {
			t.Errorf("req %d: status = %d, want 200", i, w.Code)
		}
		if i == 2 && w.Code != http.StatusTooManyRequests {
			t.Errorf("req %d: status = %d, want 429", i, w.Code)
		}
	}
	mustAuditContains(t, audit, `"decision":"rate_limited"`)
}

func TestRateLimitPerIPIsolation(t *testing.T) {
	s, _ := newTestServer(t, func(c *controlConfig) { c.RatePerMin = 1 })
	// First IP burns its single token.
	makeReq(t, s, "10.0.0.1:1", "secret-token", http.StatusOK)
	makeReq(t, s, "10.0.0.1:1", "secret-token", http.StatusTooManyRequests)
	// Different IP starts with a full bucket.
	makeReq(t, s, "10.0.0.2:1", "secret-token", http.StatusOK)
}

func TestRateLimitDoesNotConsumeOnAuthFailure(t *testing.T) {
	// Auth failures are checked before rate limiting, so they should
	// not consume rate-limit tokens.
	s, _ := newTestServer(t, func(c *controlConfig) { c.RatePerMin = 1 })
	// Send many unauthenticated requests from the same IP.
	for i := 0; i < 5; i++ {
		req := httptest.NewRequest("GET", "/v1/verbs", nil)
		req.RemoteAddr = "10.0.0.3:1"
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("req %d: status = %d, want 401", i, w.Code)
		}
	}
	// Now send a valid request; the bucket should still have a token
	// because auth failures don't consume rate tokens.
	makeReq(t, s, "10.0.0.3:1", "secret-token", http.StatusOK)
}

func TestAllowBucketRefills(t *testing.T) {
	s, _ := newTestServer(t, func(c *controlConfig) { c.RatePerMin = 60 })
	now := time.Now()
	// Drain the bucket fully.
	for i := 0; i < 60; i++ {
		if !s.allow("198.51.100.1", now) {
			t.Fatalf("bucket exhausted prematurely at i=%d", i)
		}
	}
	if s.allow("198.51.100.1", now) {
		t.Error("bucket should be empty after capacity uses")
	}
	// One second later, the bucket should have refilled by ~1 token.
	if !s.allow("198.51.100.1", now.Add(time.Second+10*time.Millisecond)) {
		t.Error("bucket failed to refill after a second")
	}
}

func TestAllowBucketCapsAtMax(t *testing.T) {
	// After a long idle period, the bucket should not exceed capacity.
	s, _ := newTestServer(t, func(c *controlConfig) { c.RatePerMin = 10 })
	now := time.Now()
	// Use one token to create the bucket.
	s.allow("198.51.100.2", now)
	// Fast-forward far enough that refill would exceed capacity.
	far := now.Add(10 * time.Minute)
	// All 10 should succeed, the 11th should fail.
	for i := 0; i < 10; i++ {
		if !s.allow("198.51.100.2", far) {
			t.Fatalf("bucket should have tokens at i=%d after long idle", i)
		}
	}
	if s.allow("198.51.100.2", far) {
		t.Error("bucket should not exceed capacity even after long idle")
	}
}

// ---- audit logging ---------------------------------------------------------

func TestAuditEntryShape(t *testing.T) {
	s, audit := newTestServer(t)
	req := httptest.NewRequest("POST", "/v1/verbs/version", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	req.RemoteAddr = "127.0.0.1:55030"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	data, err := os.ReadFile(audit)
	if err != nil {
		t.Fatal(err)
	}
	var entry controlAuditEntry
	if err := json.Unmarshal(data[:len(data)-1], &entry); err != nil {
		t.Fatalf("audit entry is not valid JSON: %v\n%s", err, data)
	}
	if entry.TS == "" {
		t.Error("audit entry missing ts")
	}
	if entry.Remote != "127.0.0.1" {
		t.Errorf("remote = %q, want 127.0.0.1", entry.Remote)
	}
	if entry.Verb != "version" {
		t.Errorf("verb = %q, want version", entry.Verb)
	}
	if entry.Decision != "ok" {
		t.Errorf("decision = %q, want ok", entry.Decision)
	}
}

func TestAuditSilentWhenPathEmpty(t *testing.T) {
	// When AuditPath is empty, audit() should be a no-op.
	s, _ := newTestServer(t, func(c *controlConfig) {
		c.AuditPath = ""
	})
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer secret-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Errorf("status = %d, want 200", w.Code)
	}
	// No panic, no error; the audit was silently skipped.
}

func TestAuditMultipleEntries(t *testing.T) {
	s, audit := newTestServer(t)
	// Fire three requests that hit different decision branches.
	// 1: unauthorized
	req1 := httptest.NewRequest("GET", "/v1/verbs", nil)
	req1.RemoteAddr = "127.0.0.1:55040"
	w1 := httptest.NewRecorder()
	s.ServeHTTP(w1, req1)

	// 2: forbidden
	req2 := httptest.NewRequest("POST", "/v1/verbs/open", nil)
	req2.Header.Set("Authorization", "Bearer secret-token")
	req2.RemoteAddr = "127.0.0.1:55041"
	w2 := httptest.NewRecorder()
	s.ServeHTTP(w2, req2)

	// 3: ok
	req3 := httptest.NewRequest("GET", "/v1/verbs", nil)
	req3.Header.Set("Authorization", "Bearer secret-token")
	req3.RemoteAddr = "127.0.0.1:55042"
	w3 := httptest.NewRecorder()
	s.ServeHTTP(w3, req3)

	data, err := os.ReadFile(audit)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 audit lines, got %d:\n%s", len(lines), data)
	}
	// Each line should be valid JSON.
	for i, line := range lines {
		var e controlAuditEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Errorf("audit line %d: not valid JSON: %v", i, err)
		}
	}
	mustAuditContains(t, audit, `"decision":"unauthorized"`, `"decision":"forbidden"`, `"decision":"ok"`)
}

// ---- readControlToken ------------------------------------------------------

func TestReadControlToken_Valid(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte("my-secret-123\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tok, err := readControlToken(p)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "my-secret-123" {
		t.Errorf("token = %q, want my-secret-123 (whitespace should be trimmed)", tok)
	}
}

// A group/other-readable token file is a permissions risk but must not
// break startup -- readControlToken warns (to stderr) and still returns
// the token.
func TestReadControlToken_LoosePermsStillReads(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte("loose-tok\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, 0o644); err != nil { // ensure group/other read survives umask
		t.Fatal(err)
	}
	tok, err := readControlToken(p)
	if err != nil {
		t.Fatalf("a loose-perm token file must still read: %v", err)
	}
	if tok != "loose-tok" {
		t.Errorf("token = %q, want loose-tok", tok)
	}
}

func TestReadControlToken_EmptyFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte("  \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := readControlToken(p)
	if err == nil {
		t.Error("expected error for empty (whitespace-only) token file")
	}
	if !strings.Contains(err.Error(), "empty") {
		t.Errorf("error should mention 'empty'; got: %v", err)
	}
}

func TestReadControlToken_MissingFile(t *testing.T) {
	_, err := readControlToken("/nonexistent/path/token")
	if err == nil {
		t.Error("expected error for missing token file")
	}
}

func TestReadControlToken_WhitespaceTrimmed(t *testing.T) {
	p := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(p, []byte("  tok-with-spaces  \n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tok, err := readControlToken(p)
	if err != nil {
		t.Fatal(err)
	}
	if tok != "tok-with-spaces" {
		t.Errorf("token = %q, want tok-with-spaces", tok)
	}
}

// ---- remoteIP --------------------------------------------------------------

func TestRemoteIP_Normal(t *testing.T) {
	if got := remoteIP(&http.Request{RemoteAddr: "192.168.1.1:12345"}); got != "192.168.1.1" {
		t.Errorf("remoteIP = %q, want 192.168.1.1", got)
	}
}

func TestRemoteIP_NoPort(t *testing.T) {
	// When SplitHostPort fails (no port), the raw RemoteAddr is returned.
	if got := remoteIP(&http.Request{RemoteAddr: "192.168.1.1"}); got != "192.168.1.1" {
		t.Errorf("remoteIP = %q, want 192.168.1.1 (fallback on parse failure)", got)
	}
}

func TestRemoteIP_IPv6(t *testing.T) {
	if got := remoteIP(&http.Request{RemoteAddr: "[::1]:8080"}); got != "::1" {
		t.Errorf("remoteIP = %q, want ::1", got)
	}
}

// ---- helpers ---------------------------------------------------------------

// makeReq is a tiny helper for tests asserting only status codes.
func makeReq(t *testing.T, s *controlServer, addr, token string, want int) {
	t.Helper()
	req := httptest.NewRequest("GET", "/v1/verbs", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.RemoteAddr = addr
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != want {
		t.Errorf("addr %s: status = %d, want %d", addr, w.Code, want)
	}
}

// mustAuditContains asserts the audit file mentions each substring at
// least once. Used to keep the audit-log contract honest across
// decision branches.
func mustAuditContains(t *testing.T, path string, subs ...string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read audit %s: %v", path, err)
	}
	for _, s := range subs {
		if !strings.Contains(string(data), s) {
			t.Errorf("audit log missing %q (got: %s)", s, data)
		}
	}
}

// The per-IP rate-limit bucket map must not grow unbounded: once it
// reaches rateLimitMaxBuckets, a new IP triggers a sweep of buckets idle
// past the TTL (which are at full tokens, so evicting them is lossless).
func TestControlRateLimitEvictsIdleBuckets(t *testing.T) {
	orig := rateLimitMaxBuckets
	rateLimitMaxBuckets = 3
	defer func() { rateLimitMaxBuckets = orig }()

	s := newControlServer(controlConfig{RatePerMin: 60})
	idle := time.Now().Add(-time.Hour) // well past rateLimitBucketTTL
	for _, ip := range []string{"ipa", "ipb", "ipc"} {
		s.allow(ip, idle)
	}
	if len(s.buckets) != 3 {
		t.Fatalf("setup: want 3 buckets, got %d", len(s.buckets))
	}
	// A new IP at the cap sweeps the idle buckets before inserting.
	s.allow("ipnew", time.Now())
	if len(s.buckets) != 1 {
		t.Fatalf("idle buckets not evicted: map size=%d, want 1", len(s.buckets))
	}
	if _, ok := s.buckets["ipnew"]; !ok {
		t.Error("the new bucket should remain after the sweep")
	}
}
