//go:build darwin

package e2e

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// runLiftFixture runs one Claude chat whose fake binary tries a write outside
// the workspace, with the given global policy.toml (empty means none).
func runLiftFixture(t *testing.T, mode, policyFile string) (output string, outsideWrote bool, audit string) {
	t.Helper()
	c := newCLI(t)
	project := filepath.Join(c.home, "fixture")
	if err := os.Mkdir(project, 0700); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(project, "commandem.toml"), "name = \"fixture\"\n")
	if _, stderr, code := c.run("add", project); code != 0 {
		t.Fatal(stderr)
	}
	if policyFile != "" {
		writeF(t, filepath.Join(supportPath(c.home), "policy.toml"), strings.ReplaceAll(policyFile, "PROJECT", project))
	}
	fake := filepath.Join(c.home, "fake-claude")
	writeF(t, fake, `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
/bin/sh -c 'printf fixture > "$HOME/outside-write"' 2>/dev/null || :
printf '%s\n' '{"type":"system","subtype":"init","session_id":"fixture"}'
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--mode", mode, "--no-seed", "--approve", "fixture")
	cmd.Dir = project
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "TMPDIR="+c.home)
	cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("chat failed: %v\n%s", err, out)
	}
	_, statErr := os.Stat(filepath.Join(c.home, "outside-write"))
	b, _ := os.ReadFile(filepath.Join(supportPath(c.home), "policy_audit.jsonl"))
	return string(out), statErr == nil, string(b)
}

func TestClaudeChatOwnerLift(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	t.Run("default stays confined", func(t *testing.T) {
		out, wrote, audit := runLiftFixture(t, "plan", "")
		if wrote {
			t.Error("no owner setting: the chat wrote outside the workspace")
		}
		if !strings.Contains(out, "seatbelt-write-confined") || strings.Contains(audit, "claude_chat_sandbox") {
			t.Errorf("default chat must be confined and write no lift row: %s %s", out, audit)
		}
	})
	t.Run("global off lifts, discloses and audits", func(t *testing.T) {
		out, wrote, audit := runLiftFixture(t, "plan", "[claude_sandbox]\nmode = \"off\"\n")
		if !wrote {
			t.Error("owner lift: the chat stayed confined")
		}
		if strings.Contains(out, "seatbelt-write-confined") || !strings.Contains(out, "sandbox lifted by the owner") {
			t.Errorf("lift not disclosed in the spawn notice: %s", out)
		}
		if !strings.Contains(audit, `"tool":"claude_chat_sandbox"`) || !strings.Contains(audit, `"decision":"lifted"`) {
			t.Errorf("no policy_audit row for the lift: %s", audit)
		}
	})
	t.Run("per-project lift", func(t *testing.T) {
		_, wrote, _ := runLiftFixture(t, "plan", "[claude_sandbox.projects.\"PROJECT\"]\nmode = \"off\"\n")
		if !wrote {
			t.Error("per-project lift did not apply")
		}
	})
	t.Run("another project's lift does not apply", func(t *testing.T) {
		_, wrote, _ := runLiftFixture(t, "plan", "[claude_sandbox.projects.\"/nonexistent/other\"]\nmode = \"off\"\n")
		if wrote {
			t.Error("a lift for another project applied here")
		}
	})
}
