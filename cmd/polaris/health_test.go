package main

import (
	"testing"

	"github.com/example-org/private-repo/internal/health"
)

// The check + fix + state logic moved to internal/health (tested in
// internal/health/health_test.go). These cover the verb's presentation
// helpers, which stay in cmd.

// ---- glyphFor -----------------------------------------------------------

func TestGlyphFor(t *testing.T) {
	cases := []struct {
		status string
		want   string
	}{
		{"pass", "[ok]"},
		{"fail", "[!]"},
		{"skip", "[-]"},
		{"unknown", "[?]"},
		{"", "[?]"},
	}
	for _, tc := range cases {
		t.Run(tc.status, func(t *testing.T) {
			if got := glyphFor(tc.status); got != tc.want {
				t.Errorf("glyphFor(%q) = %q, want %q", tc.status, got, tc.want)
			}
		})
	}
}

// ---- checkLabel ---------------------------------------------------------

func TestCheckLabel(t *testing.T) {
	cases := []struct {
		name    string
		message string
		want    string
	}{
		{"pre_commit_hooks", "installed", "pre-commit hooks: installed"},
		{"test_files", "5 test file(s) found", "test files: 5 test file(s) found"},
		{"linter_configured", "ruff", "linter configured: ruff"},
		{"trunk_based", "master, 0 stale branch(es)", "trunk-based: master, 0 stale branch(es)"},
		{"git_clean", "clean", "git: clean"},
		{"claudemd_brief", "brief current", "CLAUDE.md brief: brief current"},
		{"gitignore", "adequate coverage", "gitignore: adequate coverage"},
		{"working_dir", "working directory missing", "working directory: working directory missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := health.Result{Name: tc.name, Message: tc.message}
			if got := checkLabel(c); got != tc.want {
				t.Errorf("checkLabel({Name: %q, Message: %q}) = %q, want %q",
					tc.name, tc.message, got, tc.want)
			}
		})
	}
}

func TestCheckLabel_UnknownName(t *testing.T) {
	// Unknown check names fall back to the raw name.
	c := health.Result{Name: "custom_check", Message: "something"}
	got := checkLabel(c)
	want := "custom_check: something"
	if got != want {
		t.Errorf("checkLabel with unknown name = %q, want %q", got, want)
	}
}
