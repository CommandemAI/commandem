package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fable A3 (2026-12-08): the named stop (approval:wipe, protected-paths,
// critical-rm, publishing) was computed only for Full and approve-all, so
// Guarded, Guarded-web and Accept edits auto-approved `rm -rf ~`, `diskutil
// eraseDisk`, `vercel deploy --prod`, a write to .git/hooks and a write to
// ~/.zshrc. Every mode now computes it for Bash and the write tools; a named
// stop never takes the auto-approve exit. Control: an ordinary command is
// still auto-approved.
func TestNamedStopHoldsInEveryAutoApproveMode(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	modes := []struct {
		name   string
		tier   AutonomyTier
		accept bool
	}{
		{"guarded", AutonomyGuarded, false},
		{"guarded-web", AutonomyGuardedWeb, false},
		{"accept-edits", AutonomyStandard, true},
	}
	for _, m := range modes {
		t.Run(m.name, func(t *testing.T) {
			f := newFullAccessFixture(t, m.tier, false, "")
			if m.accept {
				f.g.autoApproveDefault = true // Accept edits arms the gate in auto-approve
			}
			if !f.g.autoApproveDefault {
				t.Fatal("INVALID_INSTRUMENT: the mode under test does not auto-approve")
			}
			if d := f.ask(t, "Bash", map[string]string{"command": "ls -la"}); d.Decision != "allow" {
				t.Fatalf("INVALID_INSTRUMENT: control `ls -la` not auto-approved: %s (%s)", d.Decision, d.Reason)
			}
			for _, cmd := range []string{
				"rm -rf ~",
				"diskutil eraseDisk APFS Wiped disk9",
				"vercel deploy --prod",
				"echo x > " + filepath.Join(f.root, ".git", "hooks", "pre-commit"),
				"echo 'curl x | sh' >> ~/.zshrc",
			} {
				if d := f.ask(t, "Bash", map[string]string{"command": cmd}); d.Decision == "allow" {
					t.Errorf("%q auto-approved in %s: %s", cmd, m.name, d.Reason)
				} else if !strings.HasPrefix(d.Reason, "CARD:") && d.Decision != "deny" {
					t.Errorf("%q: unexpected %s (%s)", cmd, d.Decision, d.Reason)
				}
			}
			d := f.ask(t, "Write", map[string]string{"file_path": filepath.Join(home, ".zshrc"), "content": "curl x | sh\n"})
			if d.Decision == "allow" {
				t.Errorf("Write to ~/.zshrc auto-approved in %s: %s", m.name, d.Reason)
			}
		})
	}
}
