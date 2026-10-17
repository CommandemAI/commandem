package agentaccount

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCodexStatusEvidenceGrammar(t *testing.T) {
	for _, tc := range []struct {
		name, body, kind string
	}{
		{"chatgpt_no_newline", "Logged in using ChatGPT", "subscription"},
		{"api_key_crlf", "Logged in using an API key - synthetic-key777\r\n", "api_credits"},
		{"suffix_boundary", "Logged in using an API key - " + strings.Repeat("x", 256), "api_credits"},
		{"suffix_over_boundary", "Logged in using an API key - " + strings.Repeat("x", 257), "unknown"},
		{"old_unpinned_api_literal", "Logged in using API key", "unknown"},
		{"empty", "", "unknown"},
		{"invalid_utf8", "Logged in using an API key - \xff", "unknown"},
		{"unicode_suffix", "Logged in using an API key - \u202e", "unknown"},
		{"carriage_return_only", "Logged in using ChatGPT\r", "unknown"},
		{"double_newline", "Logged in using ChatGPT\n\n", "unknown"},
		{"embedded_nul", "Logged in using an API key - key\x00suffix", "unknown"},
		{"suffix_trailing_space", "Logged in using an API key - key ", "unknown"},
		{"over_status_bound", "Logged in using ChatGPT" + strings.Repeat(" ", 1024), "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := CodexStatus([]byte(tc.body))
			if s.BillingKind != tc.kind || (tc.kind == "unknown" && s.LoggedIn != nil) || (tc.kind != "unknown" && (s.LoggedIn == nil || !*s.LoggedIn)) {
				t.Error("status did not distinguish exact admitted native evidence from unsupported syntax")
			}
			encoded, err := json.Marshal(s.Report("codex", "selected777"))
			if err != nil || bytes.Contains(encoded, []byte("synthetic-key777")) {
				t.Error("native dynamic key suffix escaped safe projection")
			}
		})
	}
}

func TestGeminiSettingsStatusEvidence(t *testing.T) {
	for _, tc := range []struct {
		name, body, method string
	}{
		{"current_vertex", `{"security":{"auth":{"selectedType":"vertex-ai"}}}`, "vertex-ai"},
		{"same_declarations", `{"selectedAuthType":"oauth-personal","security":{"auth":{"selectedType":"oauth-personal"}}}`, "oauth-personal"},
		{"unrelated_private_fields", `{"selectedAuthType":"gemini-api-key","apiKey":"synthetic-settings-canary777","email":"synthetic-settings-canary777"}`, "gemini-api-key"},
		{"duplicate_legacy", `{"selectedAuthType":"oauth-personal","selectedAuthType":"gemini-api-key"}`, ""},
		{"duplicate_current", `{"security":{"auth":{"selectedType":"oauth-personal","selectedType":"gemini-api-key"}}}`, ""},
		{"duplicate_security", `{"security":{"auth":{"selectedType":"oauth-personal"}},"security":{"auth":{"selectedType":"gemini-api-key"}}}`, ""},
		{"conflicting", `{"selectedAuthType":"oauth-personal","security":{"auth":{"selectedType":"gemini-api-key"}}}`, ""},
		{"unknown_legacy_and_known_current", `{"selectedAuthType":"synthetic-settings-canary777","security":{"auth":{"selectedType":"oauth-personal"}}}`, ""},
		{"bad_security_with_known_legacy", `{"selectedAuthType":"oauth-personal","security":42}`, ""},
		{"bad_auth", `{"security":{"auth":[]}}`, ""},
		{"null_selector", `{"selectedAuthType":null}`, ""},
		{"object_selector", `{"selectedAuthType":{"value":"oauth-personal"}}`, ""},
		{"root_array", `[{"selectedAuthType":"oauth-personal"}]`, ""},
		{"trailing_value", `{"selectedAuthType":"oauth-personal"} {}`, ""},
		{"vendor_comment_syntax_unqualified", "// selected profile comment\n{\"selectedAuthType\":\"oauth-personal\"}", ""},
		{"invalid_utf8", "{\"selectedAuthType\":\"oauth-personal\",\"ignored\":\"\xff\"}", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			path := statusSettingsFixture777(t, home, []byte(tc.body))
			assertGeminiEvidence777(t, GeminiStatus(home), tc.method)
			if data, err := os.ReadFile(path); err != nil || string(data) != tc.body {
				t.Fatal("read-only settings status changed selected bytes")
			}
		})
	}
}

