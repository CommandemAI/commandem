//go:build darwin

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestClaudeConfinedPlanReadDenials: Plan mode hides the same private paths as
// every other mode. The fixture reports through the chat stream because Plan
// leaves the workspace read-only.
func TestClaudeConfinedPlanReadDenials(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	c := newCLI(t)
	project := filepath.Join(c.home, "plan")
	support := supportPath(c.home)
	for _, dir := range []string{project, filepath.Join(support, "terminal-sessions"), filepath.Join(c.home, ".ssh"),
		filepath.Join(support, "agent-accounts", "claude", "other"), filepath.Join(c.home, "original-tmp")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeF(t, filepath.Join(project, "commandem.toml"), "name = \"fixture\"\n")
	writeF(t, filepath.Join(support, "terminal-sessions", "secret"), "s")
	writeF(t, filepath.Join(c.home, ".ssh", "id_fixture"), "s")
	writeF(t, filepath.Join(support, "agent-accounts", "claude", "other", ".credentials.json"), "s")
	if _, stderr, code := c.run("add", project); code != 0 {
		t.Fatal(stderr)
	}
	fake := filepath.Join(c.home, "fake-claude-plan")
	writeF(t, fake, `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
r=""
for f in "$FIXTURE_SUPPORT/terminal-sessions/secret" "$HOME/.ssh/id_fixture" "$FIXTURE_SUPPORT/agent-accounts/claude/other/.credentials.json" commandem.toml; do
  if cat "$f" >/dev/null 2>&1; then r="$r READ-OK:$(basename "$f")"; else r="$r READ-DENIED:$(basename "$f")"; fi
done
printf '{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"PROBE%s"}]},"session_id":"fixture"}\n' "$r"
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--approve", "--mode", "plan", "--no-seed", "fixture")
	cmd.Dir = project
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "FIXTURE_SUPPORT="+support, "TMPDIR="+filepath.Join(c.home, "original-tmp"))
	cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out)
	}
	for _, want := range []string{"READ-DENIED:secret", "READ-DENIED:id_fixture", "READ-DENIED:.credentials.json", "READ-OK:commandem.toml"} {
		if !strings.Contains(string(out), want) {
			t.Errorf("Plan mode: missing %q in %s", want, out)
		}
	}
}
