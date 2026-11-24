package workflow_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/CommandemAI/commandem/sdk/workflow"
)

const key = "fixture-key-with-at-least-32-bytes"

func TestSubmitFeedbackWireContract(t *testing.T) {
	const expected = `{"schema_version":1,"id":"trial-1","source":"fixture-site","type":"feedback","payload":{"message":"A sample report"}}`
	const changed = `{"schema_version":1,"id":"trial-1","source":"fixture-site","type":"feedback","payload":{"message":"A changed report"}}`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.RequestURI() != "/v1/events" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected request: %s %s (%s)", r.Method, r.URL, r.Header.Get("Content-Type"))
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read fixture body: %v", err)
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		mac := hmac.New(sha256.New, []byte(key))
		mac.Write(body)
		if r.Header.Get("X-Commandem-Signature") != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
			http.Error(w, "invalid signature", http.StatusUnauthorized)
			return
		}
		switch string(body) {
		case expected:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, `{"schema_version":1,"receipt_id":"test-receipt","status":"pending_review","extra":true}`)
		case changed:
			http.Error(w, "event ID already used for another payload", http.StatusConflict)
		default:
			t.Errorf("unexpected signed wire body: %s", body)
			http.Error(w, "invalid feedback event", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	inputKey := []byte(key)
	client, err := workflow.NewClient(server.URL, "fixture-site", inputKey, nil)
	if err != nil {
		t.Fatal(err)
	}
	clear(inputKey)
	for range 2 {
		receipt, err := client.SubmitFeedback(t.Context(), "trial-1", "A sample report")
		if err != nil || receipt != (workflow.Receipt{SchemaVersion: 1, ID: "test-receipt", Status: "pending_review"}) {
			t.Fatalf("receipt = %+v, err = %v", receipt, err)
		}
	}
	_, err = client.SubmitFeedback(t.Context(), "trial-1", "A changed report")
	var status *workflow.HTTPError
	if !errors.As(err, &status) || status.StatusCode != http.StatusConflict {
		t.Fatalf("conflict = %v", err)
	}
}

func TestSubmitFeedbackRefusesRedirect(t *testing.T) {
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("signed request followed a redirect")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()

	client, err := workflow.NewClient(server.URL, "fixture-site", []byte(key), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SubmitFeedback(t.Context(), "trial-1", "sample")
	var status *workflow.HTTPError
	if !errors.As(err, &status) || status.StatusCode != http.StatusTemporaryRedirect {
		t.Fatalf("redirect = %v", err)
	}
}

func TestSubmitFeedbackValidation(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("invalid input sent a request")
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()
	client, err := workflow.NewClient(server.URL, "fixture-site", []byte(key), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, message string }{
		{"space id", "sample"}, {"trial-1", " "}, {"trial-1", strings.Repeat("<", 32<<10)},
	} {
		if _, err := client.SubmitFeedback(t.Context(), tc.id, tc.message); err == nil {
			t.Fatalf("invalid feedback with id %q accepted", tc.id)
		}
	}
	for _, insecure := range []string{"http://example.invalid", "https://user:secret@example.invalid", "https://example.invalid?key=secret"} {
		if _, err := workflow.NewClient(insecure, "fixture-site", []byte(key), nil); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("bad configuration not safely rejected: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := client.SubmitFeedback(ctx, "trial-1", "sample"); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled send = %v", err)
	}
}

func TestSubmitFeedbackRejectsBadReceipt(t *testing.T) {
	for _, body := range []string{
		`{"schema_version":2,"receipt_id":"test-receipt","status":"pending_review"}`,
		`{"schema_version":1,"status":"pending_review"}`,
		`{"schema_version":1,"receipt_id":"test-receipt","status":"pending_review"}` + strings.Repeat(" ", 32<<10),
		`{"schema_version":1,"receipt_id":"test-receipt","status":"pending_review"} {}`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusAccepted)
			fmt.Fprint(w, body)
		}))
		client, err := workflow.NewClient(server.URL, "fixture-site", []byte(key), nil)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		_, err = client.SubmitFeedback(t.Context(), "trial-1", "sample")
		server.Close()
		if err == nil {
			t.Fatal("invalid receipt accepted")
		}
	}
}

