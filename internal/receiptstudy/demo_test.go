package receiptstudy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const demoReportPath = "testdata/synthetic_demo_report.md"

// TestRegenerateSyntheticDemoReport is the env-gated reproducible-report
// command. COMMANDEM_RECEIPTSTUDY_DEMO=1 writes the synthetic demonstration
// report; without it, the test is a skip.
func TestRegenerateSyntheticDemoReport(t *testing.T) {
	if os.Getenv("COMMANDEM_RECEIPTSTUDY_DEMO") == "" {
		t.Skip("set COMMANDEM_RECEIPTSTUDY_DEMO=1 to (re)write the synthetic demonstration report")
	}
	md, err := SyntheticDemoMarkdown()
	if err != nil {
		t.Fatalf("SyntheticDemoMarkdown: %v", err)
	}
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		t.Fatalf("mkdir testdata: %v", err)
	}
	if err := os.WriteFile(demoReportPath, []byte(md), 0o644); err != nil {
		t.Fatalf("write demo report: %v", err)
	}
	t.Logf("wrote %s (%d bytes)", demoReportPath, len(md))
}

// TestSyntheticDemoReportIsReproducible proves the committed demonstration
// report matches a fresh regeneration byte-for-byte (fixed seeds + fixed
// timestamp), so the "one command" output stays reproducible.
func TestSyntheticDemoReportIsReproducible(t *testing.T) {
	committed, err := os.ReadFile(demoReportPath)
	if err != nil {
		t.Skipf("demo report not yet generated (%v); run COMMANDEM_RECEIPTSTUDY_DEMO=1 go test", err)
	}
	fresh, err := SyntheticDemoMarkdown()
	if err != nil {
		t.Fatalf("SyntheticDemoMarkdown: %v", err)
	}
	if string(committed) != fresh {
		t.Errorf("committed %s differs from a fresh regeneration; re-run COMMANDEM_RECEIPTSTUDY_DEMO=1 go test", filepath.Base(demoReportPath))
	}
	// Guard: the demonstration report must always carry the synthetic banner.
	if !strings.Contains(string(committed), "SYNTHETIC DEMONSTRATION DATA") {
		t.Error("the committed demo report lost its synthetic banner")
	}
}
