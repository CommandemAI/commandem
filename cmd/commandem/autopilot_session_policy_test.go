package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

func TestAutopilotSessionPolicyClaudeArgv(t *testing.T) {
	dir := roleFixture(t, "[policy]\ndeny = ['synthetic-project']\n")
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")

	write := func(path, text string, perm os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), perm); err != nil {
			t.Fatal(err)
		}
	}
	write(policy.GlobalPath(), "deny = ['synthetic-original']\n", 0600)
	received := filepath.Join(dir, "denies-received")
	provider := filepath.Join(t.TempDir(), "claude")
	write(provider, "#!/bin/sh\n"+`
for arg do
	if test "$previous" = --disallowedTools; then
		printf '%s\n' "$arg" >> `+shellQuote(received)+`
		break
	fi
	previous=$arg
done
printf '%s\n' '{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"fixture","total_cost_usd":0.01}'
`, 0700)
	t.Setenv("COMMANDEM_CLAUDE_BIN", provider)

	// The test-owned verifier changes only synthetic deny rules once. The
	// fake provider records argv and never runs any requested operation.
	verify := filepath.Join(t.TempDir(), "verify")
	first := filepath.Join(dir, "first-check")
	write(verify, "#!/bin/sh\n"+`
set -eu
if test ! -f `+shellQuote(first)+`; then
	printf '%s\n' "deny = ['synthetic-added']" > `+shellQuote(policy.GlobalPath())+`
	printf '%s\n' 'name = "role-fixture"' > `+shellQuote(filepath.Join(dir, "commandem.toml"))+`
	touch `+shellQuote(first)+`
	exit 1
fi
`, 0700)
	code, out, diag := roleVerb(t, "autopilot", "role-fixture", "fixture task", "--agent", "claude", "--yes",
		"--force", "--seed=false", "--max-turns", "2", "--verify", shellQuote(verify))
	if code != 0 {
		t.Fatalf("autopilot fixture exit=%d stdout=%s stderr=%s", code, out, diag)
	}
	body, err := os.ReadFile(received)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 2 {
		t.Fatalf("recorded %d provider launches, want two", len(lines))
	}
	for turn, line := range lines {
		for _, original := range []string{"synthetic-original", "synthetic-project"} {
			if !strings.Contains(line, policy.NormalizeEntry(original)) {
				t.Errorf("turn %d lost starting deny %q", turn+1, original)
			}
		}
		if found := strings.Contains(line, policy.NormalizeEntry("synthetic-added")); found != (turn == 1) {
			t.Errorf("turn %d contains the later deny = %t", turn+1, found)
		}
	}
}
