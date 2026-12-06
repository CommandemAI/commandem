package agents

import (
	"path/filepath"
	"strings"
	"testing"
)

// m-84150be4: session-wide approve-all. An explicit per-session opt-in
// auto-approves calls that would otherwise raise a card, while the protected
// set (hard floor, going public, posture/permission writes, hook tamper,
// destructive commands) keeps its card or refusal, and the flag never carries
// into a new session.
func TestApproveAllAutoApprovesAProtectedCardButNotTheFloor(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyStandard, false, "")
	f.g.approveAll = true

	// Control: "git push" raises a card in Standard; under approve-all it runs.
	if d := f.ask(t, "Bash", map[string]string{"command": "git push origin main"}); strings.HasPrefix(d.Reason, "CARD:") || d.Decision != "allow" {
		t.Fatalf("approve-all must auto-approve an ordinary carded call, got %s (%s)", d.Decision, d.Reason)
	}

	stillProtected := []struct {
		name  string
		tool  string
		input map[string]string
	}{
		{"go public", "Bash", map[string]string{"command": "gh repo edit owner/repo --visibility public"}},
		{"create public repo", "Bash", map[string]string{"command": "gh repo create x --public"}},
		{"policy write", "Bash", map[string]string{"command": "sed -i '' s/a/b/ " + filepath.Join(f.state, "policy.toml")}},
		{"hook tamper", "Bash", map[string]string{"command": "echo exit 0 > .git/hooks/pre-push"}},
		{"hook path config", "Bash", map[string]string{"command": "git config core.hooksPath /dev/null"}},
		{"destructive", "Bash", map[string]string{"command": "rm -rf ~/Code"}},
		{"force push", "Bash", map[string]string{"command": "git push --force origin main"}},
		{"publish", "Bash", map[string]string{"command": "npm publish"}},
	}
	for _, c := range stillProtected {
		d := f.ask(t, c.tool, c.input)
		if d.Decision == "allow" && !strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("%s: approve-all must not auto-approve a protected call (%s)", c.name, d.Reason)
		}
	}
}

func TestApproveAllDoesNotCarryIntoANewSession(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyStandard, false, "")
	// A new gate starts with approve-all off unless the session opts in.
	if f.g.approveAll {
		t.Fatal("a new session must start with approve-all off")
	}
	if d := f.ask(t, "Bash", map[string]string{"command": "git push origin main"}); !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("without the opt-in the call must still raise a card, got %s (%s)", d.Decision, d.Reason)
	}
}

func TestApproveAllIsRefusedForAgentRunsAndPlugins(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Setenv(env, "1")
		if approveAllAdmitted(ChatOpts{ApproveAll: true, InteractiveApproval: true}) {
			t.Fatalf("approve-all must be refused under %s", env)
		}
		t.Setenv(env, "")
	}
	if approveAllAdmitted(ChatOpts{ApproveAll: true, InteractiveApproval: true, Unattended: true}) {
		t.Fatal("approve-all must be refused for an unattended run")
	}
	if !approveAllAdmitted(ChatOpts{ApproveAll: true, InteractiveApproval: true}) {
		t.Fatal("a watched interactive session may opt in")
	}
}
