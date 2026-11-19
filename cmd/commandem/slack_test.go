package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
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
	want := "Commandem: polaris needs attention (investigate failing checks)"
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
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "https://env.example/hook")
	got, err := resolveSlackWebhookURL("https://flag.example/hook", "")
	if err != nil || got != "https://flag.example/hook" {
		t.Errorf("expected flag value, got %q, %v", got, err)
	}
}

// TestResolveSlackWebhookURL_EnvFallback verifies env is used when
// flag is empty.
func TestResolveSlackWebhookURL_EnvFallback(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "https://env.example/hook")
	got, err := resolveSlackWebhookURL("", "")
	if err != nil || got != "https://env.example/hook" {
		t.Errorf("expected env value, got %q, %v", got, err)
	}
}

// TestResolveSlackWebhookURL_Empty verifies empty when nothing is set.
func TestResolveSlackWebhookURL_Empty(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "")
	got, err := resolveSlackWebhookURL("", "")
	if err != nil || got != "" {
		t.Errorf("expected empty, got %q, %v", got, err)
	}
}

// TestResolveSlackWebhookURL_RejectsHTTP pins the https requirement: a
// plaintext http webhook would send the bearer secret in the clear. The
// error must not echo the URL.
func TestResolveSlackWebhookURL_RejectsHTTP(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	_, err := resolveSlackWebhookURL("http://hooks.example/T000/SECRETPART", "")
	if err == nil {
		t.Fatal("http webhook URL accepted")
	}
	if strings.Contains(err.Error(), "SECRETPART") {
		t.Errorf("error echoes the secret URL: %v", err)
	}
}

// TestResolveSlackWebhookURL_FileFlagAndPref covers the two non-argv
// sources: --webhook-file, and the slack_webhook_url preference holding a
// file: reference (what `prefs slack_webhook_url <URL>` records).
func TestResolveSlackWebhookURL_FileFlagAndPref(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "")
	const url = "https://hooks.example/T000/B000/XYZ"
	path, err := support.WriteSlackWebhookSecret(url)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := resolveSlackWebhookURL("", path); err != nil || got != url {
		t.Fatalf("--webhook-file: got %q, %v", got, err)
	}
	if err := support.MutatePreferences(func(p *support.Preferences) error {
		p.SlackWebhookURL = "file:" + path
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveSlackWebhookURL("", ""); err != nil || got != url {
		t.Fatalf("pref file ref: got %q, %v", got, err)
	}
}

// TestSlackInstallArgs_NoURLAndSecretFile0600 pins the P2 fix: the installed
// job's argv (which becomes the 0644 plist and shows in `ps`) must carry a
// file path, never the webhook URL, and that file must be owner-only.
func TestSlackInstallArgs_NoURLAndSecretFile0600(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	const url = "https://hooks.example/T000/B000/SECRETTOKEN"
	args, path, err := slackInstallArgs(url, "", 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(args, " ")
	if strings.Contains(joined, "SECRETTOKEN") || strings.Contains(joined, "hooks.example") {
		t.Fatalf("install args contain the webhook URL: %v", args)
	}
	if !strings.Contains(joined, "--webhook-file "+path) {
		t.Fatalf("install args lack --webhook-file %s: %v", path, args)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("secret file mode = %v, want 0600", fi.Mode().Perm())
	}
	data, _ := os.ReadFile(path)
	if strings.TrimSpace(string(data)) != url {
		t.Errorf("secret file content = %q", data)
	}
}
