package main

import (
	"slices"
	"testing"

	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// Fable is an account-level entitlement. The static floor (no readable
// catalog) must not offer it: a phone choosing it on an account without it
// would send a model claude rejects. Evidence of entitlement is the CLI's own
// per-account model-catalog cache listing the fable alias.
func TestClaudeFloorOmitsFableWithoutCatalogEvidence(t *testing.T) {
	models, _, _ := claudeModelsForOptions(claude.ModelCatalog{})
	if slices.Contains(models, "fable") {
		t.Fatalf("floor offers fable with no catalog evidence: %v", models)
	}
	for _, want := range []string{"sonnet", "opus", "haiku"} {
		if !slices.Contains(models, want) {
			t.Fatalf("floor lost %q: %v", want, models)
		}
	}
}

func TestClaudeFloorAddsFableWhenCatalogListsIt(t *testing.T) {
	cat := claude.ModelCatalog{Entries: []claude.ModelEntry{{ID: "claude-fable-5", Alias: "fable", Section: "overflow"}}}
	models, _, _ := claudeModelsForOptions(cat)
	if !slices.Contains(models, "fable") {
		t.Fatalf("catalog lists fable but floor omits it: %v", models)
	}
}