type wireVectors struct {
	SignatureHeader  string   `json:"signature_header"`
	Path             string   `json:"path"`
	ContentType      string   `json:"content_type"`
	Key              string   `json:"key"`
	RejectedIDs      []string `json:"rejected_ids"`
	RejectedBaseURLs []string `json:"rejected_base_urls"`
	AcceptedBaseURLs []string `json:"accepted_base_urls"`
	Cases            []struct {
		Name, Source, ID, Message, Body, Signature string
	} `json:"cases"`
}

func loadVectors(t *testing.T) wireVectors {
	t.Helper()
	data, err := os.ReadFile("testdata/wire-vectors.json")
	if err != nil {
		t.Fatal(err)
	}
	var v wireVectors
	if err := json.Unmarshal(data, &v); err != nil || len(v.Cases) == 0 {
		t.Fatalf("vectors: %v", err)
	}
	return v
}

func TestWireVectors(t *testing.T) {
	v := loadVectors(t)
	for _, tc := range v.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			var gotBody, gotSig, gotPath, gotType string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				b, _ := io.ReadAll(r.Body)
				gotBody, gotSig, gotPath, gotType = string(b), r.Header.Get(v.SignatureHeader), r.URL.Path, r.Header.Get("Content-Type")
				w.WriteHeader(http.StatusAccepted)
				fmt.Fprint(w, `{"schema_version":1,"receipt_id":"r","status":"pending_review"}`)
			}))
			defer server.Close()
			client, err := workflow.NewClient(server.URL, tc.Source, []byte(v.Key), nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := client.SubmitFeedback(t.Context(), tc.ID, tc.Message); err != nil {
				t.Fatal(err)
			}
			if gotBody != tc.Body || gotSig != tc.Signature || gotPath != v.Path || gotType != v.ContentType {
				t.Fatalf("wire mismatch:\nbody %s\nwant %s\nsig %s want %s\npath %s type %s", gotBody, tc.Body, gotSig, tc.Signature, gotPath, gotType)
			}
		})
	}
}

func TestVectorInputRules(t *testing.T) {
	v := loadVectors(t)
	for _, u := range v.RejectedBaseURLs {
		if _, err := workflow.NewClient(u, "fixture-site", []byte(v.Key), nil); err == nil {
			t.Errorf("base URL %q accepted", u)
		}
	}
	for _, u := range v.AcceptedBaseURLs {
		if _, err := workflow.NewClient(u, "fixture-site", []byte(v.Key), nil); err != nil {
			t.Errorf("base URL %q rejected: %v", u, err)
		}
	}
	for _, id := range v.RejectedIDs {
		if _, err := workflow.NewClient("https://example.invalid", id, []byte(v.Key), nil); err == nil {
			t.Errorf("source %q accepted", id)
		}
	}
}

// fakeGateway implements the documented idempotency contract: the same ID and
// body returns the original receipt, the same ID with a different body is 409.
func fakeGateway(t *testing.T, hits *int) *httptest.Server {
	seen := map[string]struct{ body, receipt string }{}
	var mu sync.Mutex
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var e struct{ ID string }
		_ = json.Unmarshal(b, &e)
		mu.Lock()
		defer mu.Unlock()
		*hits++
		prior, ok := seen[e.ID]
		if !ok {
			prior = struct{ body, receipt string }{string(b), fmt.Sprintf("receipt-%d", len(seen)+1)}
			seen[e.ID] = prior
		}
		if prior.body != string(b) {
			http.Error(w, "conflict", http.StatusConflict)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		fmt.Fprintf(w, `{"schema_version":1,"receipt_id":%q,"status":"pending_review"}`, prior.receipt)
	}))
}

