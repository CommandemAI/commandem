package main

import (
	"os"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestDoctorArchivedFailureCoverageLine(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	c := archivedFailureCoverage()
	if c["state"] != string(agents.CoverageAvailable) {
		t.Fatalf("fresh home: %v", c)
	}
	// An archive with no summary (an older binary wrote it) is unavailable and
	// the line says so without failing.
	if err := os.WriteFile(support.Path("runs_archive.jsonl"), []byte("{\"run_id\":\"a\",\"phase\":\"failed\"}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c = archivedFailureCoverage()
	if c["state"] != string(agents.CoverageUnavailable) || !strings.Contains(archivedFailureCoverageText(c), "unavailable") {
		t.Fatalf("got %v / %q", c, archivedFailureCoverageText(c))
	}
}
