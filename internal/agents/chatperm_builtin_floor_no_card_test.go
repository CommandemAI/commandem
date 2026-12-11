package agents

import (
	"strings"
	"testing"
)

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
				t.Skip("Claude Auto answers a named floor hit itself (deny) before any ask rule")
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
