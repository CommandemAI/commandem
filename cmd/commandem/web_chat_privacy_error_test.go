package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func webPrivacyErrorFixture(t *testing.T, policy string) (string, string) {
	t.Helper()
	root := t.TempDir()
	for _, name := range []string{"project", "state", "receipts", "profile", "bin", "tmp"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal("INVALID fixture: private directory creation failed")
		}
	}
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "state"))
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "state"))
	t.Setenv("COMMANDEM_PRIVACY_RECEIPT_HOME", filepath.Join(root, "receipts"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(root, "profile"))
	t.Setenv("PATH", filepath.Join(root, "bin"))
	// The tripwire provider runs under the macOS Claude chat Seatbelt, which
	// grants the chat's TMPDIR but not the temp HOME. A marker the sandbox
	// would refuse could never fire, so the absent-marker assertions would pass
	// whether or not the provider started. Put it in a granted TMPDIR.
	t.Setenv("TMPDIR", filepath.Join(root, "tmp"))
	marker := filepath.Join(root, "tmp", "provider-started")
	t.Setenv("COMMANDEM_TEST_WEB_PRIVACY_MARKER", marker)
	provider := filepath.Join(root, "bin", "claude-fixture")
	if err := os.WriteFile(provider, []byte("#!/bin/sh\nprintf 'started\\n' > \"$COMMANDEM_TEST_WEB_PRIVACY_MARKER\"\nexit 0\n"), 0700); err != nil {
		t.Fatal("INVALID fixture: provider tripwire creation failed")
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", provider)
	project := filepath.Join(root, "project")
	if _, err := registry.Register(registry.ProjectConfig{Name: "web-privacy-fixture", WorkingDir: project}); err != nil {
		t.Fatal("INVALID fixture: project registration failed")
	}
	if err := os.WriteFile(filepath.Join(project, "commandem.toml"), []byte("name = \"web-privacy-fixture\"\n[privacy]\n"+policy), 0600); err != nil {
		t.Fatal("INVALID fixture: policy write failed")
	}
	return root, marker
}

func webPrivacyErrorRequest(t *testing.T, s *webServer, body string) []map[string]json.RawMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	r := httptest.NewRequest(http.MethodPost, "/api/chat", strings.NewReader(body)).WithContext(ctx)
	r.Header.Set("Authorization", "Bearer test-web-token")
	r.RemoteAddr = "127.0.0.1:50000"
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if ctx.Err() != nil || w.Code != http.StatusOK || w.Header().Get("Content-Type") != "application/x-ndjson" {
		t.Fatal("INVALID fixture: actual chat handler did not finish its NDJSON response naturally")
	}
	var events []map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(w.Body.Bytes()))
	for {
		var event map[string]json.RawMessage
		err := decoder.Decode(&event)
		if errors.Is(err, io.EOF) {
			return events
		}
		if err != nil {
			t.Fatal("INVALID fixture: actual response was not NDJSON")
		}
		events = append(events, event)
	}
}

func webPrivacyErrorString(t *testing.T, object map[string]json.RawMessage, key string) string {
	t.Helper()
	var value string
	if raw, ok := object[key]; ok && json.Unmarshal(raw, &value) != nil {
		t.Errorf("response field %s must be a string", key)
	}
	return value
}

