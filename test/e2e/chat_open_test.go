package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestChatOpenDryRunAndDispatchRefusals(t *testing.T) {
	c := newCLI(t)
	out, stderr, code := c.run("chat", "open", "Fixture", "--agent", "claude", "--dry-run", "--json")
	var envelope struct {
		Open struct {
			DryRun  bool   `json:"dry_run"`
			Address string `json:"address"`
		} `json:"chat_open"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); code != 0 || err != nil || !envelope.Open.DryRun || envelope.Open.Address != "" {
		t.Fatalf("unexpected dry-run result: exit %d, %s, %s", code, out, stderr)
	}
	for marker, want := range map[string]string{
		"COMMANDEM_IN_CHAT_LANE=1": "not available from a chat yet",
		"COMMANDEM_AGENT_RUN=1":    "unavailable in unattended runs or plugins",
		"COMMANDEM_PLUGIN=1":       "a plugin may inspect it but cannot perform that effect",
	} {
		out, stderr, code := c.runEnv([]string{marker}, "chat", "open", "Fixture", "--agent", "claude", "--json")
		if code == 0 || out != "" || !strings.Contains(stderr, want) {
			t.Fatalf("%s: expected refusal %q, got exit %d, stdout %q, stderr %q", marker, want, code, out, stderr)
		}
	}
	out, stderr, code = c.run("chat", "open", "Fixture", "--agent", "claude", "--dry-run", "--send")
	if code == 0 || !strings.Contains(stderr, "--send requires --prompt-file") {
		t.Fatalf("expected send-without-prompt refusal, got %d, %s, %s", code, out, stderr)
	}
}
