package vulnscan

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// redirectSupport points support.Dir() at a temp HOME so these tests touch a
// throwaway vulnscan.json, never the real one (mirrors monitor's helper).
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
	return filepath.Join(dir, "vulnscan.json")
}

func TestStateRoundTrip(t *testing.T) {
	redirectSupport(t)
	now := time.Now().UTC().Truncate(time.Second)
	err := MutateState(func(s *VulnState) {
		s.Projects["api"] = ProjectVulns{
			ScannedAt: now,
			Counts:    Counts{Critical: 1, Total: 1},
			Findings: []StoredFinding{
				{Finding: Finding{ID: "CVE-1", Package: "p", Version: "1", Severity: SeverityCritical}, FirstSeen: now},
			},
		}
	})
	if err != nil {
		t.Fatalf("MutateState: %v", err)
	}
	got := LoadState()
	pv, ok := got.Projects["api"]
	if !ok {
		t.Fatal("api not persisted")
	}
	if pv.Counts.Critical != 1 || len(pv.Findings) != 1 {
		t.Errorf("round-trip lost data: %+v", pv)
	}
	if got.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("schema version = %d, want %d", got.SchemaVersion, CurrentSchemaVersion)
	}
}

// A corrupt vulnscan.json is quarantined, not silently returned empty and
// then overwritten (the state-file resilience doctrine).
func TestLoadStateQuarantinesCorrupt(t *testing.T) {
	p := redirectSupport(t)
	if err := os.WriteFile(p, []byte("{ not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	vs := LoadState()
	if len(vs.Projects) != 0 {
		t.Errorf("corrupt load should be empty, got %d projects", len(vs.Projects))
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Errorf("corrupt file should be quarantined: %v", err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Error("corrupt original should have been renamed away")
	}
}

// MutateState must refuse to rewrite a file stamped with a newer schema.
func TestMutateStateRefusesNewerSchema(t *testing.T) {
	p := redirectSupport(t)
	future := `{"schema_version":99,"projects":{"svc":{"scanned_at":"2020-01-01T00:00:00Z","counts":{"critical":2,"total":2},"findings":[]}}}`
	if err := os.WriteFile(p, []byte(future), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := MutateState(func(s *VulnState) { s.Projects["svc"] = ProjectVulns{} }); err == nil {
		t.Fatal("MutateState should refuse a newer-version file")
	}
	b, rerr := os.ReadFile(p)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(b) != future {
		t.Errorf("file modified despite refusal:\n got: %s\nwant: %s", b, future)
	}
}

func mkFinding(id string, sev Severity) Finding {
	return Finding{ID: id, Package: "pkg", Version: "1.0.0", Severity: sev}
}

// MergeReport preserves FirstSeen for a persisting finding.
func TestMergeReportCarriesFirstSeen(t *testing.T) {
	first := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prior := MergeReport(ProjectVulns{}, Report{Findings: []Finding{mkFinding("CVE-1", SeverityHigh)}, ScannedAt: first}, first)
	if len(prior.Findings) != 1 || !prior.Findings[0].FirstSeen.Equal(first) {
		t.Fatalf("initial merge FirstSeen = %+v", prior.Findings)
	}
	later := first.Add(48 * time.Hour)
	next := MergeReport(prior, Report{Findings: []Finding{mkFinding("CVE-1", SeverityHigh)}, ScannedAt: later}, later)
	if len(next.Findings) != 1 {
		t.Fatalf("got %d findings, want 1", len(next.Findings))
	}
	if !next.Findings[0].FirstSeen.Equal(first) {
		t.Errorf("FirstSeen = %v, want carried-forward %v", next.Findings[0].FirstSeen, first)
	}
	if next.Counts.High != 1 {
		t.Errorf("counts.High = %d, want 1", next.Counts.High)
	}
}

// A finding that disappears is stamped ResolvedAt and drops out of the ACTIVE
// counts (but lingers in Findings until pruned).
func TestMergeReportResolvesDisappeared(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prior := MergeReport(ProjectVulns{}, Report{Findings: []Finding{mkFinding("CVE-1", SeverityCritical)}, ScannedAt: t0}, t0)
	// Re-scan clean.
	t1 := t0.Add(time.Hour)
	next := MergeReport(prior, Report{Findings: nil, ScannedAt: t1}, t1)
	if next.Counts.Critical != 0 || next.Counts.Total != 0 {
		t.Errorf("resolved finding still counted active: %+v", next.Counts)
	}
	if len(next.Findings) != 1 || next.Findings[0].ResolvedAt.IsZero() {
		t.Errorf("disappeared finding should linger with ResolvedAt: %+v", next.Findings)
	}
	if next.Findings[0].Active() {
		t.Error("resolved finding reports Active() true")
	}
}

// A resolved finding past the retention window is pruned entirely.
func TestMergeReportPrunesOldResolved(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prior := ProjectVulns{Findings: []StoredFinding{
		{Finding: mkFinding("CVE-old", SeverityLow), FirstSeen: t0, ResolvedAt: t0},
	}}
	wayLater := t0.Add(resolvedRetention + time.Hour)
	next := MergeReport(prior, Report{Findings: nil, ScannedAt: wayLater}, wayLater)
	if len(next.Findings) != 0 {
		t.Errorf("stale resolved finding should be pruned, got %+v", next.Findings)
	}
}

// A NoManifests report resolves every prior finding (nothing to be vulnerable).
func TestMergeReportNoManifestsResolvesAll(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	prior := MergeReport(ProjectVulns{}, Report{Findings: []Finding{mkFinding("CVE-1", SeverityHigh)}, ScannedAt: t0}, t0)
	t1 := t0.Add(time.Hour)
	next := MergeReport(prior, Report{NoManifests: true, ScannedAt: t1}, t1)
	if next.Counts.Total != 0 {
		t.Errorf("no-manifests scan should have zero active findings, got %+v", next.Counts)
	}
	if !next.Skipped || next.SkipReason == "" {
		t.Errorf("no-manifests should record Skipped + reason: %+v", next)
	}
	if len(next.ActiveFindings()) != 0 {
		t.Error("no-manifests should leave no active findings")
	}
}
