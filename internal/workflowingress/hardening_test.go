package workflowingress

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func hardeningConfig(t *testing.T) Config {
	t.Helper()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	return Config{Dir: filepath.Join(t.TempDir(), "state"), Source: "website", Project: "fixture-project",
		Workflow: "intake@1", Secret: bytes.Repeat([]byte("k"), 32),
		OperatorToken: []byte("fixture-operator-key-000000000000")}
}

func postEvent(h http.Handler, c Config, id string) *httptest.ResponseRecorder {
	body := fmt.Sprintf(`{"schema_version":1,"id":%q,"source":%q,"type":"feedback","payload":{"message":"private fixture"}}`, id, c.Source)
	r := httptest.NewRequest(http.MethodPost, "/v1/events", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	mac := hmac.New(sha256.New, c.Secret)
	io.WriteString(mac, body)
	r.Header.Set("X-Commandem-Signature", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func listReviews(h http.Handler, c Config) (int, []reviewRow) {
	r := httptest.NewRequest(http.MethodGet, "/v1/reviews/pending", nil)
	r.Header.Set("Authorization", "Bearer "+string(c.OperatorToken))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var page reviewPage
	json.Unmarshal(w.Body.Bytes(), &page)
	return w.Code, page.Reviews
}

// B1: one bad record must not fail the list or block its event ID forever.
func TestCorruptRecordIsQuarantined(t *testing.T) {
	c := hardeningConfig(t)
	h, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if w := postEvent(h, c, "good"); w.Code != 202 {
		t.Fatalf("stage good: %d", w.Code)
	}
	if w := postEvent(h, c, "bad"); w.Code != 202 {
		t.Fatalf("stage bad: %d", w.Code)
	}
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	if len(files) != 2 {
		t.Fatalf("want 2 records, got %d", len(files))
	}
	bad := files[0]
	data, _ := os.ReadFile(bad)
	if err := os.WriteFile(bad, data[:len(data)/2], 0o600); err != nil { // truncated
		t.Fatal(err)
	}
	code, rows := listReviews(h, c)
	if code != 200 || len(rows) != 1 {
		t.Fatalf("list with one corrupt record: status %d rows %d, want 200 and 1", code, len(rows))
	}
	if _, err := os.Stat(bad + ".corrupt"); err != nil {
		t.Fatalf("corrupt record was not quarantined: %v", err)
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("corrupt record still in place")
	}
	// The event ID whose record was corrupt is not poisoned: a retry stages it again.
	for _, id := range []string{"good", "bad"} {
		if w := postEvent(h, c, id); w.Code != 202 {
			t.Fatalf("retry %s after quarantine: %d %s", id, w.Code, w.Body)
		}
	}
}

func TestCorruptRecordBlocksNothingOnRetry(t *testing.T) {
	c := hardeningConfig(t)
	h, _ := New(c)
	postEvent(h, c, "one")
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	os.WriteFile(files[0], []byte("{not json"), 0o600)
	if w := postEvent(h, c, "one"); w.Code != 202 {
		t.Fatalf("retry over corrupt record: %d, want 202", w.Code)
	}
	if _, err := os.Stat(files[0] + ".corrupt"); err != nil {
		t.Fatalf("not quarantined: %v", err)
	}
}

// B2: a burst past the per-source limit gets 429; past the cap gets 507 and writes nothing.
func TestRateLimitPerSource(t *testing.T) {
	c := hardeningConfig(t)
	c.RateLimit = 3
	h, _ := New(c)
	for i := 0; i < 3; i++ {
		if w := postEvent(h, c, fmt.Sprintf("e%d", i)); w.Code != 202 {
			t.Fatalf("event %d: %d", i, w.Code)
		}
	}
	w := postEvent(h, c, "e3")
	if w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") == "" {
		t.Fatalf("burst past limit: %d retry-after=%q, want 429 with Retry-After", w.Code, w.Header().Get("Retry-After"))
	}
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	if len(files) != 3 {
		t.Fatalf("limited request wrote a record: %d files", len(files))
	}
}

func TestRecordCap(t *testing.T) {
	c := hardeningConfig(t)
	c.MaxRecords = 2
	h, _ := New(c)
	for i := 0; i < 2; i++ {
		if w := postEvent(h, c, fmt.Sprintf("e%d", i)); w.Code != 202 {
			t.Fatalf("event %d: %d", i, w.Code)
		}
	}
	w := postEvent(h, c, "e2")
	if w.Code != http.StatusInsufficientStorage || !strings.Contains(w.Body.String(), "full") {
		t.Fatalf("record past cap: %d %q, want 507 saying the store is full", w.Code, w.Body)
	}
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	if len(files) != 2 {
		t.Fatalf("refused record was written: %d files", len(files))
	}
	// An exact retry of a stored event still returns its receipt when full.
	if w := postEvent(h, c, "e0"); w.Code != 202 {
		t.Fatalf("exact retry when full: %d", w.Code)
	}
}

// B5: records carry received_at; records written before it existed still list.
func TestReceivedAt(t *testing.T) {
	c := hardeningConfig(t)
	h, _ := New(c)
	postEvent(h, c, "new")
	files, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	var stored map[string]any
	data, _ := os.ReadFile(files[0])
	json.Unmarshal(data, &stored)
	at, _ := stored["received_at"].(string)
	if at == "" || !strings.HasSuffix(at, "Z") {
		t.Fatalf("stored record lacks a UTC received_at: %q", at)
	}
	delete(stored, "received_at")
	old, _ := json.Marshal(stored)
	os.WriteFile(files[0], old, 0o600)
	if code, rows := listReviews(h, c); code != 200 || len(rows) != 1 {
		t.Fatalf("old record without received_at: %d rows %d", code, len(rows))
	}
}

func signBody(key []byte, body string) string {
	mac := hmac.New(sha256.New, key)
	io.WriteString(mac, body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}
