package autogate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
)

// The Commandem gate under Claude Auto (owner scope, 2026-12-08): the owner's
// Deny and the floor always deny, the owner's Ask asks, an explicit owner
// Allow allows, and everything else defers to Claude's own classifier.
func TestDecideUnderClaudeAuto(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "Code", "proj")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	eff := policy.EffectiveMerge(policy.Policy{
		Deny:  []string{"Bash(make deploy:*)"},
		Ask:   []string{"Bash(make release:*)"},
		Allow: []string{"Bash(make test:*)"},
	}, policy.Policy{})
	decide := func(tool, command, file string) Decision {
		return Decide(eff, agentpolicy.ProtectedQuery{
			PostureQuery: agentpolicy.PostureQuery{Home: home, Cwd: root, Tool: tool, Command: command, FilePath: file},
			ProjectRoot:  root,
		})
	}
	for _, tc := range []struct {
		name, tool, command, file string
		want                      Answer
	}{
		{"owner deny", "Bash", "make deploy prod", "", Deny},
		{"floor: a nested agent", "Bash", "claude -p hi", "", Deny},
		{"floor: history rewrite", "Bash", "git rebase -i HEAD~3", "", Deny},
		{"floor: hook bypass", "Bash", "git commit --no-verify -m x", "", Deny},
		{"named floor: wipe the project root", "Bash", "rm -rf " + root, "", Deny},
		{"publishing", "Bash", "npm publish", "", Deny},
		{"owner ask", "Bash", "make release v1", "", Ask},
		{"named approval: erase home", "Bash", "rm -rf ~", "", Ask},
		{"named floor: write ~/.zshrc (protected-paths)", "Write", "", filepath.Join(home, ".zshrc"), Deny},
		// The liftable floor entries Full allows are not the hard floor.
		{"liftable floor: git push defers", "Bash", "git push origin main", "", Defer},
		{"liftable floor: curl defers", "Bash", "curl -s https://example.com", "", Defer},
		{"liftable floor: WebFetch defers", "WebFetch", "", "", Defer},
		{"explicit owner allow", "Bash", "make test ./...", "", Allow},
		{"ordinary: Claude decides", "Bash", "ls -la", "", Defer},
		{"ordinary edit: Claude decides", "Write", "", filepath.Join(root, "main.go"), Defer},
		{"web read: Claude decides", "WebSearch", "", "", Defer},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := decide(tc.tool, tc.command, tc.file); got.Answer != tc.want {
				t.Fatalf("%s %q: got %s (%s, %s), want %s", tc.tool, tc.command+tc.file, got.Answer, got.Rule, got.Source, tc.want)
			}
		})
	}
}

// Owner rule 2026-12-09: Claude Auto is not Ask mode, so a built-in Disclose
// hit (approval:wipe on an overwrite in the owner's other work) defers and is
// disclosed, while a write into ~/.ssh and an owner Ask still ask. Decide used
// plain NamedVerdict and asked for the built-in hit (red before the fix).
func TestDecideBuiltinHitDoesNotAskUnderClaudeAuto(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(home, "Code", "proj")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "Code", "OtherProject", "x")
	q := func(eff policy.Effective, command string) Decision {
		return Decide(eff, agentpolicy.ProtectedQuery{
			PostureQuery: agentpolicy.PostureQuery{Home: home, Cwd: root, Tool: "Bash", Command: command},
			ProjectRoot:  root,
		})
	}
	plain := policy.EffectiveMerge(policy.Policy{}, policy.Policy{})
	d := q(plain, "printf x > "+other)
	if d.Answer != Defer {
		t.Fatalf("built-in overwrite: got %s (%s, %s), want defer", d.Answer, d.Rule, d.Source)
	}
	if len(d.Disclosed) == 0 || d.Disclosed[0].Entry != policy.EntryApprovalWipe {
		t.Fatalf("built-in overwrite must be disclosed as %s: %+v", policy.EntryApprovalWipe, d.Disclosed)
	}
	if d := q(plain, "printf x > "+filepath.Join(home, ".ssh", "authorized_keys")); d.Answer != Ask {
		t.Fatalf("~/.ssh write: got %s (%s), want ask", d.Answer, d.Rule)
	}
	if d := q(plain, "printf x > "+other+" && npm publish"); d.Answer != Deny || len(d.Disclosed) != 0 {
		t.Fatalf("refused call must not disclose a run: got %s, disclosed %+v", d.Answer, d.Disclosed)
	}
	owner := policy.EffectiveMerge(policy.Policy{Ask: []string{"Bash(printf:*)"}}, policy.Policy{})
	if d := q(owner, "printf x > "+other); d.Answer != Ask || d.Source != "global" {
		t.Fatalf("owner ask rule: got %s (%s, %s), want ask from global", d.Answer, d.Rule, d.Source)
	}
}

// Owner 2026-12-10: under Claude Auto an allowlisted `wrangler pages deploy`
// is disclosed instead of refused. With no allowlist, another project, or any
// other publishing action in the command, it is still refused.
func TestDecideOwnSiteDeployUnderClaudeAuto(t *testing.T) {
	state := t.TempDir()
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_SUPPORT_DIR", state)
	home, root := t.TempDir(), t.TempDir()
	q := func(command string) Decision {
		return Decide(policy.EffectiveMerge(policy.Policy{}, policy.Policy{}), agentpolicy.ProtectedQuery{
			PostureQuery: agentpolicy.PostureQuery{Home: home, Cwd: root, Tool: "Bash", Command: command},
			ProjectRoot:  root,
		})
	}
	const deploy = "wrangler pages deploy build/client --project-name example-account --branch main"
	if d := q(deploy); d.Answer != Deny {
		t.Fatalf("no allowlist: got %s, want deny", d.Answer)
	}
	if err := os.WriteFile(filepath.Join(state, "policy.toml"), []byte("site_deploy_projects = [\"example-account\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	policy.ResetSiteDeployCacheForTest()
	d := q(deploy)
	if d.Answer == Deny || len(d.Disclosed) == 0 || d.Disclosed[len(d.Disclosed)-1].Entry != "publishing" {
		t.Fatalf("allowlisted deploy: got %s, disclosed %+v", d.Answer, d.Disclosed)
	}
	for _, c := range []string{
		strings.ReplaceAll(deploy, "example-account", "someone-else"),
		deploy + " && npm publish",
		deploy + " && gh repo edit --visibility public",
	} {
		if d := q(c); d.Answer != Deny {
			t.Errorf("%q: got %s, want deny", c, d.Answer)
		}
	}
}
