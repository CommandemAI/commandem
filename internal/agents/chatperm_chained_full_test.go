package agents

import (
	"strings"
	"testing"
)

// Owner 2026-12-10: chained ordinary commands (cd/git/npx/cat plus a chain or
// pipe) raised builtin_check cards in Full and Auto. Outside Ask mode only a
// hard-floor or user-rule stop may card; Ask mode keeps its behavior.
func TestChainedOrdinaryCommandsDoNotCardOutsideAsk(t *testing.T) {
	cmds := []string{
		"cd /tmp && git status",
		"cd /tmp && cat go.mod | head -5",
		// Not here: `npx wrangler pages deploy ...` trips the publishing rule
		// (a named going-public stop, not a Disclose heuristic); it keeps carding.
		"git add -A && git commit -m x",
	}
	for _, m := range []struct {
		name string
		arm  func(*permGate)
	}{
		{"full", func(g *permGate) { g.fullOrdinaryAuto, g.autoApproveDefault = true, true }},
		{"auto", func(g *permGate) { g.claudeAuto = true }},
	} {
		for _, cmd := range cmds {
			t.Run(m.name+"/"+cmd, func(t *testing.T) {
				f := newFullAccessFixture(t, AutonomyFull, false, "")
				m.arm(f.g)
				d := f.ask(t, "Bash", map[string]string{"command": cmd})
				if strings.HasPrefix(d.Reason, "CARD:") || d.Decision == "deny" {
					t.Errorf("%s carded or denied %q: %s (%s)", m.name, cmd, d.Decision, d.Reason)
				}
			})
		}
	}
}
