package main

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
)

// TestPrefsSlackWebhookURL_StoresReferenceNotSecret: `prefs slack_webhook_url
// <URL>` was advertised by slack's help text but no such key existed. It now
// stores the URL in the 0600 secret file and records only a file: reference
// in settings.toml (a 0644 file), without echoing the URL.
func TestPrefsSlackWebhookURL_StoresReferenceNotSecret(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	const url = "https://hooks.example/services/T000/B000/SECRETTOKEN"
	code, out := execVerb(t, "prefs", "slack_webhook_url", url)
	if code != 0 {
		t.Fatalf("prefs set exit %d: %s", code, out)
	}
	if strings.Contains(out, "SECRETTOKEN") {
		t.Errorf("prefs output echoes the secret: %s", out)
	}
	settings, err := os.ReadFile(support.SettingsPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(settings), "SECRETTOKEN") {
		t.Fatalf("settings.toml holds the webhook URL:\n%s", settings)
	}
	secret := support.SlackWebhookSecretPath()
	if !strings.Contains(string(settings), "file:"+secret) {
		t.Fatalf("settings.toml lacks the file reference:\n%s", settings)
	}
	fi, err := os.Stat(secret)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("secret file mode = %v, want 0600", fi.Mode().Perm())
	}
	t.Setenv("COMMANDEM_SLACK_WEBHOOK_URL", "")
	if got, err := resolveSlackWebhookURL("", ""); err != nil || got != url {
		t.Errorf("resolve via pref: got %q, %v", got, err)
	}
}

// TestPrefsSlackWebhookURL_Validation: http is refused before anything is
// written, and a raw URL can never reach settings.toml through the shared
// validation path (a hand-written MutatePreferences caller included).
func TestPrefsSlackWebhookURL_Validation(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	if code, _ := execVerb(t, "prefs", "slack_webhook_url", "http://hooks.example/x"); code == 0 {
		t.Fatal("http webhook URL accepted")
	}
	if _, err := os.Stat(support.SlackWebhookSecretPath()); !os.IsNotExist(err) {
		t.Errorf("secret file written for a rejected URL: %v", err)
	}
	err := support.MutatePreferences(func(p *support.Preferences) error {
		p.SlackWebhookURL = "https://hooks.example/raw"
		return nil
	})
	if err == nil {
		t.Fatal("raw URL persisted into settings.toml")
	}
	for _, bad := range []string{"relative/path", "file:relative", "keychain:"} {
		if code, _ := execVerb(t, "prefs", "slack_webhook_url", bad); code == 0 {
			t.Errorf("invalid reference %q accepted", bad)
		}
	}
	if code, out := execVerb(t, "prefs", "slack_webhook_url", "keychain:commandem-slack"); code != 0 {
		t.Errorf("keychain reference rejected: %s", out)
	}
}

// TestPrefsLinearTeamID_IsRead: `prefs linear_team_id` was advertised by sync
// linear's help and error text but no code read it.
func TestPrefsLinearTeamID_IsRead(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_LINEAR_TEAM_ID", "")
	if code, out := execVerb(t, "prefs", "linear_team_id", "TEAM-123"); code != 0 {
		t.Fatalf("prefs set exit %d: %s", code, out)
	}
	if got := resolveLinearTeamID(); got != "TEAM-123" {
		t.Errorf("resolveLinearTeamID = %q, want the pref", got)
	}
	t.Setenv("COMMANDEM_LINEAR_TEAM_ID", "ENV-TEAM")
	if got := resolveLinearTeamID(); got != "ENV-TEAM" {
		t.Errorf("env must win over the pref, got %q", got)
	}
	if code, _ := execVerb(t, "prefs", "linear_team_id", "two words"); code == 0 {
		t.Error("multi-token team id accepted")
	}
}
