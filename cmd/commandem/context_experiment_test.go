package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/experiment"
)

func TestContextContrastAppearsAsNoSpendExperimentDraft(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	m := contextmanifest.New("run-context", "", 1, "codex", "fixture", "high", "P", "work", 100)
	m.Entries = []contextmanifest.Entry{contextmanifest.TextEntry("delivered", "memory_seed", "seed", "context", "P", "work", "mission", nil)}
	contrast, err := contextmanifest.ForkContrast(m, m.Entries[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	index := experiment.Index{Suites: []experiment.Suite{}}
	appendContextContrasts(&index)
	if len(index.Suites) != 1 {
		t.Fatalf("suites = %+v", index.Suites)
	}
	suite := index.Suites[0]
	if suite.Name != contrast.ID || suite.Decision != "pending" || suite.Claim != "descriptive" || len(suite.Cells) != 0 || suite.ProtocolHashActual != contrast.ManifestRevision {
		t.Fatalf("suite = %+v", suite)
	}
}
