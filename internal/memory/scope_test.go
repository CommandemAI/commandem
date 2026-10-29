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
		{"theater", ScopeTheater, false},
		{"THEATER", ScopeTheater, false},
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

// TestParseScopeValue is the theater-synergy #4 companion to TestParseScope:
// it must agree with ParseScope on every value ParseScope already accepts
// (empty theater name), AND recognize the new "theater:<name>" syntax
// ParseScope's single-return signature cannot express.
func TestParseScopeValue(t *testing.T) {
	cases := []struct {
		raw       string
		wantScope Scope
		wantName  string
		wantErr   bool
	}{
		{"", ScopeFleet, "", false},
		{"fleet", ScopeFleet, "", false},
		{"project", ScopeProject, "", false},
		{"project+general", ScopeProjectGeneral, "", false},
		{"theater", ScopeTheater, "", false},
		{"THEATER", ScopeTheater, "", false},
		{"theater:web-presence", ScopeTheater, "web-presence", false},
		{"THEATER:Web-Presence", ScopeTheater, "Web-Presence", false},
		{"  theater:  mobile  ", ScopeTheater, "mobile", false},
		{"theater:", "", "", true},
		{"theater:   ", "", "", true},
		{"bogus", "", "", true},
	}
	for _, c := range cases {
		scope, name, err := ParseScopeValue(c.raw)
		if c.wantErr {
			if err == nil {
				t.Errorf("ParseScopeValue(%q) = (%v, %v), want an error", c.raw, scope, name)
			}
			continue
		}
		if err != nil {
			t.Errorf("ParseScopeValue(%q) unexpected error: %v", c.raw, err)
			continue
		}
		if scope != c.wantScope || name != c.wantName {
			t.Errorf("ParseScopeValue(%q) = (%q, %q), want (%q, %q)", c.raw, scope, name, c.wantScope, c.wantName)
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

// --- Theater synergy #4 (2026-10-29): ScopeTheater / SearchScopedInSet ---

// TestSearchScopedTheaterRestrictsToAllowedSet is ScopeTheater's analog of
// TestSearchScopedProjectRestrictsToCaller: alpha+beta share a theater
// (modeled here as the allowed-project set resolveRecallScope would have
// computed from the registry -- this package has no registry access, so
// the set is always caller-resolved), gamma does not; gamma's lesson must
// never surface, and alpha's own lesson (the caller) must.
func TestSearchScopedTheaterRestrictsToAllowedSet(t *testing.T) {
	seedScopeFixture(t)
	allowed := map[string]bool{"alpha": true, "beta": true}
	results, err := SearchScopedInSet("retries lesson", "alpha", ScopeTheater, allowed, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	gotProjects := map[string]bool{}
	for _, r := range results {
		gotProjects[r.Project] = true
	}
	if !gotProjects["alpha"] || !gotProjects["beta"] {
		t.Errorf("theater scope: got projects %v, want alpha and beta", gotProjects)
	}
	if gotProjects["gamma"] || gotProjects[""] {
		t.Errorf("theater scope leaked a project outside the allowed set: %+v", results)
	}
}

// TestSearchScopedTheaterEmptyAllowedSetMatchesNothing pins the "an
// unresolved theater must never silently widen to fleet" invariant at the
// memory-package layer: a nil/empty allowedProjects set (what a caller
// passes when it never resolved one, e.g. by mistakenly calling
// SearchScopedWithTrace instead of SearchScopedInSetWithTrace for
// ScopeTheater) returns zero results, never every entry.
func TestSearchScopedTheaterEmptyAllowedSetMatchesNothing(t *testing.T) {
	seedScopeFixture(t)
	results, err := SearchScopedInSet("retries lesson", "alpha", ScopeTheater, nil, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("theater scope with no allowed-project set should match nothing, got %+v", results)
	}
}

// TestSearchScopedTheaterExcludesOptedOutProjectFromOthers mirrors
// TestSearchScopedExcludesOptedOutProjectFromOthers for ScopeTheater: the
// [memory] share opt-out is orthogonal to scope and must apply even when
// the opted-out project is INSIDE the allowed theater set.
func TestSearchScopedTheaterExcludesOptedOutProjectFromOthers(t *testing.T) {
	seedScopeFixture(t)
	allowed := map[string]bool{"alpha": true, "beta": true}
	excluded := map[string]bool{"beta": true}
	results, err := SearchScopedInSet("retries lesson", "alpha", ScopeTheater, allowed, excluded, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range results {
		if r.Project == "beta" {
			t.Fatalf("theater scope from alpha leaked beta's opted-out lesson despite shared theater membership: %+v", results)
		}
	}
	if len(results) != 1 || results[0].Project != "alpha" {
		t.Fatalf("theater scope with beta opted out: got %+v, want exactly alpha's own lesson", results)
	}

	// beta recalling itself (still within the same allowed set) must still
	// see its own lesson.
	fromBeta, err := SearchScopedInSet("retries lesson", "beta", ScopeTheater, allowed, excluded, 0)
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
		t.Errorf("beta recalling itself under theater scope should still see its own lesson despite its own opt-out: %+v", fromBeta)
	}
}

// TestSearchScopedWithTraceNeverUsesTheaterAllowlist pins
// SearchScopedWithTrace's documented contract: it always passes a nil
// allowed-project set, so a caller that (incorrectly) requests ScopeTheater
// through the plain, non-Set function gets zero results rather than an
// accidental fleet-wide widen.
func TestSearchScopedWithTraceNeverUsesTheaterAllowlist(t *testing.T) {
	seedScopeFixture(t)
	results, err := SearchScoped("retries lesson", "alpha", ScopeTheater, nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 0 {
		t.Fatalf("SearchScoped (no allowlist) under ScopeTheater should match nothing, got %+v", results)
	}
}
