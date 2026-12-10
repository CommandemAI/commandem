package agentpolicy

import "testing"

// Review 2026-12-10: yargs keeps the last (or both) of a repeated flag, so
// `--project-name <listed> --project-name=<other>` can deploy the other one.
// A repeated --project-name, in either spelling, must fail closed.
func TestSiteDeployOnlyFailsClosedOnRepeatedProjectName(t *testing.T) {
	allow := func() []string { return []string{"scarcrux-com"} }
	for _, tc := range []struct {
		cmd  string
		want bool
	}{
		{"wrangler pages deploy dist --project-name scarcrux-com", true},
		{"wrangler pages deploy dist --project-name=scarcrux-com", true},
		{"wrangler pages deploy dist --project-name scarcrux-com --project-name=other", false},
		{"wrangler pages deploy dist --project-name=other --project-name scarcrux-com", false},
		{"wrangler pages deploy dist --project-name scarcrux-com --project-name scarcrux-com", false},
		{"wrangler pages deploy dist --project-name=scarcrux-com --project-name=other", false},
	} {
		if got := SiteDeployOnly(PublishingMatch("Bash", tc.cmd), allow); got != tc.want {
			t.Errorf("%q: allowed=%v want %v", tc.cmd, got, tc.want)
		}
	}
}
