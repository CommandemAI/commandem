//go:build !windows

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIEnvironmentDisablesGHTelemetry(t *testing.T) {
	c := newCLI(t)
	tools := t.TempDir()
	gh := filepath.Join(tools, "gh")
	// This owned fake cannot contact GitHub or leave a child. Record the
	// delivered setting through the real snapshot, not the parent's env.
	writeF(t, gh, `#!/bin/sh
printf '%s|%s\n' "${GH_TELEMETRY-unset}" "$*" >> "$HOME/gh-calls"
if [ -n "$GH_TOKEN$GITHUB_TOKEN" ]; then
  printf 'auth-leaked\n' >> "$HOME/gh-calls"
  exit 71
fi
exit 1
`)
	if err := os.Chmod(gh, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GH_TELEMETRY", "1")
	t.Setenv("GH_TOKEN", "synthetic-fixture-token")
	t.Setenv("GITHUB_TOKEN", "synthetic-fixture-token")

	dir := c.gitRepo("asker")
	c.seedIdleSession(dir, "sess-ask", "Which order?\n\n```options\nTests first\nRefactor first\n```")
	if got := c.stalledStateFor("asker"); got != "" {
		t.Errorf("options fence must stay parked, got %q", got)
	}
	calls, err := os.ReadFile(filepath.Join(c.home, "gh-calls"))
	if err != nil {
		t.Fatal(err)
	}
	seenUser := false
	for _, line := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
		if !strings.HasPrefix(line, "0|") {
			t.Errorf("GH_TELEMETRY_NOT_DISABLED: delivered %q", line)
		}
		if strings.HasSuffix(line, "|api user --jq .login") {
			seenUser = true
		}
	}
	if !seenUser {
		t.Fatalf("actual stalled snapshot did not invoke gh user lookup: %s", calls)
	}
}
