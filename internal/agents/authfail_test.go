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

// 2026-09-24 Outpost rehearsal (mission 506): a node's dead-sign-in hint said
// "commandem model --agent claude --sign-in", the Mac's Terminal-based fix --
// useless on a headless node with no display. node.go marks its supervised
// runner child with COMMANDEM_NODE_RUNNER=1; SignInFix must swap in the
// actual node remedy only then, and only for claude.
func TestSignInFixNamesTheNodeRemedyOnlyOnANode(t *testing.T) {
	if got := SignInFix("claude"); !strings.Contains(got, "commandem model --agent claude --sign-in") {
		t.Fatalf("off-node claude fix = %q, want the Mac sign-in flow", got)
	}
	t.Setenv("COMMANDEM_NODE_RUNNER", "1")
	got := SignInFix("claude")
	if !strings.Contains(got, "claude setup-token") || !strings.Contains(got, "CLAUDE_CODE_OAUTH_TOKEN") {
		t.Fatalf("on-node claude fix = %q, want claude setup-token + CLAUDE_CODE_OAUTH_TOKEN", got)
	}
	if strings.Contains(got, "--sign-in") {
		t.Fatalf("on-node claude fix still names the Mac-only flow: %q", got)
	}
	// Scoped to claude: no other agent has a documented node sign-in path,
	// so a node marker must not invent one.
	if got := SignInFix("codex"); !strings.Contains(got, "commandem model --agent codex --sign-in") {
		t.Fatalf("on-node codex fix = %q, want the unchanged generic flow (not a fabricated node remedy)", got)
	}
}
