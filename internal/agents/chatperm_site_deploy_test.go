package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Owner 2026-12-10: "Allow my site deploys through without prompting." A
// wrangler pages deploy of an allowlisted project runs in Full without a card
// and with a disclosure; Ask mode still cards it; any other project, and any
// other publishing action, still stops.
func TestOwnSiteDeployCardsOnlyInAskMode(t *testing.T) {
	const deploy = "npx wrangler pages deploy build/client --project-name scarcrux-com --branch main --commit-dirty=true 2>&1 | tail -1"
	setup := func(t *testing.T, f *fullAccessFixture) {
		t.Helper()
		toml := "site_deploy_projects = [\"scarcrux-com\"]\n"
		if err := os.WriteFile(filepath.Join(f.state, "policy.toml"), []byte(toml), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	ask := newFullAccessFixture(t, AutonomyStandard, false, "")
	setup(t, ask)
	if d := ask.ask(t, "Bash", map[string]string{"command": deploy}); !strings.HasPrefix(d.Reason, "CARD:") {
		t.Errorf("Ask mode must card the deploy: %s (%s)", d.Decision, d.Reason)
	}

	for _, tc := range []struct {
		name, cmd string
		wantCard  bool
	}{
		{"allowlisted project", deploy, false},
		{"other project", strings.ReplaceAll(deploy, "scarcrux-com", "someone-else"), true},
		{"no project name", "npx wrangler pages deploy build/client", true},
		{"allowlisted plus another project", deploy + " && npx wrangler pages deploy x --project-name someone-else", true},
		{"allowlisted plus repo visibility", deploy + " && gh repo edit --visibility public", true},
		{"package publish", "npm publish", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, false, "")
			setup(t, f)
			f.g.fullOrdinaryAuto, f.g.autoApproveDefault = true, true
			d := f.ask(t, "Bash", map[string]string{"command": tc.cmd})
			if got := strings.HasPrefix(d.Reason, "CARD:") || d.Decision == "deny"; got != tc.wantCard {
				t.Errorf("stopped=%v want %v: %s (%s)", got, tc.wantCard, d.Decision, d.Reason)
			}
		})
	}
}
