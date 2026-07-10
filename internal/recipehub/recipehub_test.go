package recipehub

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

const sampleMD = `+++
tags = ["api", "review"]
stack = "go"
+++
<!-- Audit error handling. -->
Audit errors in {{project}}: {{diff}}
`

func t0() time.Time { return time.Date(2026, 7, 9, 12, 0, 0, 0, time.UTC) }

func TestSubmitLandsPendingAndModerationGates(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	e, err := s.Submit("Error Audit", sampleMD, "alice", t0())
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if e.Status != StatusPending {
		t.Errorf("new submission status = %q, want pending", e.Status)
	}
	if e.Slug != "error-audit" {
		t.Errorf("slug = %q, want error-audit", e.Slug)
	}
	if e.Recipe.Stack != "go" || len(e.Recipe.Tags) != 2 {
		t.Errorf("facets not parsed: %+v", e.Recipe)
	}
	// Not published: absent from the approved list, present in the queue.
	if pub, _ := s.List(StatusApproved, ""); len(pub) != 0 {
		t.Errorf("pending recipe appeared in the approved list: %d", len(pub))
	}
	if q, _ := s.List(StatusPending, ""); len(q) != 1 {
		t.Errorf("queue has %d, want 1", len(q))
	}
	// Install refuses an unapproved recipe.
	if _, err := s.IncDownload("error-audit"); err == nil {
		t.Error("install of an unapproved recipe should fail")
	}
	// Approve -> now listed + installable, download counts.
	if _, err := s.Moderate("error-audit", true, "", t0()); err != nil {
		t.Fatalf("moderate: %v", err)
	}
	if pub, _ := s.List(StatusApproved, ""); len(pub) != 1 {
		t.Fatalf("approved list has %d, want 1", len(pub))
	}
	got, err := s.IncDownload("error-audit")
	if err != nil {
		t.Fatalf("install after approve: %v", err)
	}
	if got.Downloads != 1 || !strings.Contains(got.Raw, "Audit errors") {
		t.Errorf("install result wrong: downloads=%d", got.Downloads)
	}
}

func TestSubmitRefusesBuiltinShadow(t *testing.T) {
	s, _ := Open(t.TempDir())
	// app-api is a shipped builtin.
	if _, err := s.Submit("app-api", sampleMD, "bob", t0()); err == nil {
		t.Error("submitting a builtin name should be refused")
	}
}

func TestSearchFiltersApproved(t *testing.T) {
	s, _ := Open(t.TempDir())
	_, _ = s.Submit("error-audit", sampleMD, "a", t0())
	_, _ = s.Submit("perf-pass", "look at performance", "b", t0())
	_, _ = s.Moderate("error-audit", true, "", t0())
	_, _ = s.Moderate("perf-pass", true, "", t0())
	hits, _ := s.List(StatusApproved, "api")
	if len(hits) != 1 || hits[0].Slug != "error-audit" {
		t.Errorf("search 'api' = %v, want [error-audit]", slugs(hits))
	}
}

// --- HTTP handler ---------------------------------------------------------

func TestHandlerFullLoop(t *testing.T) {
	s, _ := Open(t.TempDir())
	h := Handler(s, "admin-secret", 100, false, nil)

	// Public submit.
	body, _ := json.Marshal(map[string]string{"name": "error-audit", "raw": sampleMD, "submitter": "alice"})
	rec := do(h, "POST", "/v1/recipes", "", body)
	if rec.Code != http.StatusCreated {
		t.Fatalf("submit code = %d, want 201: %s", rec.Code, rec.Body)
	}

	// Not in the public list yet.
	rec = do(h, "GET", "/v1/recipes", "", nil)
	if !strings.Contains(rec.Body.String(), `"count":0`) {
		t.Errorf("pending leaked into public list: %s", rec.Body)
	}

	// Queue requires admin.
	if do(h, "GET", "/v1/queue", "", nil).Code != http.StatusUnauthorized {
		t.Error("queue without admin should be 401")
	}
	rec = do(h, "GET", "/v1/queue", "admin-secret", nil)
	if !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Errorf("admin queue = %s", rec.Body)
	}

	// Moderate requires admin; wrong token rejected.
	if do(h, "POST", "/v1/recipes/error-audit/moderate", "wrong", []byte(`{"approve":true}`)).Code != http.StatusUnauthorized {
		t.Error("moderate with a bad token should be 401")
	}
	if do(h, "POST", "/v1/recipes/error-audit/moderate", "admin-secret", []byte(`{"approve":true}`)).Code != http.StatusOK {
		t.Fatal("moderate approve failed")
	}

	// Now public + installable.
	rec = do(h, "GET", "/v1/recipes", "", nil)
	if !strings.Contains(rec.Body.String(), `"count":1`) {
		t.Errorf("approved not public: %s", rec.Body)
	}
	rec = do(h, "GET", "/v1/recipes/error-audit/install", "", nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Audit errors") {
		t.Fatalf("install = %d %s", rec.Code, rec.Body)
	}
}

