package experiment

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFleetProject(t *testing.T, name, declaration, rows string) ManifestRef {
	t.Helper()
	root := t.TempDir()
	manifest := filepath.Join(root, "commandem.toml")
	if err := os.WriteFile(manifest, []byte(declaration), 0o600); err != nil {
		t.Fatal(err)
	}
	if rows != "" {
		if err := os.WriteFile(filepath.Join(root, "rows.jsonl"), []byte(rows), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return ManifestRef{Project: name, Path: manifest}
}

func TestCollectFleetPoolsCompatibleProjectsWithProvenance(t *testing.T) {
	declaration := `[[experiment]]
name = "shared"
metric = "pass"
arms = ["a", "b"]
results = ["rows.jsonl"]
hypothesis = "a differs from b"
threshold = "p <= 0.05"
stopping_rule = "two projects"
unit_kind = "task"
`
	firstRows := "{\"run_id\":\"same\",\"unit\":\"same\",\"arm\":\"a\",\"model\":\"exact\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n" +
		"{\"run_id\":\"failed\",\"unit\":\"failed\",\"arm\":\"b\",\"model\":\"exact\",\"metric\":\"pass\",\"status\":\"infrastructure_failure\"}\n"
	secondRows := "{\"run_id\":\"same\",\"unit\":\"same\",\"arm\":\"a\",\"model\":\"exact\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n"
	refs := []ManifestRef{
		writeFleetProject(t, "Beta", declaration, secondRows),
		writeFleetProject(t, "Alpha", declaration, firstRows),
	}

	index, err := CollectFleet(refs)
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Conflicts) != 0 || len(index.Suites) != 1 {
		t.Fatalf("index = %+v", index)
	}
	suite := index.Suites[0]
	if strings.Join(suite.Projects, ",") != "Alpha,Beta" || suite.Report == nil || suite.ReportError != "" {
		t.Fatalf("suite = %+v", suite)
	}
	if strings.Join(suite.Report.Projects, ",") != "Alpha,Beta" || len(suite.Report.Sources) != 2 || len(suite.Sources) != 2 {
		t.Fatalf("report provenance = %+v", suite.Report)
	}
	if len(suite.Cells) != 3 || suite.Cells[0].Project != "Alpha" || suite.Cells[0].RunID == "" || suite.Cells[0].Unit == "" || suite.Cells[0].Source != "rows.jsonl" {
		t.Fatalf("cells = %+v", suite.Cells)
	}
	wantHashes := map[string]string{
		"Alpha": fmt.Sprintf("%x", sha256.Sum256([]byte(firstRows))),
		"Beta":  fmt.Sprintf("%x", sha256.Sum256([]byte(secondRows))),
	}
	for _, source := range suite.Report.Sources {
		if source.SHA256 != wantHashes[source.Project] {
			t.Fatalf("source = %+v", source)
		}
	}
	if len(suite.Report.Groups) != 2 || suite.Report.Groups[0].Observed != 2 || suite.Report.Groups[0].Positive != 1 || suite.Report.Groups[0].Units != 2 || suite.Report.Groups[1].Failed != 1 {
		t.Fatalf("groups = %+v", suite.Report.Groups)
	}
}

func TestCollectFleetNamespacesPairsAcrossProjects(t *testing.T) {
	declaration := `[[experiment]]
name = "paired"
metric = "pass"
arms = ["a", "b"]
results = ["rows.jsonl"]
paired = true
`
	rows := "{\"run_id\":\"a\",\"unit\":\"u\",\"pair_id\":\"p\",\"arm\":\"a\",\"model\":\"m\",\"metric\":\"pass\",\"value\":1,\"status\":\"observed\"}\n" +
		"{\"run_id\":\"b\",\"unit\":\"u\",\"pair_id\":\"p\",\"arm\":\"b\",\"model\":\"m\",\"metric\":\"pass\",\"value\":0,\"status\":\"observed\"}\n"
	index, err := CollectFleet([]ManifestRef{
		writeFleetProject(t, "One", declaration, rows),
		writeFleetProject(t, "Two", declaration, rows),
	})
	if err != nil {
		t.Fatal(err)
	}
	report := index.Suites[0].Report
	if report == nil || len(report.Comparisons) != 1 || report.Comparisons[0].Pairs != 2 || report.Comparisons[0].AOnly != 2 {
		t.Fatalf("report = %+v", report)
	}
}

func TestCollectFleetRefusesIncompatibleContracts(t *testing.T) {
	first := `[[experiment]]
name = "shared"
metric = "pass"
arms = ["a", "b"]
unit_kind = "task"
`
	second := strings.Replace(first, `unit_kind = "task"`, `unit_kind = "person"`, 1)
	index, err := CollectFleet([]ManifestRef{
		writeFleetProject(t, "One", first, ""),
		writeFleetProject(t, "Two", second, ""),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Suites) != 0 || len(index.Conflicts) != 1 || !strings.Contains(index.Conflicts[0].Reason, "experimental unit mismatch") {
		t.Fatalf("index = %+v", index)
	}
}

func TestCollectFleetKeepsPendingDeclarations(t *testing.T) {
	declaration := `[[experiment]]
name = "pending"
metric = "pass"
arms = ["a", "b"]
`
	index, err := CollectFleet([]ManifestRef{writeFleetProject(t, "One", declaration, "")})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Suites) != 1 || index.Suites[0].Report != nil || index.Suites[0].ReportError != "" {
		t.Fatalf("pending suite = %+v", index.Suites)
	}
}

func TestCollectFleetRejectsDuplicateNamesWithinProject(t *testing.T) {
	declaration := `[[experiment]]
name = "duplicate"
metric = "pass"
arms = ["a", "b"]
[[experiment]]
name = "duplicate"
metric = "pass"
arms = ["a", "b"]
`
	_, err := CollectFleet([]ManifestRef{writeFleetProject(t, "One", declaration, "")})
	if err == nil || !strings.Contains(err.Error(), "duplicate experiment") {
		t.Fatalf("error = %v", err)
	}
}

func TestCollectFleetReportsMalformedProjectAndContinues(t *testing.T) {
	good := `[[experiment]]
name = "pending"
metric = "pass"
arms = ["a", "b"]
`
	bad := writeFleetProject(t, "Broken", "name = “bad”\n", "")
	index, err := CollectFleet([]ManifestRef{bad, writeFleetProject(t, "Good", good, "")})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.ManifestErrors) != 1 || index.ManifestErrors[0].Project != "Broken" || len(index.Suites) != 1 || index.Suites[0].Name != "pending" {
		t.Fatalf("index = %+v", index)
	}
}

