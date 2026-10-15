package memory

// Tests for the D10 (2026-10-15) recall-scope mechanism: ParseScope,
// SearchScoped, and the per-project [memory] share opt-out (excludeUnshared).
// These are the RED-before/GREEN-after layer tests for the fleet-wide-
// recall-as-a-preference feature; cmd/commandem's resolveRecallScope_test.go
// covers the precedence chain built on top of these primitives.

import (
	"testing"
)

func TestParseScope(t *testing.T) {
	cases := []struct {
		raw     string
		want    Scope
		wantErr bool
	}{
		{"", ScopeFleet, false},
		{"fleet", ScopeFleet, false},
		{"FLEET", ScopeFleet, false},
		{"  project  ", ScopeProject, false},
		{"project+general", ScopeProjectGeneral, false},
		{"bogus", "", true},
	}
	for _, c := range cases {
		got, err := ParseScope(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseScope(%q) = %v, want an error", c.raw, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseScope(%q) unexpected error: %v", c.raw, err)
		}
		if got != c.want {
			t.Errorf("ParseScope(%q) = %q, want %q", c.raw, got, c.want)
		}
	}
}

// seedScopeFixture writes three projects' lessons plus one untagged lesson
// into an isolated store.
func seedScopeFixture(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	mustAdd(t, Entry{Project: "alpha", Text: "alpha lesson about retries"})
	mustAdd(t, Entry{Project: "beta", Text: "beta lesson about retries"})
	mustAdd(t, Entry{Project: "gamma", Text: "gamma lesson about retries"})
	mustAdd(t, Entry{Project: "", Text: "untagged general lesson about retries"})
}

func TestSearchScopedFleetReturnsEveryProject(t *testing.T) {
	seedScopeFixture(t)
	results, err := SearchScoped("retries lesson", "alpha", ScopeFleet, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("fleet scope: got %d results, want 4 (every project + untagged): %+v", len(results), results)
	}
}

func TestSearchScopedProjectRestrictsToCaller(t *testing.T) {
	seedScopeFixture(t)
	results, err := SearchScoped("retries lesson", "alpha", ScopeProject, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Project != "alpha" {
		t.Fatalf("project scope: got %+v, want exactly alpha's own lesson", results)
	}
}

func TestSearchScopedProjectGeneralIncludesUntaggedOnly(t *testing.T) {
	seedScopeFixture(t)
	results, err := SearchScoped("retries lesson", "alpha", ScopeProjectGeneral, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("project+general scope: got %d results, want 2 (alpha + untagged): %+v", len(results), results)
	}
	gotProjects := map[string]bool{}
	for _, r := range results {
		gotProjects[r.Project] = true
	}
	if !gotProjects["alpha"] || !gotProjects[""] {
		t.Errorf("project+general scope: got projects %v, want alpha and untagged", gotProjects)
	}
	if gotProjects["beta"] || gotProjects["gamma"] {
		t.Errorf("project+general scope leaked another project's lesson: %+v", results)
	}
}

// TestSearchScopedExcludesOptedOutProjectFromOthers is the ADVERSARIAL
// privacy-guard test the owner's instruction specifically asked for: a
// project that opted out ([memory] share = false, modeled here as the
// `excluded` set `internal/registry.MemorySharedOrDefault` computes) must
// never surface in ANOTHER project's fleet-wide or project+general recall,
// while still being fully visible to ITSELF.
func TestSearchScopedExcludesOptedOutProjectFromOthers(t *testing.T) {
	seedScopeFixture(t)
	excluded := map[string]bool{"beta": true}

	// Fleet-wide recall FROM alpha must never see beta's opted-out lesson.
	fromAlpha, err := SearchScoped("retries lesson", "alpha", ScopeFleet, excluded, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range fromAlpha {
		if r.Project == "beta" {
			t.Fatalf("fleet recall from alpha leaked beta's opted-out lesson: %+v", fromAlpha)
		}
	}
	if len(fromAlpha) != 3 { // alpha, gamma, untagged -- beta excluded
		t.Errorf("fleet recall from alpha = %d results, want 3 (beta excluded): %+v", len(fromAlpha), fromAlpha)
	}

	// project+general FROM gamma must also never see beta.
	fromGamma, err := SearchScoped("retries lesson", "gamma", ScopeProjectGeneral, excluded, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range fromGamma {
		if r.Project == "beta" {
			t.Fatalf("project+general recall from gamma leaked beta's opted-out lesson: %+v", fromGamma)
		}
	}

	// beta recalling ITSELF (fleet scope, callerProject="beta") must still see
	// its own lesson -- opting out hides a project from others, never itself.
	fromBeta, err := SearchScoped("retries lesson", "beta", ScopeFleet, excluded, 0)
	if err != nil {
		t.Fatal(err)
	}
	sawOwn := false
	for _, r := range fromBeta {
		if r.Project == "beta" {
			sawOwn = true
		}
	}
	if !sawOwn {
		t.Errorf("beta recalling itself should still see its own lesson despite its own opt-out: %+v", fromBeta)
	}
}

// TestSearchScopedExcludeIsNoOpWithoutCallerIdentity pins the documented
// fail-safe-but-non-surprising behavior: when no caller project is known at
// all (e.g. a direct, unscoped `commandem recall` run outside any registered
// project), the opt-out must not silently redact the owner's OWN dashboard --
// it is a project-to-project visibility rule, not an owner-facing redaction.
func TestSearchScopedExcludeIsNoOpWithoutCallerIdentity(t *testing.T) {
	seedScopeFixture(t)
	excluded := map[string]bool{"beta": true}
	results, err := SearchScoped("retries lesson", "", ScopeFleet, excluded, 0)
	if err != nil {
		t.Fatal(err)
	}
	sawBeta := false
	for _, r := range results {
		if r.Project == "beta" {
			sawBeta = true
		}
	}
	if !sawBeta {
		t.Errorf("an unscoped (no caller identity) fleet recall should still see every project, including opted-out ones: %+v", results)
	}
}

func TestSearchScopedUnknownScopeDegradesToFleet(t *testing.T) {
	seedScopeFixture(t)
	results, err := SearchScoped("retries lesson", "alpha", Scope("bogus"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 4 {
		t.Fatalf("unrecognized scope should degrade to fleet-wide: got %d, want 4", len(results))
	}
}
