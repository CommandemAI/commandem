package codescan

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// redirectSupport points support.Dir() at a temp HOME so these tests touch a
// throwaway codescan.json, never the real one (mirrors vulnscan's helper).
func redirectSupport(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	dir := filepath.Join(home, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "codescan.json")
}

func TestStateRoundTrip(t *testing.T) {
	redirectSupport(t)
	now := time.Now().UTC().Truncate(time.Second)
	findings := []Finding{
		{RuleID: "py-os-system", Language: "python", Category: "injection", Severity: SeverityHigh, Path: "app.py", Line: 4},
	}
	err := MutateState(func(s *State) {
		s.Projects["api"] = BuildProjectScan(now, 12, findings)
	})
	if err != nil {
		t.Fatalf("MutateState: %v", err)
	}
	got := LoadState()
	ps, ok := got.Projects["api"]
	if !ok {
		t.Fatal("api not persisted")
	}
	if ps.Counts.High != 1 || len(ps.Findings) != 1 {
		t.Errorf("round-trip lost data: %+v", ps)
	}
	if ps.FilesScanned != 12 {
		t.Errorf("FilesScanned = %d, want 12", ps.FilesScanned)
	}
	if got.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("schema version = %d, want %d", got.SchemaVersion, CurrentSchemaVersion)
	}
}

// A corrupt codescan.json is quarantined, not silently returned empty and
// then overwritten (the state-file resilience doctrine, CLAUDE.md).
func TestLoadStateQuarantinesCorrupt(t *testing.T) {
	p := redirectSupport(t)
	if err := os.WriteFile(p, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := LoadState()
	if len(s.Projects) != 0 {
		t.Errorf("expected empty state from corrupt file, got %+v", s.Projects)
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Errorf("expected corrupt file quarantined to %s.corrupt: %v", p, err)
	}
}

// MutateState refuses to rewrite a file stamped by a newer schema version --
// the additive-only + schema-ceiling contract (CLAUDE.md).
func TestMutateStateRefusesNewerSchema(t *testing.T) {
	p := redirectSupport(t)
	s := State{SchemaVersion: CurrentSchemaVersion + 1, Projects: map[string]ProjectScan{}}
	data, _ := json.MarshalIndent(s, "", "  ")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	err := MutateState(func(s *State) {
		s.Projects["x"] = ProjectScan{}
	})
	if err == nil {
		t.Fatal("expected MutateState to refuse rewriting a newer-schema file")
	}
}

// BuildProjectScan caps stored findings and discloses truncation, while
// counting severities over the FULL set so attention/the rollup stay
// accurate even when the detail list is capped.
func TestBuildProjectScanTruncates(t *testing.T) {
	var findings []Finding
	for i := 0; i < maxStoredFindings+10; i++ {
		findings = append(findings, Finding{RuleID: "py-os-system", Severity: SeverityHigh, Line: i + 1})
	}
	ps := BuildProjectScan(time.Now(), 1, findings)
	if !ps.Truncated {
		t.Error("expected Truncated=true when findings exceed the cap")
	}
	if len(ps.Findings) != maxStoredFindings {
		t.Errorf("stored findings = %d, want %d", len(ps.Findings), maxStoredFindings)
	}
	if ps.Counts.High != maxStoredFindings+10 {
		t.Errorf("Counts.High = %d, want %d (counts must cover the FULL set, not the capped one)",
			ps.Counts.High, maxStoredFindings+10)
	}
}
