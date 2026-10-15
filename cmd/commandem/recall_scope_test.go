package main

// Tests for recall-scope precedence (D10, 2026-10-15) and the per-project
// [memory] share opt-out, end to end through the real `commandem recall`
// CLI (execVerb drives the actual cobra tree + flag parsing).

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Scarcrux/commandem/internal/memory"
	"github.com/Scarcrux/commandem/internal/privacy"
	"github.com/Scarcrux/commandem/internal/registry"
	"github.com/Scarcrux/commandem/internal/support"
)

// TestRecallScopePrefsLockstep pins support.ValidRecallScopes (a necessary
// duplicate of memory.Scopes() -- support cannot import memory, the same
// reason HooksPref duplicates registry.HooksConfig) against the real Scope
// enum, the same discipline internal/agents.TestPrefsModeNamesLockstep
// applies to ValidModeNames. A future Scope value added to one without the
// other fails here instead of drifting silently.
func TestRecallScopePrefsLockstep(t *testing.T) {
	scopes := memory.Scopes()
	if len(support.ValidRecallScopes) != len(scopes) {
		t.Fatalf("support.ValidRecallScopes (%d) and memory.Scopes() (%d) differ in size",
			len(support.ValidRecallScopes), len(scopes))
	}
	for _, s := range scopes {
		if !support.ValidRecallScopes[string(s)] {
			t.Errorf("memory.Scope %q is valid but missing from support.ValidRecallScopes", s)
		}
	}
}

