package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Fable review of the first commit: the deny must be journaled like the ACP
// deny (cause builtin_check, entry, mode), show a notice, and say what the
// owner can do without telling an agent how to lift its own floor.
func TestBuiltinFloorDenyIsJournaledAndNamed(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.autoApproveDefault = true
	d := f.ask(t, "Bash", map[string]string{"command": "git -c credential.helper='!gh auth git-credential' push origin main"})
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
	t.Run("armed override does not turn it into a card", func(t *testing.T) {
		f := fullFixture()
		f.g.allowOverride = true
		d := f.ask(t, "Bash", map[string]string{"command": reset})
		if strings.HasPrefix(d.Reason, "CARD:") {
			t.Errorf("armed override carded a built-in floor hit: %s", d.Reason)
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