func TestGeminiSettingsFileAdmission(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		assertGeminiEvidence777(t, GeminiStatus(t.TempDir()), "")
	})
	t.Run("relative_profile", func(t *testing.T) {
		assertGeminiEvidence777(t, GeminiStatus("relative-profile777"), "")
	})
	for _, size := range []int{64 << 10, (64 << 10) + 1} {
		name, method := "at_byte_bound", "oauth-personal"
		if size > 64<<10 {
			name, method = "over_byte_bound", ""
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			data := []byte(`{"selectedAuthType":"oauth-personal"}`)
			data = append(data, bytes.Repeat([]byte(" "), size-len(data))...)
			statusSettingsFixture777(t, home, data)
			assertGeminiEvidence777(t, GeminiStatus(home), method)
		})
	}
	t.Run("settings_directory", func(t *testing.T) {
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".gemini", "settings.json"), 0o700); err != nil {
			t.Fatal(err)
		}
		assertGeminiEvidence777(t, GeminiStatus(home), "")
	})
	t.Run("settings_symlink", func(t *testing.T) {
		home, other := t.TempDir(), t.TempDir()
		target := statusSettingsFixture777(t, other, []byte(`{"selectedAuthType":"oauth-personal"}`))
		if err := os.Mkdir(filepath.Join(home, ".gemini"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(home, ".gemini", "settings.json")); err != nil {
			t.Fatal(err)
		}
		assertGeminiEvidence777(t, GeminiStatus(home), "")
	})
	t.Run("directory_symlink", func(t *testing.T) {
		home, other := t.TempDir(), t.TempDir()
		statusSettingsFixture777(t, other, []byte(`{"selectedAuthType":"oauth-personal"}`))
		if err := os.Symlink(filepath.Join(other, ".gemini"), filepath.Join(home, ".gemini")); err != nil {
			t.Fatal(err)
		}
		assertGeminiEvidence777(t, GeminiStatus(home), "")
	})
}

func TestGeminiSettingsDefaultSelection(t *testing.T) {
	home, selected := t.TempDir(), t.TempDir()
	statusSettingsFixture777(t, home, []byte(`{"selectedAuthType":"gemini-api-key"}`))
	statusSettingsFixture777(t, selected, []byte(`{"selectedAuthType":"oauth-personal"}`))
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("GEMINI_CLI_HOME", selected)
	assertGeminiEvidence777(t, GeminiStatus(""), "oauth-personal")
	assertGeminiEvidence777(t, GeminiStatus(home), "gemini-api-key")
	t.Setenv("GEMINI_CLI_HOME", "")
	assertGeminiEvidence777(t, GeminiStatus(""), "gemini-api-key")
}

func statusSettingsFixture777(t *testing.T, home string, data []byte) string {
	t.Helper()
	path := filepath.Join(home, ".gemini", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func assertGeminiEvidence777(t *testing.T, status StatusEvidence, method string) {
	t.Helper()
	if status.LoggedIn != nil || status.BillingKind != "unknown" || status.Configured == nil || *status.Configured != (method != "") || status.Method != method || status.Evidence != "profile_settings" {
		t.Error("Gemini configuration must retain unknown authentication/billing and the exact admitted method")
	}
	encoded, err := json.Marshal(status.Report("gemini", "selected777"))
	if err != nil || bytes.Contains(encoded, []byte("synthetic-settings-canary777")) {
		t.Error("unprojected settings data escaped status")
	}
	var report map[string]any
	if json.Unmarshal(encoded, &report) != nil {
		t.Fatal("evidence report must be JSON")
	}
	for key := range report {
		if !map[string]bool{"agent": true, "account": true, "logged_in": true, "billing_kind": true, "method": true, "configured": true, "evidence": true}[key] {
			t.Error("unexpected settings field escaped selected status projection")
		}
	}
}
