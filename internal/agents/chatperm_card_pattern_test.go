package agents

import (
	"strings"
	"testing"
)

// Owner 2026-12-10: the wrangler deploy card offered one-time approval only.
// Its pattern must name the command with the trailing `2>&1 | tail -1` trimmed
// (so the project and all-projects scopes can be offered), and a compound
// command must keep its exact form.
func TestCardPatternNormalizesTrailingTrims(t *testing.T) {
	const head = "npx wrangler pages deploy build/client --project-name example-account --branch main --commit-dirty=true"
	for _, tc := range []struct{ cmd, want string }{
		{head + " 2>&1 | tail -1", "command: " + head},
		{"cd /tmp && " + head + " 2>&1 | tail -1", "command: cd /tmp && " + head + " 2>&1 | tail -1"},
	} {
		f := newFullAccessFixture(t, AutonomyStandard, false, "")
		f.ask(t, "Bash", map[string]string{"command": tc.cmd})
		f.drain()
		var pattern string
		for _, e := range f.seen {
			if e.Event == "confirm" {
				pattern = e.Pattern
			}
		}
		if pattern == "" || !strings.HasSuffix(pattern, strings.TrimPrefix(tc.want, "command: ")) || pattern != tc.want {
			t.Errorf("card pattern for %q = %q, want %q", tc.cmd, pattern, tc.want)
		}
	}
}
