package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// newTestServer returns a controlServer suitable for httptest.
// AuditPath is a temp file the test can read to assert audit entries
// landed; BinPath is "true" by default so verb exec produces exit 0
// and empty stdio without spawning real polaris.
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

func TestHealthzIsUnauthenticated(t *testing.T) {
	s, _ := newTestServer(t)
	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	if w.Code != http.StatusNoContent {
		t.Errorf("status = %d, want 204", w.Code)
	}
}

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
	// what we're pinning here, not the actual polaris behavior.
	if resp.ExitCode != 0 {
		t.Errorf("exit_code = %d, want 0", resp.ExitCode)
	}
	mustAuditContains(t, audit, `"decision":"ok"`, `"verb":"version"`)
}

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
