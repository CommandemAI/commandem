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

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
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

// --- Theater synergy #4 (2026-10-29): recall --scope theater[:<name>] ---

// theaterFixtureHome registers four projects under an isolated HOME: alpha
// and beta share the "web-presence" theater; gamma has no theater at all;
// delta belongs to BOTH "web-presence" and "mobile" (the multi-theater-
// membership case TheaterOfProject discloses as a union, never collapsed to
// one). Each project gets one lesson, named after it, so a test can assert
// exactly which lessons a scope resolution let through.
func theaterFixtureHome(t *testing.T) (home string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	// Campaigns/Theater live in the project's OWN in-repo commandem.toml
	// manifest (registry.ProjectCampaigns' LoadManifest fallback), not in
	// the lightweight registry entry Register() writes -- Register's
	// tomlProject carries no Campaigns field at all, matching
	// internal/registry/theater_test.go's theaterWriteProject pattern,
	// which this mirrors.
	register := func(name, manifestCampaigns string) string {
		dir := filepath.Join(home, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if manifestCampaigns != "" {
			body := "name = \"" + name + "\"\nworking_dir = \"" + dir + "\"\n\n" + manifestCampaigns
			if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatalf("register %s: %v", name, err)
		}
		if _, err := memory.Add(memory.Entry{Project: name, Text: name + " lesson about flaky retries"}); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	register("alpha", "[[campaign]]\ntitle = \"Site\"\ntheater = \"web-presence\"\n")
	register("beta", "[[campaign]]\ntitle = \"Marketing\"\ntheater = \"web-presence\"\n")
	register("gamma", "")
	register("delta", "[[campaign]]\ntitle = \"App\"\ntheater = \"mobile\"\n\n"+
		"[[campaign]]\ntitle = \"Landing\"\ntheater = \"web-presence\"\n")
	return home
}

// TestResolveRecallScopeTheaterDerivesFromCallerProject exercises the bare
// "theater" value (no explicit name): the caller's own theater membership
// is derived from the registry and used as the allowed-project set.
func TestResolveRecallScopeTheaterDerivesFromCallerProject(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("theater", "alpha", support.Preferences{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scope != memory.ScopeTheater {
		t.Fatalf("scope = %q, want theater", res.Scope)
	}
	if len(res.Theaters) != 1 || res.Theaters[0] != "web-presence" {
		t.Errorf("Theaters = %v, want [web-presence]", res.Theaters)
	}
	if !res.allowedProjects["alpha"] || !res.allowedProjects["beta"] {
		t.Errorf("allowedProjects = %v, want alpha and beta (both in web-presence)", res.allowedProjects)
	}
	if res.allowedProjects["gamma"] {
		t.Errorf("allowedProjects = %v, should not include gamma (no theater)", res.allowedProjects)
	}
	if !strings.Contains(res.Reason, "web-presence") {
		t.Errorf("reason should disclose the matched theater: %q", res.Reason)
	}
}

// TestResolveRecallScopeTheaterUnionsMultipleMemberships pins the "disclosed
// union, never collapsed to one" behavior for a project (delta) whose own
// Campaigns span more than one theater.
func TestResolveRecallScopeTheaterUnionsMultipleMemberships(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("theater", "delta", support.Preferences{})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Theaters) != 2 {
		t.Fatalf("Theaters = %v, want both mobile and web-presence", res.Theaters)
	}
	// delta's own theaters pull in alpha+beta (web-presence) too -- the
	// union is disclosed, not silently narrowed to just one.
	for _, want := range []string{"alpha", "beta", "delta"} {
		if !res.allowedProjects[want] {
			t.Errorf("allowedProjects = %v, want %s present (union of delta's theaters)", res.allowedProjects, want)
		}
	}
	if res.allowedProjects["gamma"] {
		t.Errorf("allowedProjects = %v, should not include gamma", res.allowedProjects)
	}
}

// TestResolveRecallScopeTheaterDegradesWhenCallerInNoTheater pins the task's
// explicit requirement: "a caller project in no theater degrades to fleet,
// and that degradation is disclosed."
func TestResolveRecallScopeTheaterDegradesWhenCallerInNoTheater(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("theater", "gamma", support.Preferences{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scope != memory.ScopeFleet {
		t.Errorf("scope = %q, want fleet (degraded)", res.Scope)
	}
	if !strings.Contains(res.Reason, "gamma") || !strings.Contains(res.Reason, "no theater") {
		t.Errorf("reason should disclose why gamma degraded to fleet: %q", res.Reason)
	}
	if res.allowedProjects != nil {
		t.Errorf("a degraded resolution must not carry a stale allowed-project set: %v", res.allowedProjects)
	}
}

// TestResolveRecallScopeTheaterDegradesWithoutCallerProject covers the
// bare "theater" value with no determinable caller project at all (e.g.
// `commandem recall --scope theater` run outside any registered project).
func TestResolveRecallScopeTheaterDegradesWithoutCallerProject(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("theater", "", support.Preferences{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scope != memory.ScopeFleet {
		t.Errorf("scope = %q, want fleet (degraded)", res.Scope)
	}
	if !strings.Contains(res.Reason, "no project could be determined") {
		t.Errorf("reason should disclose the missing caller project: %q", res.Reason)
	}
}

// TestResolveRecallScopeExplicitNamedTheaterIndependentOfCaller pins
// "theater:<name>" as independent of the caller's own membership: gamma (in
// no theater of its own) can still explicitly scope to "web-presence".
func TestResolveRecallScopeExplicitNamedTheaterIndependentOfCaller(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("theater:web-presence", "gamma", support.Preferences{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scope != memory.ScopeTheater {
		t.Fatalf("scope = %q, want theater", res.Scope)
	}
	if len(res.Theaters) != 1 || res.Theaters[0] != "web-presence" {
		t.Errorf("Theaters = %v, want [web-presence]", res.Theaters)
	}
	if !res.allowedProjects["alpha"] || !res.allowedProjects["beta"] || !res.allowedProjects["delta"] {
		t.Errorf("allowedProjects = %v, want alpha, beta, delta (all in web-presence)", res.allowedProjects)
	}
	if !strings.Contains(res.Reason, "--scope=theater:web-presence") {
		t.Errorf("reason should name the --scope flag as the decider: %q", res.Reason)
	}
}

// TestResolveRecallScopeExplicitUnknownTheaterErrorsLoudly pins the
// "a typo in a value you just typed should be loud" rule for an EXPLICIT
// --scope theater:<name> naming a theater the registry has never heard of.
func TestResolveRecallScopeExplicitUnknownTheaterErrorsLoudly(t *testing.T) {
	theaterFixtureHome(t)

	_, err := resolveRecallScope("theater:does-not-exist", "alpha", support.Preferences{})
	if err == nil {
		t.Fatal("an unknown explicit theater name should error, not silently degrade")
	}
	if !strings.Contains(err.Error(), "does-not-exist") {
		t.Errorf("error should name the unknown theater: %v", err)
	}
}

// TestResolveRecallScopePreferenceUnknownTheaterDegradesSilently mirrors the
// existing "bad preference value degrades to fleet, discloses why" test for
// the ordinary scopes: an unknown theater reached via the recall_scope
// PREFERENCE (not the flag) must never hard-fail recall.
func TestResolveRecallScopePreferenceUnknownTheaterDegradesSilently(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("", "alpha", support.Preferences{RecallScope: "theater:does-not-exist"})
	if err != nil {
		t.Fatalf("a bad preference value must degrade, not error: %v", err)
	}
	if res.Scope != memory.ScopeFleet {
		t.Errorf("scope = %q, want fleet (degraded)", res.Scope)
	}
	if !strings.Contains(res.Reason, "recall_scope preference") {
		t.Errorf("reason should name the preference as the decider: %q", res.Reason)
	}
}

// TestResolveRecallScopePreferenceTheater exercises the recall_scope
// PREFERENCE set to the bare "theater" value (no --scope flag given).
func TestResolveRecallScopePreferenceTheater(t *testing.T) {
	theaterFixtureHome(t)

	res, err := resolveRecallScope("", "beta", support.Preferences{RecallScope: "theater"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Scope != memory.ScopeTheater {
		t.Fatalf("scope = %q, want theater", res.Scope)
	}
	if !res.allowedProjects["alpha"] || !res.allowedProjects["beta"] {
		t.Errorf("allowedProjects = %v, want alpha and beta", res.allowedProjects)
	}
}

// TestCmdRecallScopeTheaterEndToEnd drives the real `commandem recall` CLI
// (execVerb) under --scope theater: from inside alpha, it must see beta
// (shared theater) and never gamma (no theater) or the share-opted-out
// project, matching the SAME [memory] share opt-out every other scope
// already honors.
func TestCmdRecallScopeTheaterEndToEnd(t *testing.T) {
	home := theaterFixtureHome(t)
	alphaDir := filepath.Join(home, "alpha")
	gammaDir := filepath.Join(home, "gamma")

	t.Chdir(alphaDir)
	code, out := execVerb(t, "recall", "flaky retries lesson", "--scope", "theater", "--json")
	if code != 0 {
		t.Fatalf("recall --scope theater exited %d: %s", code, out)
	}
	if !strings.Contains(out, "alpha lesson") {
		t.Fatalf("recall --scope theater from alpha should see its own lesson:\n%s", out)
	}
	if !strings.Contains(out, "beta lesson") {
		t.Fatalf("recall --scope theater from alpha should see beta's lesson (shared theater):\n%s", out)
	}
	if strings.Contains(out, "gamma lesson") {
		t.Fatalf("recall --scope theater from alpha should NOT see gamma's lesson (no theater):\n%s", out)
	}
	var parsed struct {
		Scope struct {
			Scope    string   `json:"scope"`
			Theaters []string `json:"theaters"`
			Reason   string   `json:"reason"`
		} `json:"scope"`
	}
	if err := json.Unmarshal([]byte(out), &parsed); err != nil {
		t.Fatalf("recall --json output did not parse: %v\n%s", err, out)
	}
	if parsed.Scope.Scope != "theater" {
		t.Errorf("JSON scope.scope = %q, want theater", parsed.Scope.Scope)
	}
	if len(parsed.Scope.Theaters) != 1 || parsed.Scope.Theaters[0] != "web-presence" {
		t.Errorf("JSON scope.theaters = %v, want [web-presence]", parsed.Scope.Theaters)
	}
	if parsed.Scope.Reason == "" {
		t.Error("JSON scope.reason should be non-empty (self-describing output)")
	}

	t.Chdir(gammaDir)
	code, out = execVerb(t, "recall", "flaky retries lesson", "--scope", "theater", "--json")
	if code != 0 {
		t.Fatalf("recall --scope theater exited %d: %s", code, out)
	}
	if !strings.Contains(out, "gamma lesson") {
		t.Fatalf("recall --scope theater from gamma (no theater, degraded to fleet) should still see its own lesson:\n%s", out)
	}
	if !strings.Contains(out, "alpha lesson") {
		t.Fatalf("recall --scope theater from gamma should degrade to fleet-wide (see alpha too):\n%s", out)
	}
}

// TestRecallScopeStderrLineTheaterIsFlat is the pre-demo audit fix
// (2026-10-29): the stderr disclosure for a theater resolution used to
// nest THREE layers of parens and repeat the word "theater" ("recall
// scope: theater (--scope=theater:web-presence (theater "web-presence",
// 6 project(s)))"), because resolveTheaterScope's own Reason is already a
// parenthesized clause and the print site wrapped it in a second,
// identical-shaped layer. This pins the flat, single-paren rendering.
func TestRecallScopeStderrLineTheaterIsFlat(t *testing.T) {
	res := recallScopeResolution{
		Scope:           memory.ScopeTheater,
		Theaters:        []string{"web-presence"},
		allowedProjects: map[string]bool{"demo.tech": true},
		Reason:          `--scope=theater:web-presence (theater "web-presence", 1 project(s))`,
	}
	got := recallScopeStderrLine(res)
	want := `theater "web-presence" (1 project; set by --scope)`
	if got != want {
		t.Fatalf("recallScopeStderrLine = %q, want %q", got, want)
	}
	if strings.Count(got, "(") != 1 || strings.Count(got, ")") != 1 {
		t.Fatalf("recallScopeStderrLine must never nest parens: %q", got)
	}
}

// TestRecallScopeStderrLineTheaterPluralAndMultiple covers the plural
// project count and the multi-theater union case (a caller belonging to
// more than one theater), and that a preference-driven (not --scope-flag)
// resolution names the preference instead.
func TestRecallScopeStderrLineTheaterPluralAndMultiple(t *testing.T) {
	res := recallScopeResolution{
		Scope:           memory.ScopeTheater,
		Theaters:        []string{"clients", "internal-only"},
		allowedProjects: map[string]bool{"a": true, "b": true},
		Reason:          `recall_scope preference = theater (demo belongs to theater(s) clients, internal-only, 2 project(s))`,
	}
	got := recallScopeStderrLine(res)
	want := `theaters "clients", "internal-only" (2 projects; set by the recall_scope preference)`
	if got != want {
		t.Fatalf("recallScopeStderrLine = %q, want %q", got, want)
	}
}

// TestRecallScopeStderrLineNonTheaterUnchanged: every non-theater scope
// (and a theater resolution that degraded to fleet, which clears Theaters)
// keeps the exact prior "scope (reason)" format -- this fix is scoped to
// the one shape that was actually broken.
func TestRecallScopeStderrLineNonTheaterUnchanged(t *testing.T) {
	res := recallScopeResolution{Scope: memory.ScopeFleet, Reason: "recall_scope preference unset; built-in default is fleet"}
	got := recallScopeStderrLine(res)
	want := `fleet (recall_scope preference unset; built-in default is fleet)`
	if got != want {
		t.Fatalf("recallScopeStderrLine = %q, want %q", got, want)
	}
}