// TestResolveRecallScopePrecedence is the RED/GREEN layer test for the
// documented precedence chain: an explicit --scope always wins over the
// preference; the preference applies when no flag is given; neither set
// defaults to fleet; an explicit bad value is a real error; a bad PREFERENCE
// value degrades to fleet with a disclosed reason instead of erroring; and a
// project/project+general scope with no caller project degrades to fleet,
// also disclosed.
func TestResolveRecallScopePrecedence(t *testing.T) {
	t.Run("explicit flag wins over preference", func(t *testing.T) {
		res, err := resolveRecallScope("project", "alpha", support.Preferences{RecallScope: "fleet"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Scope != memory.ScopeProject {
			t.Errorf("scope = %q, want project", res.Scope)
		}
		if !strings.Contains(res.Reason, "--scope") {
			t.Errorf("reason should name the --scope flag as the decider: %q", res.Reason)
		}
	})

	t.Run("preference applies when no flag given", func(t *testing.T) {
		res, err := resolveRecallScope("", "alpha", support.Preferences{RecallScope: "project+general"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Scope != memory.ScopeProjectGeneral {
			t.Errorf("scope = %q, want project+general", res.Scope)
		}
		if !strings.Contains(res.Reason, "recall_scope preference") {
			t.Errorf("reason should name the preference as the decider: %q", res.Reason)
		}
	})

	t.Run("neither set defaults to fleet", func(t *testing.T) {
		res, err := resolveRecallScope("", "alpha", support.Preferences{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Scope != memory.ScopeFleet {
			t.Errorf("scope = %q, want fleet", res.Scope)
		}
	})

	t.Run("explicit bad value errors loudly", func(t *testing.T) {
		if _, err := resolveRecallScope("bogus", "alpha", support.Preferences{}); err == nil {
			t.Error("an invalid explicit --scope should error, not silently fall back")
		}
	})

	t.Run("bad preference value degrades to fleet, discloses why", func(t *testing.T) {
		res, err := resolveRecallScope("", "alpha", support.Preferences{RecallScope: "bogus"})
		if err != nil {
			t.Fatalf("a corrupt preference must degrade, not error: %v", err)
		}
		if res.Scope != memory.ScopeFleet {
			t.Errorf("scope = %q, want fleet (degraded)", res.Scope)
		}
		if !strings.Contains(res.Reason, "invalid") {
			t.Errorf("reason should disclose the invalid preference: %q", res.Reason)
		}
	})

	t.Run("project scope with no caller project degrades to fleet, discloses why", func(t *testing.T) {
		res, err := resolveRecallScope("project", "", support.Preferences{})
		if err != nil {
			t.Fatal(err)
		}
		if res.Scope != memory.ScopeFleet {
			t.Errorf("scope = %q, want fleet (degraded, no caller project)", res.Scope)
		}
		if !strings.Contains(res.Reason, "no project could be determined") {
			t.Errorf("reason should disclose the degrade: %q", res.Reason)
		}
	})
}

// recallFixtureHome registers two projects (alpha, beta) under an isolated
// HOME and returns their working dirs. beta is privacy-sensitive
// (confidential) and so defaults to [memory] share=false via
// registry.MemorySharedOrDefault -- the adversarial case the owner's
// instruction specifically asked for.
func recallFixtureHome(t *testing.T) (home, alphaDir, betaDir string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	alphaDir = filepath.Join(home, "alpha")
	betaDir = filepath.Join(home, "beta")
	for _, d := range []string{alphaDir, betaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "alpha", WorkingDir: alphaDir}); err != nil {
		t.Fatalf("register alpha: %v", err)
	}
	if _, err := registry.Register(registry.ProjectConfig{
		Name:       "beta",
		WorkingDir: betaDir,
		Privacy:    privacy.ProjectPolicy{Classification: privacy.ClassificationConfidential},
	}); err != nil {
		t.Fatalf("register beta: %v", err)
	}
	if _, err := memory.Add(memory.Entry{Project: "alpha", Text: "alpha lesson about flaky retries"}); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Add(memory.Entry{Project: "beta", Text: "beta lesson about flaky retries"}); err != nil {
		t.Fatal(err)
	}
	return home, alphaDir, betaDir
}

// TestExcludedSharingProjectsHidesPrivacySensitiveDefault pins
// excludedSharingProjects against the registry built above: beta
// (confidential, no explicit [memory] share) must be in the excluded set;
// alpha (ordinary) must not.
func TestExcludedSharingProjectsHidesPrivacySensitiveDefault(t *testing.T) {
	recallFixtureHome(t)
	excluded := excludedSharingProjects()
	if !excluded["beta"] {
		t.Errorf("excluded set = %v, want beta present (privacy-sensitive default)", excluded)
	}
	if excluded["alpha"] {
		t.Errorf("excluded set = %v, want alpha absent (ordinary project)", excluded)
	}
}

// TestCmdRecallHidesOptedOutProjectFromOtherCallers is the end-to-end
// ADVERSARIAL test the owner's instruction specifically asked for ("test it
// adversarially"): run the REAL `commandem recall` CLI (execVerb drives the
// actual cobra tree) from inside alpha's directory and confirm beta's
// privacy-sensitive, opted-out lesson never surfaces -- while alpha's own
// lesson does, and beta can still see its OWN lesson when it recalls itself.
func TestCmdRecallHidesOptedOutProjectFromOtherCallers(t *testing.T) {
	_, alphaDir, betaDir := recallFixtureHome(t)

	t.Chdir(alphaDir)
	code, out := execVerb(t, "recall", "flaky retries lesson", "--json")
	if code != 0 {
		t.Fatalf("recall from alpha exited %d: %s", code, out)
	}
	if strings.Contains(out, "beta lesson") {
		t.Fatalf("recall from alpha leaked beta's opted-out (privacy-sensitive) lesson:\n%s", out)
	}
	if !strings.Contains(out, "alpha lesson") {
		t.Fatalf("recall from alpha should still surface its own lesson:\n%s", out)
	}

	// beta recalling ITSELF must still see its own lesson -- the opt-out
	// hides beta from OTHERS, never from itself.
	t.Chdir(betaDir)
	code, out = execVerb(t, "recall", "flaky retries lesson", "--json")
	if code != 0 {
		t.Fatalf("recall from beta exited %d: %s", code, out)
	}
	if !strings.Contains(out, "beta lesson") {
		t.Fatalf("beta recalling itself should still see its own lesson despite its own opt-out:\n%s", out)
	}
}

// TestCmdRecallScopeFlagRestrictsToCallerProject exercises the --scope CLI
// override end to end: from inside alpha, --scope project must exclude
// beta's lesson even though beta HASN'T opted out of anything (this is the
// SCOPE dimension, independent of the share opt-out dimension pinned above).
func TestCmdRecallScopeFlagRestrictsToCallerProject(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	alphaDir := filepath.Join(home, "alpha")
	betaDir := filepath.Join(home, "beta")
	for _, d := range []string{alphaDir, betaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"alpha", "beta"} {
		dir := filepath.Join(home, name)
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
	}
	if _, err := memory.Add(memory.Entry{Project: "alpha", Text: "alpha lesson about flaky retries"}); err != nil {
		t.Fatal(err)
	}
	if _, err := memory.Add(memory.Entry{Project: "beta", Text: "beta lesson about flaky retries"}); err != nil {
		t.Fatal(err)
	}

	t.Chdir(alphaDir)

	// Default (fleet) sees both.
	code, out := execVerb(t, "recall", "flaky retries lesson", "--json")
	if code != 0 {
		t.Fatalf("recall exited %d: %s", code, out)
	}
	if !strings.Contains(out, "alpha lesson") || !strings.Contains(out, "beta lesson") {
		t.Fatalf("default fleet scope should see both projects:\n%s", out)
	}

	// --scope project sees only alpha's own lesson.
	code, out = execVerb(t, "recall", "flaky retries lesson", "--scope", "project", "--json")
	if code != 0 {
		t.Fatalf("recall --scope project exited %d: %s", code, out)
	}
	if strings.Contains(out, "beta lesson") {
		t.Fatalf("--scope project should exclude beta's lesson:\n%s", out)
	}
	if !strings.Contains(out, "alpha lesson") {
		t.Fatalf("--scope project should still see alpha's own lesson:\n%s", out)
	}
	var parsed struct {
		Scope struct {
			Scope  string `json:"scope"`
			Reason string `json:"reason"`
		} `json:"scope"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("recall --json output did not parse: %v\n%s", err, out)
	}
	if parsed.Scope.Scope != "project" {
		t.Errorf("JSON scope.scope = %q, want project", parsed.Scope.Scope)
	}
	if parsed.Scope.Reason == "" {
		t.Error("JSON scope.reason should be non-empty (self-describing output)")
	}
}