func TestWebChatStartupPrivacyErrorIsWrittenOnceWithoutRawFallback(t *testing.T) {
	for _, tc := range []struct{ name, policy, kind, cause string }{
		{"blocked", "classification = \"restricted\"\n", "blocked", "classification_posture"},
		{"review", "categories = [\"customer_data\"]\n", "review_required", "sensitive_categories"},
		{"check_failed", "classification = \"invalid-web-privacy-classification\"\n", "check_failed", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, marker := webPrivacyErrorFixture(t, tc.policy)
			events := webPrivacyErrorRequest(t, newTestWebServer(t), `{"project":"web-privacy-fixture","message":"WEB_PRIVACY_PROMPT_CANARY","agent":"claude","privacy_mode":"standard"}`)
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Error("startup refusal must not launch the pinned fake provider")
			}
			if len(events) == 0 {
				t.Fatal("STARTUP_PRIVACY_NOT_WRITTEN: actual handler must deliver the typed startup event")
			}
			var issue map[string]json.RawMessage
			if json.Unmarshal(events[0]["privacy"], &issue) != nil {
				t.Fatal("STARTUP_PRIVACY_NOT_WRITTEN: privacy payload must be an object")
			}
			// The exact key set: three core keys, plus only these additive,
			// content-free ones. An extra key (a matched value, say) fails.
			allowed := map[string]bool{"kind": true, "phase": true, "audit_failed": true,
				"occurrence_id": true, "ackable": true, "categories": true,
				"rule_id": true, "rule_source": true, "authorship": true, "cause": true}
			for key := range issue {
				if !allowed[key] {
					t.Errorf("privacy payload carries an unlisted key %q", key)
				}
			}
			for _, core := range []string{"kind", "phase", "audit_failed"} {
				if _, ok := issue[core]; !ok {
					t.Errorf("privacy payload lost its core key %q", core)
				}
			}
			if got := webPrivacyErrorString(t, issue, "cause"); got != tc.cause {
				t.Errorf("privacy payload cause = %q, want %q so the client can name the reason", got, tc.cause)
			}
			if webPrivacyErrorString(t, issue, "kind") != tc.kind || webPrivacyErrorString(t, issue, "phase") != "startup" ||
				string(issue["audit_failed"]) != "false" {
				t.Error("STARTUP_PRIVACY_NOT_WRITTEN: first actual event must carry the exact typed startup decision")
			}
			if len(events) != 1 {
				t.Error("DUPLICATE_PRIVACY_FALLBACK: actual startup privacy event must be the only response event")
			}
			for _, event := range events {
				if webPrivacyErrorString(t, event, "event") != "error" || webPrivacyErrorString(t, event, "message") == "" {
					t.Error("startup must expose an error without inventing hello or ready")
				}
				encoded, err := json.Marshal(event)
				if err != nil {
					t.Fatal("INVALID fixture: observed event re-encoding failed")
				}
				for _, raw := range []string{root, "invalid-web-privacy-classification", "WEB_PRIVACY_PROMPT_CANARY", "classification=", "provider=", "account="} {
					if strings.Contains(string(encoded), raw) {
						t.Error("RAW_PRIVACY_FALLBACK: response reflected raw privacy context")
					}
				}
			}
		})
	}
}

func TestWebChatOrdinaryReturnedErrorRetainsFallback(t *testing.T) {
	_, marker := webPrivacyErrorFixture(t, "classification = \"internal\"\n")
	events := webPrivacyErrorRequest(t, newTestWebServer(t), `{"project":"web-privacy-fixture","message":"ordinary validation opposite","agent":"claude","privacy_mode":"incognito","privacy_ack":true,"incognito":true,"resume":"fixture-session"}`)
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Error("ordinary pre-spawn validation must not launch the fake provider")
	}
	if len(events) != 1 || webPrivacyErrorString(t, events[0], "event") != "error" || !strings.Contains(webPrivacyErrorString(t, events[0], "message"), "incognito chat must start fresh") {
		t.Fatal("ordinary returned error must retain its existing fallback event")
	}
	if _, exists := events[0]["privacy"]; exists {
		t.Error("ordinary returned error must not be classified as a privacy failure")
	}
}

// Re-audit F2, web half: the request field privacy_ack used to admit any
// reviewable decision for the whole request. A web or phone request is not the
// owner's app on the chat's own stdio, so the field is accepted on the wire
// (frozen shape) and no longer acknowledges anything.
func TestWebChatRequestCannotAcknowledgeAPrivacyReview(t *testing.T) {
	for _, ack := range []string{"", `,"privacy_ack":true`} {
		_, marker := webPrivacyErrorFixture(t, "categories = [\"customer_data\"]\n")
		events := webPrivacyErrorRequest(t, newTestWebServer(t), `{"project":"web-privacy-fixture","message":"hello","agent":"claude","privacy_mode":"standard"`+ack+`}`)
		if _, err := os.Stat(marker); !os.IsNotExist(err) {
			t.Fatalf("ack=%q: a web request acknowledged a privacy review and launched the provider", ack)
		}
		var issue map[string]json.RawMessage
		if len(events) != 1 || json.Unmarshal(events[0]["privacy"], &issue) != nil ||
			webPrivacyErrorString(t, issue, "kind") != "review_required" {
			t.Fatalf("ack=%q: want one review_required event, got %d", ack, len(events))
		}
		if string(issue["ackable"]) == "true" {
			t.Errorf("ack=%q: a web client must not be offered an acknowledgement it cannot make", ack)
		}
	}
}
