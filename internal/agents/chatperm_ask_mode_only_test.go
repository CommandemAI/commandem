package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Owner rule 2026-12-09: a built-in heuristic (approval:wipe from an
// overwrite) cards only in Ask mode; Full and Auto run it with a disclosure.
// A rule the user set keeps carding in Full. ~/.ssh keeps carding everywhere.
func TestBuiltinOverwriteCardsOnlyInAskMode(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(home, "Code", "OtherProject-ask-mode-fixture", "x")
	cmd := "printf x > " + other
	ssh := "printf x > " + filepath.Join(home, ".ssh", "authorized_keys")

	ask := newFullAccessFixture(t, AutonomyStandard, false, "")
	if !ask.g.askMode() {
		t.Fatal("INVALID_INSTRUMENT: fixture is not in Ask mode")
	}
	if d := ask.ask(t, "Bash", map[string]string{"command": cmd}); !strings.HasPrefix(d.Reason, "CARD:") {
		t.Errorf("Ask mode must card %q: %s (%s)", cmd, d.Decision, d.Reason)
	}

	for _, m := range []struct {
		name string
		arm  func(*permGate)
	}{
		{"full", func(g *permGate) { g.fullOrdinaryAuto, g.autoApproveDefault = true, true }},
		{"auto", func(g *permGate) { g.claudeAuto = true }},
		{"accept-edits", func(g *permGate) { g.autoApproveDefault = true }},
	} {
		t.Run(m.name, func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, false, "")
			m.arm(f.g)
			if d := f.ask(t, "Bash", map[string]string{"command": cmd}); strings.HasPrefix(d.Reason, "CARD:") {
				t.Errorf("%s carded a built-in overwrite: %s", m.name, d.Reason)
			}
			if d := f.ask(t, "Bash", map[string]string{"command": ssh}); d.Decision == "allow" {
				t.Errorf("%s allowed a ~/.ssh overwrite: %s", m.name, d.Reason)
			}
		})
	}

	t.Run("user rule in auto", func(t *testing.T) {
		f := newFullAccessFixture(t, AutonomyFull, true, "[policy]\nask = ['printf']\n")
		f.g.claudeAuto = true
		if d := f.ask(t, "Bash", map[string]string{"command": cmd}); !strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("a user ask rule must card in Auto: %s (%s)", d.Decision, d.Reason)
		}
	})

	t.Run("user rule in full", func(t *testing.T) {
		f := newFullAccessFixture(t, AutonomyFull, true, "[policy]\nask = ['printf']\n")
		if d := f.ask(t, "Bash", map[string]string{"command": cmd}); !strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("a user ask rule must card in Full: %s (%s)", d.Decision, d.Reason)
		}
	})
}

// A card raised by a shipped protected entry is a built-in check, not "an
// explicit policy rule" (2026-12-09 audit rows mislabeled approval:wipe).
func TestBuiltinCardSaysBuiltinCheck(t *testing.T) {
	g := &permGate{}
	card, cause := claudeApprovalProvenance(g, ChatEvent{PolicyAsk: true, PolicyAskNote: "protected entry approval:wipe",
		approvalBuiltin: true}, false, false, false)
	if cause != CauseBuiltinCheck || !strings.HasPrefix(card.ApprovalReason, "A built-in check asks") {
		t.Errorf("built-in card: cause %q reason %q", cause, card.ApprovalReason)
	}
	card, cause = claudeApprovalProvenance(g, ChatEvent{PolicyAsk: true, PolicyAskNote: "printf"}, false, false, false)
	if cause != CauseAskRule || !strings.HasPrefix(card.ApprovalReason, "An explicit policy rule") {
		t.Errorf("owner rule card: cause %q reason %q", cause, card.ApprovalReason)
	}
}