func TestCollectFleetDoesNotCountLinkedWorktreeTwice(t *testing.T) {
	primary := t.TempDir()
	common := filepath.Join(primary, ".git")
	if err := os.MkdirAll(filepath.Join(common, "worktrees", "linked"), 0o700); err != nil {
		t.Fatal(err)
	}
	linked := t.TempDir()
	gitDir := filepath.Join(common, "worktrees", "linked")
	if err := os.WriteFile(filepath.Join(linked, ".git"), []byte("gitdir: "+gitDir+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gitDir, "commondir"), []byte("../..\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	declaration := []byte("[[experiment]]\nname='pending'\nmetric='pass'\narms=['a','b']\n")
	for _, root := range []string{primary, linked} {
		if err := os.WriteFile(filepath.Join(root, "commandem.toml"), declaration, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	index, err := CollectFleet([]ManifestRef{
		{Project: "Primary", Path: filepath.Join(primary, "commandem.toml")},
		{Project: "Linked", Path: filepath.Join(linked, "commandem.toml")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(index.Suites) != 1 || strings.Join(index.Suites[0].Projects, ",") != "Primary" || len(index.RepositoryAliases) != 1 || index.RepositoryAliases[0].Project != "Linked" || index.RepositoryAliases[0].Canonical != "Primary" {
		t.Fatalf("index = %+v", index)
	}
}