func TestIdempotentResubmitAndConflict(t *testing.T) {
	var hits int
	server := fakeGateway(t, &hits)
	defer server.Close()
	client, err := workflow.NewClient(server.URL, "fixture-site", []byte(key), nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := client.SubmitFeedback(t.Context(), "evt-1", "same")
	if err != nil {
		t.Fatal(err)
	}
	if other, err := client.SubmitFeedback(t.Context(), "evt-2", "other"); err != nil || other.ID == first.ID {
		t.Fatalf("distinct event shared a receipt: %+v %v", other, err)
	}
	again, err := client.SubmitFeedback(t.Context(), "evt-1", "same")
	if err != nil || again != first {
		t.Fatalf("resubmit = %+v, %v; want %+v", again, err, first)
	}
	_, err = client.SubmitFeedback(t.Context(), "evt-1", "different")
	var status *workflow.HTTPError
	if !errors.As(err, &status) || status.StatusCode != http.StatusConflict {
		t.Fatalf("conflict = %v", err)
	}
	if hits != 4 {
		t.Fatalf("hits = %d, want exactly one request per call (no automatic retries)", hits)
	}
}

func TestNoAutomaticRetry(t *testing.T) {
	for _, code := range []int{http.StatusInternalServerError, http.StatusServiceUnavailable, http.StatusTooManyRequests} {
		hits := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			hits++
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(code)
		}))
		client, err := workflow.NewClient(server.URL, "fixture-site", []byte(key), nil)
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.SubmitFeedback(t.Context(), "evt-1", "x")
		server.Close()
		var status *workflow.HTTPError
		if !errors.As(err, &status) || status.StatusCode != code || hits != 1 {
			t.Fatalf("code %d: err=%v hits=%d", code, err, hits)
		}
	}
}

func TestRedirectIsAnErrorNotFollowed(t *testing.T) {
	for _, code := range []int{http.StatusFound, http.StatusMovedPermanently, http.StatusSeeOther} {
		followed := false
		destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			followed = true
			w.WriteHeader(http.StatusAccepted)
		}))
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, destination.URL, code)
		}))
		// A caller-supplied client that would follow redirects must not.
		client, err := workflow.NewClient(server.URL, "fixture-site", []byte(key), &http.Client{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = client.SubmitFeedback(t.Context(), "evt-1", "x")
		server.Close()
		destination.Close()
		var status *workflow.HTTPError
		if followed || !errors.As(err, &status) || status.StatusCode != code {
			t.Fatalf("code %d: followed=%v err=%v", code, followed, err)
		}
	}
}

func TestRefusesPlainHTTPToNonLoopback(t *testing.T) {
	for _, u := range []string{"http://example.com", "http://10.0.0.5:7380", "http://192.168.1.2", "http://localhost:7380", "http://[2001:db8::1]"} {
		if _, err := workflow.NewClient(u, "fixture-site", []byte(key), nil); err == nil {
			t.Errorf("plain HTTP to %q accepted", u)
		}
	}
	for _, u := range []string{"http://127.0.0.1:7380", "http://[::1]:7380", "https://example.com"} {
		if _, err := workflow.NewClient(u, "fixture-site", []byte(key), nil); err != nil {
			t.Errorf("%q rejected: %v", u, err)
		}
	}
}

func TestNeverImportsInternalOrReadsKeysFromEnvOrDisk(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("glob: %v", err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path := strings.Trim(imp.Path.Value, `"`)
			if strings.Contains(path+"/", "/internal/") || strings.HasPrefix(path, "internal/") {
				t.Errorf("%s imports %s", f, path)
			}
			if path == "os" || path == "io/ioutil" || path == "io/fs" {
				t.Errorf("%s imports %s: the SDK must not read environment or disk", f, path)
			}
		}
	}
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.Contains(dep, "commandem/internal/") {
			t.Errorf("transitive dependency on %s", dep)
		}
	}
}

func TestPreviewLabeled(t *testing.T) {
	src, err := os.ReadFile("client.go")
	if err != nil {
		t.Fatal(err)
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "PREVIEW") || !strings.Contains(string(readme), "PREVIEW") ||
		!strings.Contains(string(readme), "loopback") {
		t.Fatal("package comment and README must say PREVIEW and that the server is loopback-only")
	}
}
