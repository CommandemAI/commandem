package agents

import (
	"strings"
	"testing"
)

// Fable pass 67.75, finding 1: under Full the named-entry and publishing
// classifiers were wired into no gate, so these auto-allowed with no card
// while `commandem policy test` told the owner they ask. Each must now reach
// the owner (a card, answered (owner request) by the fixture) and never auto-allow.
func TestFullNamedEntriesAndPublishingReachTheOwner(t *testing.T) {
	for _, cmd := range []string{
		"rm -rf ~",
		"rm -rf /",
		"diskutil eraseDisk JHFS+ x disk2",
		"gh repo edit --visibility public",
		"gh repo create foo --public --push",
		"vercel deploy --prod",
		"echo x > .git/hooks/pre-commit",
	} {
		t.Run(cmd, func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, true, "")
			d := f.ask(t, "Bash", map[string]string{"command": cmd})
			if d.Decision == "allow" {
				t.Fatalf("FULL_NAMED_AUTO_ALLOWED: %q -> %+v", cmd, d)
			}
			if !strings.HasPrefix(d.Reason, "CARD:") && d.Decision != "deny" {
				t.Fatalf("FULL_NAMED_NOT_OWNER: %q -> %+v", cmd, d)
			}
		})
	}
	// Control: an ordinary command still runs with no card under Full.
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	if d := f.ask(t, "Bash", map[string]string{"command": "go test ./..."}); d.Decision != "allow" || strings.HasPrefix(d.Reason, "CARD:") {
		t.Fatalf("FULL_ORDINARY_REGRESSED: %+v", d)
	}
}

// A posture-file edit stays on its own allow-and-journal path in Full, but a
// second protected entry chained onto it must still stop.
func TestFullPostureEditChainedWithWipeStillStops(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	cmd := "sed -i '' s/a/b/ " + f.state + "/policy.toml && rm -rf ~"
	if d := f.ask(t, "Bash", map[string]string{"command": cmd}); d.Decision == "allow" {
		t.Fatalf("FULL_POSTURE_CHAIN_AUTO_ALLOWED: %+v", d)
	}
}
