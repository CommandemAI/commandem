package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestSlackFormatMessage verifies the message text for attention events.
func TestSlackFormatMessage(t *testing.T) {
	msg := slackFormatMessage("api-server", "checks failing")
	if !strings.Contains(msg, "api-server") {
		t.Errorf("expected project name in message, got %q", msg)
	}
	if !strings.Contains(msg, "needs attention") {
		t.Errorf("expected 'needs attention' in message, got %q", msg)
	}
	if !strings.Contains(msg, "checks failing") {
		t.Errorf("expected reason in message, got %q", msg)
	}
}

// TestSlackFormatMessage_Structure verifies the exact format.
func TestSlackFormatMessage_Structure(t *testing.T) {
	msg := slackFormatMessage("polaris", "investigate failing checks")
	want := "Polaris: polaris needs attention (investigate failing checks)"
	if msg != want {
		t.Errorf("got %q, want %q", msg, want)
	}
}

// TestSlackPost_Success verifies slackPost sends correct JSON to the
// webhook endpoint.
func TestSlackPost_Success(t *testing.T) {
	var gotBody string
	var gotContentType string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotContentType = r.Header.Get("Content-Type")
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	err := slackPost(srv.URL, "hello from polaris")
	if err != nil {
		t.Fatalf("slackPost returned error: %v", err)
	}
	if gotContentType != "application/json" {
		t.Errorf("content-type = %q, want application/json", gotContentType)
	}
	if !strings.Contains(gotBody, `"text"`) {
		t.Errorf("body missing text field: %q", gotBody)
	}
	if !strings.Contains(gotBody, "hello from polaris") {
		t.Errorf("body missing message: %q", gotBody)
	}
}

// TestSlackPost_HTTPError verifies slackPost returns an error on non-2xx.
func TestSlackPost_HTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	err := slackPost(srv.URL, "test")
	if err == nil {
		t.Fatal("expected error on 403, got nil")
	}
	if !strings.Contains(err.Error(), "403") {
		t.Errorf("error should mention 403, got %v", err)
	}
}

// TestSlackPost_InvalidURL verifies slackPost handles bad URLs.
func TestSlackPost_InvalidURL(t *testing.T) {
	err := slackPost("http://127.0.0.1:0/nonexistent", "test")
	if err == nil {
		t.Fatal("expected error for unreachable URL, got nil")
	}
}

// TestResolveSlackWebhookURL_FlagPrecedence verifies flag beats env.
func TestResolveSlackWebhookURL_FlagPrecedence(t *testing.T) {
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "https://env-url")
	got := resolveSlackWebhookURL("https://flag-url")
	if got != "https://flag-url" {
		t.Errorf("expected flag value, got %q", got)
	}
}

// TestResolveSlackWebhookURL_EnvFallback verifies env is used when
// flag is empty.
func TestResolveSlackWebhookURL_EnvFallback(t *testing.T) {
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "https://env-url")
	got := resolveSlackWebhookURL("")
	if got != "https://env-url" {
		t.Errorf("expected env value, got %q", got)
	}
}

// TestResolveSlackWebhookURL_Empty verifies empty when neither set.
func TestResolveSlackWebhookURL_Empty(t *testing.T) {
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "")
	got := resolveSlackWebhookURL("")
	if got != "" {
		t.Errorf("expected empty, got %q", got)
	}
}
