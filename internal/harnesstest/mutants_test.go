package harnesstest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMutantAnchors is cheap and always runs: every anchored edit must apply
// to the current source exactly once (a patch that no longer applies is a
// failed control).
func TestMutantAnchors(t *testing.T) {
	repo, err := RepoRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range Mutants() {
		raw, err := os.ReadFile(filepath.Join(repo, m.File))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ApplyEdits(string(raw), m.Edits); err != nil {
			t.Errorf("%s %s: %v", m.ID, m.Name, err)
		}
	}
}

// TestMutants builds each broken binary and requires its named checks to turn
// red (C5). Gated: 14 builds are too heavy for the default run.
func TestMutants(t *testing.T) {
	if os.Getenv("COMMANDEM_HARNESS_MUTANTS") != "1" {
		t.Skip("set COMMANDEM_HARNESS_MUTANTS=1 (run through `commandem slot run --label harness-mutants`)")
	}
	repo, err := RepoRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	only := os.Getenv("COMMANDEM_HARNESS_MUTANT")
	work := t.TempDir()
	for _, m := range Mutants() {
		if only != "" && !strings.Contains(","+only+",", ","+m.ID+",") {
			continue
		}
		m := m
		t.Run(m.ID+"_"+m.Name, func(t *testing.T) {
			bin := filepath.Join(work, m.ID+"-commandem")
			if err := BuildMutant(repo, m, work, bin); err != nil {
				t.Fatal(err)
			}
			red := map[string]bool{}
			for _, id := range m.Scenarios {
				tr := RunScenario(Find(id), Config{Bin: bin, Seed: 20261113})
				for _, r := range Evaluate(tr) {
					t.Logf("%s %s %s", r.ID, r.Verdict, r.Evidence)
					if countsAsRed(r.Verdict) {
						red[r.ID] = true
					}
				}
			}
			for _, id := range m.MustRed {
				if !red[id] {
					t.Errorf("%s %s: check %s stayed green; it is not a gate for this mutant", m.ID, m.Name, id)
				}
			}
		})
	}
}

// A mutant that merely breaks the run (INFRA) must not "convict" its check: only
// a FAIL verdict is red.
func TestOnlyFailCountsAsRed(t *testing.T) {
	if !countsAsRed(Fail) || countsAsRed(Infra) || countsAsRed(Pass) || countsAsRed(NotExercised) {
		t.Fatal("countsAsRed must be true for Fail only")
	}
}
