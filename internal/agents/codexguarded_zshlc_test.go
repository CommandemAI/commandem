package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/policy"
)

// A Codex Full request shaped like the 2026-12-11 Pathem incident
// (policy_audit codex-737c2405...): `/bin/zsh -lc` wrapping a heredoc script
// that stages and commits. Full must accept with no card; a denied command
// must still decline.
func TestCodexFullZshLcHeredocNoCard(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)
	work := t.TempDir()
	inner := "mkdir -p .build\ncat > .build/start.sh <<'EOF'\nset -eu\nunset INSTALL PUBLISH\n" +
		"export PATH=\"/Applications/Xcode.app/Contents/Developer/usr/bin:$PATH\"\n" +
		"git add Packaging/Info.plist\ngit commit -m 'chore(release): prepare build 32' -m 'Freeze the polish'\nEOF\nchmod +x .build/start.sh\n"
	cmd := "/bin/zsh -lc " + "'" + strings.ReplaceAll(inner, "'", `'\''`) + "'"
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	eff := policy.EffectiveFor(work)
	actions, err := policy.GrantCommand(work, work, cmd)
	t.Logf("actions=%d err=%v", len(actions), err)
	if !codexGuardedAllowsWithPolicy(eff, opts, "Bash", cmd, actions, false) {
		_, ask := policyAskMatch(eff, "Bash", cmd)
		_, unlifted := sharedUnliftedFloorMatch(eff, "Bash", cmd)
		t.Logf("ask=%v denied=%v unliftedFloor=%v named=%q", ask, sharedPolicyDenied(eff, actions), unlifted, codexNamedStop(eff, opts, "Bash", cmd, nil))
		t.Fatalf("Codex Full declined to auto-accept zsh -lc heredoc command")
	}
}

func TestCodexFullZshLcDeniedStillDeclines(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	support := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", support)
	t.Setenv("COMMANDEM_HOME", support)
	if err := os.WriteFile(filepath.Join(support, "policy.toml"), []byte("deny = [\"git push\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	cmd := "/bin/zsh -lc 'git push origin main'"
	opts := ChatOpts{Mode: "bypassPermissions", Autonomy: AutonomyFull, WorkingDir: work}
	eff := policy.EffectiveFor(work)
	actions, _ := policy.GrantCommand(work, work, cmd)
	denyActions := append(append([]policy.GrantAction{}, actions...), policy.GrantAction{Kind: "command", Resource: cmd})
	if !sharedPolicyDenied(eff, denyActions) {
		t.Fatalf("fixture: deny rule did not match wrapped command")
	}
	if codexGuardedAllowsWithPolicy(eff, opts, "Bash", cmd, actions, false) {
		t.Fatalf("denied command auto-accepted under Full")
	}
}
