package agents

import (
	"strings"
	"testing"
)

func TestIsAuthFailure(t *testing.T) {
	for _, msg := range []string{
		"Failed to authenticate: OAuth session expired and could not be refreshed",
		`{"type":"error","error":{"type":"authentication_error"}}`,
		"Invalid API key · Please run /login",
	} {
		if !IsAuthFailure(msg) {
			t.Errorf("IsAuthFailure(%q) = false, want true", msg)
		}
	}
	for _, msg := range []string{"rate limit reached", "exit status 1", "turn cap reached"} {
		if IsAuthFailure(msg) {
			t.Errorf("IsAuthFailure(%q) = true, want false", msg)
		}
	}
}

func TestClaudeRunFailureNamesFixAndAlertsOnce(t *testing.T) {
	var alerts []string
	OnAuthFailure = func(agent, detail string) { alerts = append(alerts, agent) }
	defer func() { OnAuthFailure = nil }()

	err := claudeRunFailure("bypassPermissions", "Failed to authenticate: OAuth session expired and could not be refreshed")
	if !strings.Contains(err.Error(), "commandem model --agent claude --sign-in") {
		t.Fatalf("auth error lacks the in-product fix: %v", err)
	}
	if len(alerts) != 1 || alerts[0] != "claude" {
		t.Fatalf("alerts = %v, want one claude alert", alerts)
	}
	err = claudeRunFailure("plan", "exit status 1")
	if strings.Contains(err.Error(), "sign-in") || len(alerts) != 1 {
		t.Fatalf("non-auth failure misclassified: %v alerts=%v", err, alerts)
	}
}
