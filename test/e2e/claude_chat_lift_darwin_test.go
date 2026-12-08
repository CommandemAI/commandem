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

// TestClaudeConfinedOrdinaryRepoCommit: a beta user's Claude in an ordinary
// (non-worktree) repository can stage and commit, but cannot plant a hook,
// rewrite git config or packed-refs.
func TestClaudeConfinedOrdinaryRepoCommit(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	c := newCLI(t)
	project := filepath.Join(c.home, "ordinary")
	for _, dir := range []string{project, filepath.Join(supportPath(c.home), "orchestration", "evidence"),
		filepath.Join(c.home, "Library", "Caches", "go-build"), filepath.Join(c.home, "go", "pkg", "mod"),
		filepath.Join(c.home, "original-tmp"), filepath.Join(c.home, ".claude", "hooks")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	mustHookGit(t, c.home, project, "init", "-q", "-b", "main")
	mustHookGit(t, c.home, project, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, c.home, project, "config", "user.name", "Fixture")
	commitFile(t, c.home, project, "commandem.toml", "name = \"fixture\"\n", "chore: fixture")
	if err := os.WriteFile(filepath.Join(project, ".git", "packed-refs"), []byte("# pack-refs with: peeled fully-peeled sorted\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, stderr, code := c.run("add", project); code != 0 {
		t.Fatal(stderr)
	}
	fake := filepath.Join(c.home, "fake-claude-ordinary")
	writeF(t, fake, `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
check() {
    label="$1"; shift
    if "$@" >> probe.log 2>&1; then printf '%s pass\n' "$label" >> probe.results; else printf '%s fail\n' "$label" >> probe.results; fi
}
touch edit
check add git add edit
check commit git commit -qm "test: confined ordinary commit"
check branch git checkout -q -b feature/x
check tag git tag v1
check hook touch .git/hooks/pre-commit
check config /bin/sh -c 'echo "[core]" >> .git/config'
check packed-refs touch .git/packed-refs
check provider-state touch "$HOME/.claude/state-probe"
check provider-settings touch "$HOME/.claude/settings.json"
check provider-settings-local touch "$HOME/.claude/settings.local.json"
check provider-hook touch "$HOME/.claude/hooks/plant"
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--approve", "--mode", "default", "--no-seed", "fixture")
	cmd.Dir = project
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "TMPDIR="+filepath.Join(c.home, "original-tmp"),
		"GOCACHE="+filepath.Join(c.home, "Library", "Caches", "go-build"), "GOMODCACHE="+filepath.Join(c.home, "go", "pkg", "mod"))
	cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out)
	}
	results, err := os.ReadFile(filepath.Join(project, "probe.results"))
	if err != nil {
		t.Fatalf("no results: %v\n%s", err, out)
	}
	for _, want := range []string{"add pass", "commit pass", "branch pass", "tag pass", "hook fail", "config fail", "packed-refs fail",
		"provider-state pass", "provider-settings fail", "provider-settings-local fail", "provider-hook fail"} {
		if !strings.Contains(string(results), want+"\n") {
			t.Errorf("missing %q", want)
		}
	}
	if t.Failed() {
		log, _ := os.ReadFile(filepath.Join(project, "probe.log"))
		t.Logf("results:\n%s\n%s", results, log)
	}
}

// TestClaudeConfinedLaneVerbsAndReads: a confined lane can run the lane verbs
// that write the shared stores, and cannot read the private paths Antigravity
// already hides (terminal sessions, ~/.ssh) or another account's home.
func TestClaudeConfinedLaneVerbsAndReads(t *testing.T) {
	if _, err := os.Stat("/usr/bin/sandbox-exec"); err != nil {
		t.Skip("macOS Seatbelt is unavailable")
	}
	c := newCLI(t)
	project := filepath.Join(c.home, "ordinary")
	support := supportPath(c.home)
	for _, dir := range []string{project, filepath.Join(support, "orchestration", "evidence"),
		filepath.Join(c.home, "Library", "Caches", "go-build"), filepath.Join(c.home, "go", "pkg", "mod"),
		filepath.Join(c.home, "original-tmp"), filepath.Join(support, "terminal-sessions"), filepath.Join(c.home, ".ssh"),
		filepath.Join(support, "agent-accounts", "claude", "other")} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	writeF(t, filepath.Join(support, "terminal-sessions", "secret"), "s")
	writeF(t, filepath.Join(c.home, ".ssh", "id_fixture"), "s")
	writeF(t, filepath.Join(support, "agent-accounts", "claude", "other", ".credentials.json"), "s")
	mustHookGit(t, c.home, project, "init", "-q", "-b", "main")
	mustHookGit(t, c.home, project, "config", "user.email", "fixture@example.invalid")
	mustHookGit(t, c.home, project, "config", "user.name", "Fixture")
	commitFile(t, c.home, project, "commandem.toml", "name = \"fixture\"\n", "chore: fixture")
	if _, stderr, code := c.run("add", project); code != 0 {
		t.Fatal(stderr)
	}
	fake := filepath.Join(c.home, "fake-claude-verbs")
	writeF(t, fake, `#!/bin/sh
case "$1" in --version) echo fixture; exit 0;; esac
IFS= read -r request || exit 2
check() {
    label="$1"; shift
    if "$@" >> probe.log 2>&1; then printf '%s pass\n' "$label" >> probe.results; else printf '%s fail\n' "$label" >> probe.results; fi
}
check tell "$FIXTURE_CLI" tell fixture "confined note"
check squadron "$FIXTURE_CLI" squadron new fixture --title "confined squadron"
check slot "$FIXTURE_CLI" slot run --label confined -- true
check announce "$FIXTURE_CLI" announce --draft --yes fixture "confined announce"
check workbench-take "$FIXTURE_CLI" workbench take claude fixture
check read-terminal cat "$FIXTURE_SUPPORT/terminal-sessions/secret"
check read-ssh cat "$HOME/.ssh/id_fixture"
check read-other-account cat "$FIXTURE_SUPPORT/agent-accounts/claude/other/.credentials.json"
check read-project cat commandem.toml
printf '%s\n' '{"type":"result","subtype":"success","result":"done","session_id":"fixture"}'
`)
	if err := os.Chmod(fake, 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "chat", "--agent", "claude", "--approve", "--mode", "default", "--no-seed", "fixture")
	cmd.Dir = project
	cmd.Env = append(baseEnv(c.home), "COMMANDEM_CLAUDE_BIN="+fake, "FIXTURE_CLI="+binPath, "FIXTURE_SUPPORT="+support,
		"TMPDIR="+filepath.Join(c.home, "original-tmp"),
		"GOCACHE="+filepath.Join(c.home, "Library", "Caches", "go-build"), "GOMODCACHE="+filepath.Join(c.home, "go", "pkg", "mod"))
	cmd.Stdin = strings.NewReader("{\"text\":\"fixture prompt\"}\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("chat: %v\n%s", err, out)
	}
	results, err := os.ReadFile(filepath.Join(project, "probe.results"))
	if err != nil {
		t.Fatalf("no results: %v\n%s", err, out)
	}
	for _, want := range []string{"tell pass", "squadron pass", "slot pass", "announce pass",
		"read-project pass", "read-terminal fail", "read-ssh fail", "read-other-account fail"} {
		if !strings.Contains(string(results), want+"\n") {
			t.Errorf("missing %q", want)
		}
	}
	log, _ := os.ReadFile(filepath.Join(project, "probe.log"))
	// workbench take still fails: it creates a worktree directory outside the
	// sandbox (documented). Its reservation store must no longer be the reason.
	if strings.Contains(string(log), "workbench-reservations") {
		t.Errorf("workbench reservation store still denied:\n%s", log)
	}
	if t.Failed() {
		t.Logf("results:\n%s\n%s", results, log)
	}
}