// TestSubmitGitHubVerifiedIdentity: a submit bearing a GitHub token gets a
// server-derived verified login; a bad token 401s; no token stays self-claimed.
func TestSubmitGitHubVerifiedIdentity(t *testing.T) {
	s, _ := Open(t.TempDir())
	verify := func(_ context.Context, tok string) (string, error) {
		if tok == "good-token" {
			return "octocat", nil
		}
		return "", fmt.Errorf("bad token")
	}
	h := Handler(s, "admin-secret", 100, false, verify)
	body := func(name string) []byte {
		b, _ := json.Marshal(map[string]string{"name": name, "raw": sampleMD, "submitter": "self-claimed"})
		return b
	}

	// Verified: the server IGNORES the claimed submitter and uses the GitHub login.
	rec := do(h, "POST", "/v1/recipes", "good-token", body("verified-one"))
	if rec.Code != http.StatusCreated ||
		!strings.Contains(rec.Body.String(), `"submitter":"octocat"`) ||
		!strings.Contains(rec.Body.String(), `"submitter_verified":true`) {
		t.Errorf("verified submit should carry the GitHub login + flag: %d %s", rec.Code, rec.Body)
	}
	// Invalid token: a failed auth attempt is a 401, not a silent downgrade.
	if rec := do(h, "POST", "/v1/recipes", "bad-token", body("nope")); rec.Code != http.StatusUnauthorized {
		t.Errorf("invalid github token should 401, got %d", rec.Code)
	}
	// No token: anonymous self-claimed submission (unverified).
	rec = do(h, "POST", "/v1/recipes", "", body("anon-one"))
	if rec.Code != http.StatusCreated ||
		!strings.Contains(rec.Body.String(), `"submitter":"self-claimed"`) ||
		strings.Contains(rec.Body.String(), `"submitter_verified":true`) {
		t.Errorf("anonymous submit should stay self-claimed + unverified: %d %s", rec.Code, rec.Body)
	}
}

// TestCORSHeaders: the gallery fetches cross-origin, so public reads carry
// Access-Control-Allow-Origin and OPTIONS preflight returns 204.
func TestCORSHeaders(t *testing.T) {
	s, _ := Open(t.TempDir())
	h := Handler(s, "", 100, false, nil)
	rec := do(h, "GET", "/v1/recipes", "", nil)
	if rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Errorf("missing CORS header on GET: %v", rec.Header())
	}
	if pre := do(h, "OPTIONS", "/v1/recipes", "", nil); pre.Code != http.StatusNoContent {
		t.Errorf("OPTIONS preflight = %d, want 204", pre.Code)
	}
}

func do(h http.Handler, method, path, bearer string, body []byte) *httptest.ResponseRecorder {
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(method, path, bytes.NewReader(body))
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if bearer != "" {
		r.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestClientIPTrustProxy(t *testing.T) {
	mk := func(remote, fly, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if fly != "" {
			r.Header.Set("Fly-Client-IP", fly)
		}
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	// Default: RemoteAddr wins, headers ignored (not spoofable).
	if got := clientIP(mk("9.9.9.9:1234", "1.2.3.4", "5.6.7.8"), false); got != "9.9.9.9" {
		t.Errorf("untrusted clientIP = %q, want 9.9.9.9 (headers must be ignored)", got)
	}
	// Trusted: an authoritative edge header wins; else the RIGHTMOST XFF entry
	// (the IP the single trusted appending proxy observed; leftmost is spoofable).
	if got := clientIP(mk("10.0.0.1:1", "1.2.3.4", "9.9.9.9, 8.8.8.8"), true); got != "1.2.3.4" {
		t.Errorf("trusted clientIP = %q, want 1.2.3.4 (Fly-Client-IP)", got)
	}
	if got := clientIP(mk("10.0.0.1:1", "", "9.9.9.9, 8.8.8.8"), true); got != "8.8.8.8" {
		t.Errorf("trusted XFF clientIP = %q, want 8.8.8.8 (rightmost, not spoofable leftmost)", got)
	}
	// Cloudflare's CF-Connecting-IP is authoritative and preferred.
	cf := mk("10.0.0.1:1", "", "9.9.9.9")
	cf.Header.Set("CF-Connecting-IP", "203.0.113.7")
	if got := clientIP(cf, true); got != "203.0.113.7" {
		t.Errorf("trusted clientIP = %q, want 203.0.113.7 (CF-Connecting-IP)", got)
	}
}

func TestLimiterBucketMapIsBounded(t *testing.T) {
	// Review finding: the per-IP map must not grow without bound (memory DoS).
	l := &limiter{perMin: 30, buckets: map[string]*bucket{}}
	for i := 0; i < limiterMaxBuckets*3; i++ {
		l.allow("10." + strconv.Itoa(i/65536%256) + "." + strconv.Itoa(i/256%256) + "." + strconv.Itoa(i%256))
	}
	if len(l.buckets) > limiterMaxBuckets {
		t.Errorf("bucket map grew to %d, must stay <= %d", len(l.buckets), limiterMaxBuckets)
	}
}

func slugs(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Slug
	}
	return out
}
