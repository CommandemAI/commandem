package modelpool

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/usagefleet"
)

func TestAntigravityTierObservationIsScopedToManagedProfileGeneration(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	profile := agentaccount.Profile{Name: "work", Home: filepath.Join(root, "profile"), Managed: true, CreatedAt: time.Now().Add(-time.Minute)}
	models := []string{"gemini-4-carbon", "gemini-4-hydrogen", "gemini-pro-orchestrator", "gemini-3.1-flash-lite"}
	BeginAntigravityCatalogObservation(profile)(models)
	now := time.Now()
	if got := ReadAntigravityTierCatalog(profile, now); !slices.Equal(got, models[:2]) {
		t.Fatalf("stored only approved families: got %v", got)
	}
	recreated := profile
	recreated.CreatedAt = now
	if got := ReadAntigravityTierCatalog(recreated, now); len(got) != 0 {
		t.Fatalf("same nickname on a different profile generation reused catalog %v", got)
	}
	legacy := profile
	legacy.CreatedAt = time.Time{}
	BeginAntigravityCatalogObservation(legacy)(models)
	if got := ReadAntigravityTierCatalog(legacy, now); len(got) != 0 {
		t.Fatalf("generation-less profile reused catalog %v", got)
	}
	other := profile
	other.Name = "other"
	raw, err := os.ReadFile(antigravityCatalogPath(profile))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(antigravityCatalogPath(other), raw, 0600); err != nil {
		t.Fatal(err)
	}
	if got := ReadAntigravityTierCatalog(other, now); len(got) != 0 {
		t.Fatalf("copied catalog claimed another profile: %v", got)
	}
	BeginAntigravityCatalogObservation(profile)(nil)
	if got := ReadAntigravityTierCatalog(profile, now); len(got) != 0 {
		t.Fatalf("unavailable observation failed to clear previous hint: %v", got)
	}
}

func TestCustomModelPoolKeepsItsDeclaredRoutes(t *testing.T) {
	cfg, err := Parse([]byte("[[pool]]\ntier='worker'\n[[pool.entry]]\nagent='codex'\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := Pick("worker", Inputs{
		Pools:               cfg.Merged(),
		AntigravityCatalogs: map[string][]string{"work": {"gemini-4-neon"}},
	})
	if got.Agent != "codex" || len(got.Considered) != 1 {
		t.Fatalf("explicit pool unexpectedly changed: %+v", got)
	}
}

func TestAntigravityTierMatchesEffortSuffixedCatalogSlugs(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	profile := agentaccount.Profile{
		Name:      "work",
		Home:      filepath.Join(root, "profile"),
		Managed:   true,
		CreatedAt: time.Now().Add(-time.Minute),
	}
	liveCatalog := []string{
		"gemini-4-neon-high",
		"gemini-4-neon-medium",
		"gemini-4-carbon-medium",
		"gemini-4-carbon-high",
		"gemini-4-hydrogen-medium",
		"gemini-4-hydrogen-low",
		"gemini-pro-orchestrator",
		"claude-opus-5-5-high",
	}
	BeginAntigravityCatalogObservation(profile)(liveCatalog)
	got := ReadAntigravityTierCatalog(profile, time.Now())
	for _, want := range []string{
		"gemini-4-carbon-high",
		"gemini-4-carbon-medium",
		"gemini-4-neon-medium",
		"gemini-4-neon-high",
		"gemini-4-hydrogen-medium",
		"gemini-4-hydrogen-low",
	} {
		if !slices.Contains(got, want) {
			t.Fatalf("expected %q in observed tier catalog, got %v", want, got)
		}
	}
	for _, unwanted := range []string{"gemini-pro-orchestrator", "claude-opus-5-5-high"} {
		if slices.Contains(got, unwanted) {
			t.Fatalf("unexpected non-tier model %q in observed catalog %v", unwanted, got)
		}
	}

	assertPick := func(tier string, catalog []string, wantModel string) {
		t.Helper()
		entries := antigravityTierEntries(tier, Inputs{
			AntigravityCatalogs: map[string][]string{"work": catalog},
		})
		if len(entries) != 1 || entries[0].Model != wantModel {
			t.Fatalf("tier %q with %v: got %+v, want model %q", tier, catalog, entries, wantModel)
		}
	}
	assertPick("super", got, "gemini-4-carbon-high")
	assertPick("research", got, "gemini-4-carbon-high")
	assertPick("worker", got, "gemini-4-neon-medium")
	assertPick("worker", []string{"gemini-4-hydrogen-medium", "gemini-4-hydrogen-low"}, "gemini-4-hydrogen-medium")
	assertPick("trivial", got, "gemini-4-hydrogen-low")
}

func TestAntigravityLimitAtWithNilUsedPctIsIneligible(t *testing.T) {
	now := time.Date(2026, 12, 3, 23, 0, 0, 0, time.UTC)
	cfg, err := Parse([]byte("[[pool]]\ntier='worker'\n[[pool.entry]]\nagent='antigravity'\nmodel='gemini-4-neon-medium'\naccounts=['work','spare']\n"))
	if err != nil {
		t.Fatal(err)
	}
	in := Inputs{
		Now:   now,
		Pools: cfg.Merged(),
		Rows: []usagefleet.Row{
			{
				Provider:   "antigravity",
				Account:    "work",
				Kind:       "subscription",
				Window:     "plan",
				Evidence:   usagefleet.EvidenceReported,
				LimitState: usagefleet.LimitAt,
				ResetsAt:   now.Add(30 * time.Minute).Format(time.RFC3339),
			},
			{
				Provider:   "antigravity",
				Account:    "spare",
				Kind:       "subscription",
				Window:     "plan",
				Evidence:   usagefleet.EvidenceUnreported,
				LimitState: usagefleet.LimitUnknown,
			},
		},
	}
	choice := Pick("worker", in)
	var workState string
	for _, c := range choice.Considered {
		if c.Candidate.Account == "work" {
			workState = c.State
		}
	}
	if workState != StateIneligible {
		t.Fatalf("expected limited Antigravity account 'work' to be %q, got %q (choice=%+v)", StateIneligible, workState, choice)
	}
	if choice.Account == "work" {
		t.Fatalf("limited Antigravity account 'work' must not be picked: %+v", choice)
	}
}
