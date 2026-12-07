package e2e

import (
	"encoding/json"
	"strings"
	"testing"
)

// `account --agent codex tier` shows, sets and clears one account's Codex
// service tier. Runs the built binary under a private HOME.
func TestAccountCodexTierShowSetClearJSON(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	out, stderr, code := c.run("account", "--agent", "codex", "tier", "work")
	if code != 0 || strings.TrimSpace(out) != "unset" {
		t.Fatalf("show unset: code=%d out=%q stderr=%q", code, out, stderr)
	}
	out, stderr, code = c.run("account", "--agent", "codex", "tier", "work", "--tier", "priority")
	if code != 0 || !strings.Contains(out, "priority") {
		t.Fatalf("set priority: code=%d out=%q stderr=%q", code, out, stderr)
	}
	out, _, code = c.run("account", "--agent", "codex", "tier", "work")
	if code != 0 || strings.TrimSpace(out) != "priority" {
		t.Fatalf("show priority: code=%d out=%q", code, out)
	}
	out, _, code = c.run("account", "--agent", "codex", "tier", "other")
	if code != 0 || strings.TrimSpace(out) != "unset" {
		t.Fatalf("another account inherited the override: code=%d out=%q", code, out)
	}

	out, _, code = c.run("account", "--agent", "codex", "tier", "work", "--json")
	var shown struct {
		Agent   string `json:"agent"`
		Account string `json:"account"`
		Tier    string `json:"tier"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &shown) != nil || shown.Agent != "codex" || shown.Account != "work" || shown.Tier != "priority" {
		t.Fatalf("json show: code=%d out=%q parsed=%+v", code, out, shown)
	}

	out, stderr, code = c.run("account", "--agent", "codex", "tier", "work", "--tier", "clear", "--json")
	if code != 0 || json.Unmarshal([]byte(out), &shown) != nil || shown.Tier != "clear" {
		t.Fatalf("clear: code=%d out=%q stderr=%q", code, out, stderr)
	}
	out, _, code = c.run("account", "--agent", "codex", "tier", "work")
	if code != 0 || strings.TrimSpace(out) != "unset" {
		t.Fatalf("show after clear: code=%d out=%q", code, out)
	}
}

func TestAccountCodexTierRefusals(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	_, stderr, code := c.run("account", "--agent", "claude", "tier", "work", "--tier", "priority")
	if code != 2 || !strings.Contains(stderr, "only to --agent codex") {
		t.Fatalf("non-codex: code=%d stderr=%q", code, stderr)
	}
	_, stderr, code = c.run("account", "--agent", "codex", "tier", "work", "--tier", "turbo")
	if code != 2 || !strings.Contains(stderr, "default, priority or clear") {
		t.Fatalf("bad value: code=%d stderr=%q", code, stderr)
	}
	_, stderr, code = c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, "account", "--agent", "codex", "tier", "work", "--tier", "priority")
	if code == 0 || !strings.Contains(stderr, "refused inside an unattended agent run") {
		t.Fatalf("agent run: code=%d stderr=%q", code, stderr)
	}
	out, _, code := c.run("account", "--agent", "codex", "tier", "work")
	if code != 0 || strings.TrimSpace(out) != "unset" {
		t.Fatalf("refused call still wrote: code=%d out=%q", code, out)
	}
}
