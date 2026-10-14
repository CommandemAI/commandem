package main

import (
	"strings"
	"testing"
)

// Security fix (2026-10-14, flagged by a Codex worker's review of main
// beb231f4, mcpattach.go:138): `mcpEnvRefsFromFlags`'s NAME=VALUE refusal
// formatted the WHOLE --env argument with %q, so the error echoed the
// literal secret VALUE into stderr/logs/chat transcripts -- exactly what
// the refusal exists to prevent ever reaching disk. The refusal itself was
// correct; only the message leaked. Canary: assert the NAME appears and the
// VALUE never does, through the real CLI dispatch (execVerb), not a direct
// unit call, so this also exercises cobra flag parsing end to end.
func TestMCPAddEnvRefusalDoesNotEchoSecretValue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "secretcanaryproj")

	const canarySecret = "sk-canary-123"
	code, out := execVerb(t, "mcp", "add", "secretcanaryproj", "slack",
		"--env", "API_KEY="+canarySecret, "--env", "SLACK_TEAM_ID")
	if code == 0 {
		t.Fatalf("expected refusal for a NAME=VALUE --env, got exit 0: %s", out)
	}
	if !strings.Contains(out, "API_KEY") {
		t.Errorf("refusal doesn't name the offending variable: %s", out)
	}
	if strings.Contains(out, canarySecret) {
		t.Fatalf("refusal echoed the secret VALUE back to stderr: %s", out)
	}
}

// Sibling leak: a malformed --header (no colon, or an empty key before one)
// commonly carries the intended secret VALUE past the typo -- e.g. a user
// who meant "Authorization: Bearer sk-canary-123" but dropped the colon.
// mcpHeadersFromFlags must never format the raw flag text into its error.
func TestMCPAddHeaderRefusalDoesNotEchoSecretValue(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	mcpTestProject(t, "secretcanaryproj2")

	const canarySecret = "sk-canary-456"
	code, out := execVerb(t, "mcp", "add", "secretcanaryproj2", "x", "https://example.com/mcp",
		"--header", "Authorization Bearer "+canarySecret)
	if code == 0 {
		t.Fatalf("expected refusal for a colon-less --header, got exit 0: %s", out)
	}
	if strings.Contains(out, canarySecret) {
		t.Fatalf("refusal echoed the secret VALUE back to stderr: %s", out)
	}
}
