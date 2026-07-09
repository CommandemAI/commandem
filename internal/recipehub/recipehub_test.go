package recipehub

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
	h := Handler(s, "admin-secret", 100)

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

func slugs(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Slug
	}
	return out
}
