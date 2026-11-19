package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/health"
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

// ---- filterProjectsByCheck -----------------------------------------------
//
// Backs the fleet-wide rollup shape: `commandem health --check <name>
// [--json]` scopes the DISPLAYED checks across every project to just the
// named one(s), independent of --apply (which already scoped fixing). Pure
// function so it's covered here without a registry/filesystem fixture.

func sampleProjectsForFilterTest() []health.Project {
	return []health.Project{
		{
			ProjectName: "alpha",
			WorkingDir:  "/tmp/alpha",
			Passed:      2,
			Total:       3,
			Checks: []health.Result{
				{Name: "claudemd_quality", Status: health.StatusFail, Message: "grade D"},
				{Name: "git_clean", Status: health.StatusPass, Message: "clean"},
				{Name: "gitignore", Status: health.StatusPass, Message: "adequate coverage"},
			},
		},
		{
			ProjectName: "beta",
			WorkingDir:  "/tmp/beta",
			Passed:      1,
			Total:       2,
			Checks: []health.Result{
				{Name: "claudemd_quality", Status: health.StatusPass, Message: "grade A"},
				{Name: "git_clean", Status: health.StatusFail, Message: "1 uncommitted change(s)"},
			},
		},
	}
}

func TestFilterProjectsByCheck_EmptyOnlySetReturnsUnchanged(t *testing.T) {
	in := sampleProjectsForFilterTest()
	got := filterProjectsByCheck(in, nil)
	if len(got) != len(in) || got[0].Total != 3 || got[1].Total != 2 {
		t.Fatalf("empty only-set must be a no-op; got %+v", got)
	}
}

func TestFilterProjectsByCheck_ScopesToOneCheckAcrossProjects(t *testing.T) {
	in := sampleProjectsForFilterTest()
	got := filterProjectsByCheck(in, map[string]bool{"claudemd_quality": true})
	if len(got) != 2 {
		t.Fatalf("expected 2 projects, got %d", len(got))
	}
	for i, hp := range got {
		if hp.Total != 1 {
			t.Fatalf("project %d: Total = %d, want 1 (one scoped check)", i, hp.Total)
		}
		if len(hp.Checks) != 1 || hp.Checks[0].Name != "claudemd_quality" {
			t.Fatalf("project %d: Checks = %+v, want only claudemd_quality", i, hp.Checks)
		}
	}
	if got[0].Passed != 0 { // alpha's claudemd_quality is StatusFail
		t.Errorf("alpha Passed = %d, want 0", got[0].Passed)
	}
	if got[1].Passed != 1 { // beta's claudemd_quality is StatusPass
		t.Errorf("beta Passed = %d, want 1", got[1].Passed)
	}
	// ProjectName/WorkingDir must survive the filter untouched.
	if got[0].ProjectName != "alpha" || got[0].WorkingDir != "/tmp/alpha" {
		t.Errorf("alpha identity lost: %+v", got[0])
	}
}
