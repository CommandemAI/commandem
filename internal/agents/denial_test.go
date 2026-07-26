package agents

import (
	"strings"
	"testing"
)

// TestExplainDenial pins the denial explainer: hard-floor commands get the
// no-override wording, liftable ones get the elevated-approvals path, and
// ordinary tool errors are left alone.
func TestExplainDenial(t *testing.T) {
	t.Run("hard floor cloud CLI", func(t *testing.T) {
		got := explainDenial(`Permission to use Bash with command aws sts get-caller-identity 2>&1 has been denied.`)
		if got == "" {
			t.Fatal("expected an explainer for a denied aws command")
		}
		if !strings.Contains(got, "HARD FLOOR") || !strings.Contains(got, "No agent override exists") {
			t.Errorf("aws must get the no-override wording:\n%s", got)
		}
		if !strings.Contains(got, `policy test "aws sts get-caller-identity 2>&1"`) {
			t.Errorf("must point at the full decision chain with the command:\n%s", got)
		}
	})

	t.Run("liftable git push", func(t *testing.T) {
		got := explainDenial(`Permission to use Bash with command git push origin master has been denied.`)
		if got == "" {
			t.Fatal("expected an explainer for a denied git push")
		}
		if !strings.Contains(got, "LIFTABLE") || !strings.Contains(got, "allow-elevated") {
			t.Errorf("git push must get the elevated-approvals path:\n%s", got)
		}
		if strings.Contains(got, "HARD FLOOR") {
			t.Errorf("liftable must not carry the hard-floor wording:\n%s", got)
		}
	})

	t.Run("flagless tool denial", func(t *testing.T) {
		got := explainDenial(`Permission to use WebFetch has been denied.`)
		if got == "" {
			t.Fatal("expected an explainer for a denied WebFetch")
		}
		if !strings.Contains(got, "LIFTABLE") {
			t.Errorf("WebFetch is liftable:\n%s", got)
		}
	})

	t.Run("ordinary tool error is ignored", func(t *testing.T) {
		for _, txt := range []string{
			"exit status 1: go: cannot find module",
			"Error: file not found",
			"",
		} {
			if got := explainDenial(txt); got != "" {
				t.Errorf("non-denial %q must yield no explainer, got:\n%s", txt, got)
			}
		}
	})
}
