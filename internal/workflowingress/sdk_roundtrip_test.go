package workflowingress

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/sdk/workflow"
)

// roundTripTarget is the server the SDK talks to. By default it is the real
// handler behind httptest.NewServer. Setting COMMANDEM_ROUNDTRIP_URL,
// COMMANDEM_ROUNDTRIP_KEY (the source HMAC key) and COMMANDEM_ROUNDTRIP_OPERATOR
// points the same checks at an external gateway, which is how the parity smoke
// is run against an older build to prove it can fail.
func roundTripTarget(t *testing.T, mutate func(*Config)) (url, source string, key, operator []byte) {
	t.Helper()
	if external := os.Getenv("COMMANDEM_ROUNDTRIP_URL"); external != "" {
		return external, "website", []byte(os.Getenv("COMMANDEM_ROUNDTRIP_KEY")), []byte(os.Getenv("COMMANDEM_ROUNDTRIP_OPERATOR"))
	}
	c := hardeningConfig(t)
	if mutate != nil {
		mutate(&c)
	}
	h, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	return server.URL, c.Source, c.Secret, c.OperatorToken
}

func pendingReviews(t *testing.T, base string, operator []byte) []reviewRow {
	t.Helper()
	r, _ := http.NewRequest(http.MethodGet, base+"/v1/reviews/pending", nil)
	r.Header.Set("Authorization", "Bearer "+string(operator))
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("operator list: HTTP %d, want 200", resp.StatusCode)
	}
	var page reviewPage
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil {
		t.Fatal(err)
	}
	return page.Reviews
}

// The SDK's receipt, exact-retry and changed-bytes cases, against the real
// handler over a real socket, then the operator sees exactly one pending review.
func TestSDKRoundTripReceiptRetryAndConflict(t *testing.T) {
	base, source, key, operator := roundTripTarget(t, nil)
	client, err := workflow.NewClient(base, source, key, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first, err := client.SubmitFeedback(ctx, "roundtrip-one", "private fixture")
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if first.ID == "" || first.Status != "pending_review" || first.SchemaVersion != 1 {
		t.Fatalf("receipt %+v", first)
	}
	again, err := client.SubmitFeedback(ctx, "roundtrip-one", "private fixture")
	if err != nil || again != first {
		t.Fatalf("exact retry = %+v, %v; want the same receipt %+v", again, err, first)
	}
	_, err = client.SubmitFeedback(ctx, "roundtrip-one", "changed bytes")
	var httpErr *workflow.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusConflict {
		t.Fatalf("changed bytes: %v, want HTTP 409", err)
	}
	rows := pendingReviews(t, base, operator)
	if len(rows) != 1 || rows[0].ID != first.ID {
		t.Fatalf("pending reviews %+v, want only receipt %s", rows, first.ID)
	}
}

// A key the server does not hold is refused by the real signature check, not
// by a fixture.
func TestSDKRoundTripWrongKeyIsRefused(t *testing.T) {
	base, source, key, _ := roundTripTarget(t, nil)
	client, err := workflow.NewClient(base, source, bytes.Repeat([]byte{'x'}, len(key)+1), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SubmitFeedback(context.Background(), "roundtrip-bad", "private fixture")
	var httpErr *workflow.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusUnauthorized {
		t.Fatalf("wrong key: %v, want HTTP 401", err)
	}
}

// Limits reach the SDK caller as typed errors.
func TestSDKRoundTripLimitsSurfaceAsHTTPErrors(t *testing.T) {
	if os.Getenv("COMMANDEM_ROUNDTRIP_URL") != "" {
		t.Skip("limits are configured in-process")
	}
	base, source, key, _ := roundTripTarget(t, func(c *Config) { c.RateLimit = 2; c.MaxRecords = 5 })
	client, _ := workflow.NewClient(base, source, key, nil)
	ctx := context.Background()
	for _, id := range []string{"limit-a", "limit-b"} {
		if _, err := client.SubmitFeedback(ctx, id, "private fixture"); err != nil {
			t.Fatalf("%s: %v", id, err)
		}
	}
	_, err := client.SubmitFeedback(ctx, "limit-c", "private fixture")
	var httpErr *workflow.HTTPError
	if !errors.As(err, &httpErr) || httpErr.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("past rate limit: %v, want HTTP 429", err)
	}
}

// The SDK must build in an empty module that has no access to this repository:
// stdlib only, no internal/ import. The copy is built for real, not just scanned.
func TestSDKBuildsInAnEmptyModule(t *testing.T) {
	if testing.Short() {
		t.Skip("spawns go build")
	}
	src, err := os.ReadFile(filepath.Join("..", "..", "sdk", "workflow", "client.go"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "workflow"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string][]byte{
		"go.mod":             []byte("module emptyprobe\n\ngo 1.26\n"),
		"workflow/client.go": src,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("go", "build", "./...")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod", "GOPROXY=off", "GOTOOLCHAIN=local")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("SDK does not build in an empty module: %v\n%s", err, out)
	}
}
