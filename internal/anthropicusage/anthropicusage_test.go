package anthropicusage

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// These endpoints need an Admin API key from a Claude Console organization,
// which this machine does not have (subscription auth only). So the contract is
// pinned against a FAKE server built from the documented response shapes. That
// is a real limit and it is stated in the package docs: the wire shape is
// asserted, a live round-trip is not.
func fake(t *testing.T, path string, body any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// The three headers the docs require on every call.
		if r.Header.Get("anthropic-version") == "" || r.Header.Get("x-api-key") == "" {
			t.Errorf("missing required headers: %v", r.Header)
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return &Client{BaseURL: srv.URL, Key: "sk-ant-admin01-test", HTTP: srv.Client()}
}

func TestUsageSumsBucketsAndModels(t *testing.T) {
	body := map[string]any{"data": []any{
		map[string]any{"starting_at": "2026-09-01T00:00:00Z", "ending_at": "2026-09-02T00:00:00Z",
			"results": []any{
				map[string]any{"uncached_input_tokens": 100, "cache_read_input_tokens": 900,
					"cache_creation_input_tokens": 50, "output_tokens": 25, "model": "claude-opus-5"},
				map[string]any{"uncached_input_tokens": 10, "cache_read_input_tokens": 0,
					"cache_creation_input_tokens": 0, "output_tokens": 5, "model": "claude-haiku-4-5"},
			}},
	}}
	c := fake(t, "/v1/organizations/usage_report/messages", body)
	rep, err := c.Usage(context.Background(), time.Now().Add(-24*time.Hour), time.Now(), "1d")
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Buckets) != 1 {
		t.Fatalf("want 1 bucket, got %d", len(rep.Buckets))
	}
	tot := rep.Totals()
	// Cache reads are ~97% of tokens in practice, so they must be counted as
	// their own column and not folded into input -- the whole point of using
	// ground truth over the flat-rate estimate.
	if tot.CachedInput != 900 {
		t.Errorf("cached input = %d, want 900", tot.CachedInput)
	}
	if tot.UncachedInput != 110 || tot.Output != 30 {
		t.Errorf("uncached=%d output=%d, want 110/30", tot.UncachedInput, tot.Output)
	}
	if tot.Total() != 1090 {
		t.Errorf("total = %d, want 1090", tot.Total())
	}
	if tot.PerModel["claude-opus-5"] != 1075 {
		t.Errorf("per-model opus = %d, want 1075", tot.PerModel["claude-opus-5"])
	}
	// Cost is a SEPARATE endpoint; having usage must never imply a cost of $0.
	if rep.CostUSD != nil {
		t.Error("usage alone must leave CostUSD nil, not zero")
	}
}

// Amounts arrive as decimal STRINGS in cents. An off-by-100 here misreports the
// bill by two orders of magnitude, in the direction that looks reassuring.
func TestCostParsesCentsToDollars(t *testing.T) {
	body := map[string]any{"data": []any{
		map[string]any{"results": []any{
			map[string]any{"amount": "1234.50", "currency": "USD"},
			map[string]any{"amount": "765.50", "currency": "USD"},
		}},
	}}
	c := fake(t, "/v1/organizations/cost_report", body)
	got, err := c.Cost(context.Background(), time.Now().Add(-24*time.Hour), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got != 20.00 {
		t.Errorf("cost = %v, want 20.00 (2000 cents)", got)
	}
}

// A rejected credential is the COMMON case (subscription-only account,
// workspace-scoped key), so the error has to explain rather than print a code.
func TestUnauthorizedExplainsWhatIsActuallyNeeded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, Key: "bad", HTTP: srv.Client()}
	_, err := c.Usage(context.Background(), time.Now().Add(-time.Hour), time.Now(), "1d")
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"Admin API key", "ORGANIZATION", "subscription"} {
		if !contains(err.Error(), want) {
			t.Errorf("error should mention %q: %v", want, err)
		}
	}
}

func TestAvailableIsAQuietSkipWithNoCredential(t *testing.T) {
	t.Setenv("ANTHROPIC_ADMIN_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	if Available() {
		t.Error("no credential must read as unavailable, not as configured")
	}
	t.Setenv("ANTHROPIC_ADMIN_KEY", "sk-ant-admin01-x")
	if !Available() || Credential() != "sk-ant-admin01-x" {
		t.Error("ANTHROPIC_ADMIN_KEY should be picked up first")
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestReportsFollowPaginationAndRefuseIncompletePages(t *testing.T) {
	for _, kind := range []string{"usage", "cost"} {
		for _, mode := range []string{"complete", "missing-cursor", "cycle", "later-failure"} {
			t.Run(kind+"/"+mode, func(t *testing.T) {
				requests := 0
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					requests++
					if requests > 4 {
						http.Error(w, "unbounded pagination", 500)
						return
					}
					if r.URL.Query().Get("starting_at") == "" || r.URL.Query().Get("ending_at") == "" {
						t.Error("span lost")
					}
					if requests > 1 && r.URL.Query().Get("page") != "next" {
						t.Errorf("cursor not delivered: %s", r.URL.RawQuery)
					}
					if requests > 1 && mode == "later-failure" {
						http.Error(w, "synthetic failed page", 503)
						return
					}
					more := requests == 1 || mode == "cycle"
					next := "next"
					if mode == "missing-cursor" {
						next = ""
					}
					if kind == "usage" {
						fmt.Fprintf(w, `{"data":[{"results":[{"model":"fixture","output_tokens":%d}]}],"has_more":%t,"next_page":%q}`, requests*10, more, next)
					} else {
						fmt.Fprintf(w, `{"data":[{"results":[{"amount":%q,"currency":"USD"}]}],"has_more":%t,"next_page":%q}`, fmt.Sprint(requests*100), more, next)
					}
				}))
				defer srv.Close()
				c := &Client{BaseURL: srv.URL, Key: "synthetic", HTTP: srv.Client()}
				var err error
				if kind == "usage" {
					var got *Report
					got, err = c.Usage(context.Background(), time.Now().Add(-24*time.Hour), time.Now(), "1d")
					if mode == "complete" && (err != nil || got == nil || got.Totals().Output != 30 || requests != 2) {
						t.Fatalf("incomplete usage presented: %+v err=%v requests=%d", got, err, requests)
					}
					if mode != "complete" && (err == nil || got != nil) {
						t.Fatalf("bad pagination accepted: %+v %v requests=%d", got, err, requests)
					}
				} else {
					var got float64
					got, err = c.Cost(context.Background(), time.Now().Add(-24*time.Hour), time.Now())
					if mode == "complete" && (err != nil || got != 3 || requests != 2) {
						t.Fatalf("incomplete cost presented: %v err=%v requests=%d", got, err, requests)
					}
					if mode != "complete" && (err == nil || got != 0) {
						t.Fatalf("bad pagination accepted: %v %v requests=%d", got, err, requests)
					}
				}
			})
		}
	}
}
