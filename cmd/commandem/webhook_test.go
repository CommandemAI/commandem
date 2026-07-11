package main

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func signPayload(secret, body string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(body))
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func TestWebhookValidSignature(t *testing.T) {
	secret := "test-secret-123"
	remoteMap := map[string]string{
		"example-org/private-repo": "polaris",
	}
	handler := webhookHandler(secret, remoteMap)

	body := `{"repository":{"full_name":"example-org/private-repo"}}`
	sig := signPayload(secret, body)

	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", sig)
	req.Header.Set("X-GitHub-Event", "push")
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	resp := w.Body.String()
	if !strings.Contains(resp, `"ok":true`) {
		t.Errorf("expected ok:true in response, got %s", resp)
	}
	if !strings.Contains(resp, `"project":"polaris"`) {
		t.Errorf("expected project:polaris in response, got %s", resp)
	}
}

func TestWebhookInvalidSignature(t *testing.T) {
	secret := "test-secret-123"
	remoteMap := map[string]string{}
	handler := webhookHandler(secret, remoteMap)

	body := `{"repository":{"full_name":"example-org/private-repo"}}`
	badSig := signPayload("wrong-secret", body)

	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", badSig)
	req.Header.Set("X-GitHub-Event", "push")
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "invalid signature") {
		t.Errorf("expected 'invalid signature' in body, got %s", w.Body.String())
	}
}

func TestWebhookMissingSignature(t *testing.T) {
	secret := "test-secret-123"
	remoteMap := map[string]string{}
	handler := webhookHandler(secret, remoteMap)

	body := `{"repository":{"full_name":"example-org/private-repo"}}`

	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	// No X-Hub-Signature-256 header.
	req.Header.Set("X-GitHub-Event", "push")
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", w.Code)
	}
}

func TestWebhookParsesRepoName(t *testing.T) {
	body := `{"repository":{"full_name":"Org/my-repo"},"ref":"refs/heads/main"}`
	got := extractRepoFullName([]byte(body))
	if got != "Org/my-repo" {
		t.Errorf("expected 'Org/my-repo', got %q", got)
	}
}

func TestWebhookUnmatchedRepo(t *testing.T) {
	secret := "test-secret-123"
	remoteMap := map[string]string{
		"example-org/private-repo": "polaris",
	}
	handler := webhookHandler(secret, remoteMap)

	body := `{"repository":{"full_name":"SomeOrg/other-repo"}}`
	sig := signPayload(secret, body)

	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", sig)
	req.Header.Set("X-GitHub-Event", "push")
	w := httptest.NewRecorder()

	handler(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	resp := w.Body.String()
	if !strings.Contains(resp, `"ok":true`) {
		t.Errorf("expected ok:true in response, got %s", resp)
	}
	if !strings.Contains(resp, `"project":null`) {
		t.Errorf("expected project:null in response, got %s", resp)
	}
}

func TestExtractRepoSlug(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"git@github.com:example-org/private-repo.git", "example-org/private-repo"},
		{"https://github.com/example-org/private-repo.git", "example-org/private-repo"},
		{"https://github.com/example-org/private-repo", "example-org/private-repo"},
		{"http://github.com/Org/repo.git", "Org/repo"},
		{"", ""},
	}
	for _, tt := range tests {
		got := extractRepoSlug(tt.url)
		if got != tt.want {
			t.Errorf("extractRepoSlug(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}
