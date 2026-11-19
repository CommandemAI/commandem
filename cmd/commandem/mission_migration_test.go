package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestMissionReferenceMigrationDryRunThenApply(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	projectRoot := filepath.Join(home, "project")
	if err := os.MkdirAll(projectRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n\n[[mission]]\nid = \"m-12abcdef\"\ntitle = \"Stable target\"\nstatus = \"now\"\n", "P", projectRoot)
	if err := os.WriteFile(filepath.Join(projectRoot, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	project := registry.ProjectConfig{Name: "P", WorkingDir: projectRoot}
	if _, err := registry.Register(project); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Dir(support.Path("session_anchors.jsonl")), 0o755); err != nil {
		t.Fatal(err)
	}
	anchor := []byte("{\"project\":\"P\",\"session\":\"s1\",\"mission_ref\":\"P#1\"}\n")
	if err := os.WriteFile(support.Path("session_anchors.jsonl"), anchor, 0o644); err != nil {
		t.Fatal(err)
	}
	week := weekState{SchemaVersion: weekSchemaVersion, Week: "2026-W39", Committed: []weekCommitment{{Ref: "P#1", Project: "P", Mission: 1, Title: "Stable target", CommittedAt: time.Now().UTC()}}}
	if err := saveWeekState(week); err != nil {
		t.Fatal(err)
	}
	contract := gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "default", Title: "Migration", Project: "P", MissionRef: "P#1",
		Goal: "Keep the same Mission", Claims: []gatecontract.CompletionClaim{},
		Aggregation: gatecontract.AggregateAll, FailurePolicy: gatecontract.FailureStop,
		Limitations: []string{}, Provenance: gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored},
	}
	contract, err := contract.WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	gatePath := filepath.Join(projectRoot, filepath.FromSlash(gatecontract.ProjectGateDirectory), "default.json")
	if err := gatecontract.Save(gatePath, contract); err != nil {
		t.Fatal(err)
	}

	code, output := execVerb(t, "roadmap", "P", "--move", "1", "--to", "1")
	if code == 0 || !strings.Contains(output, "doctor --missions") {
		t.Fatalf("unmigrated reorder was not refused: code=%d output=%q", code, output)
	}

	findings, applied, err := auditMissionRefs([]registry.ProjectConfig{project}, false)
	if err != nil || len(findings) != 3 || applied != 0 {
		t.Fatalf("dry run findings=%+v applied=%d err=%v", findings, applied, err)
	}
	anchors, _ := sessiongraph.LoadAnchors()
	if len(anchors) != 1 || anchors[0].MissionRef != "P#1" {
		t.Fatalf("dry run changed anchors: %+v", anchors)
	}

	findings, applied, err = auditMissionRefs([]registry.ProjectConfig{project}, true)
	if err != nil || len(findings) != 3 || applied != 3 {
		t.Fatalf("apply findings=%+v applied=%d err=%v", findings, applied, err)
	}
	anchors, err = sessiongraph.LoadAnchors()
	if err != nil || len(anchors) != 1 || anchors[0].MissionRef != "P@m-12abcdef" {
		t.Fatalf("anchors=%+v err=%v", anchors, err)
	}
	weekAfter, err := loadWeekState("2026-W39")
	if err != nil || len(weekAfter.Committed) != 1 || weekAfter.Committed[0].Ref != "P@m-12abcdef" {
		t.Fatalf("week=%+v err=%v", weekAfter, err)
	}
	gateAfter, err := gatecontract.Load(gatePath)
	if err != nil || gateAfter.MissionRef != "P@m-12abcdef" {
		t.Fatalf("gate=%+v err=%v", gateAfter, err)
	}
	computed, err := gateAfter.ComputeRevision()
	if err != nil || gateAfter.Revision != computed {
		t.Fatalf("gate revision=%q computed=%q err=%v", gateAfter.Revision, computed, err)
	}

	// The acceptance property: once migrated, an insertion at position 1
	// changes only the display index. Every persisted form still resolves to
	// Stable target, and the gate's authored revision remains byte-identical.
	inserted := fmt.Sprintf("name = %q\nworking_dir = %q\n\n[[mission]]\nid = \"m-00000001\"\ntitle = \"Inserted\"\nstatus = \"next\"\n\n[[mission]]\nid = \"m-12abcdef\"\ntitle = \"Stable target\"\nstatus = \"now\"\n", "P", projectRoot)
	if err := os.WriteFile(filepath.Join(projectRoot, "commandem.toml"), []byte(inserted), 0o644); err != nil {
		t.Fatal(err)
	}
	afterInsert, err := registry.LoadManifest(projectRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{anchors[0].MissionRef, weekAfter.Committed[0].Ref, gateAfter.MissionRef} {
		ref, ok := roadmap.ParseRef(raw)
		index, resolved := ref.Resolve(afterInsert.Missions)
		if !ok || !resolved || index != 1 || afterInsert.Missions[index].Title != "Stable target" {
			t.Fatalf("%q retargeted after insertion: index=%d parsed=%v resolved=%v", raw, index, ok, resolved)
		}
	}
	if afterRevision, _ := gateAfter.ComputeRevision(); afterRevision != computed {
		t.Fatalf("gate revision changed after roadmap insertion: %s -> %s", computed, afterRevision)
	}
	findings, applied, err = auditMissionRefs([]registry.ProjectConfig{project}, false)
	if err != nil || len(findings) != 0 || applied != 0 {
		t.Fatalf("second audit findings=%+v applied=%d err=%v", findings, applied, err)
	}
}

func TestMissionDependencyAuditMigratesLegacyAndFlagsMissingLocalTarget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("COMMANDEM_HOME", home)
	writeProject := func(name, body string) registry.ProjectConfig {
		t.Helper()
		dir := t.TempDir()
		manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n\n%s", name, dir, body)
		if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		project := registry.ProjectConfig{Name: name, WorkingDir: dir}
		if _, err := registry.Register(project); err != nil {
			t.Fatal(err)
		}
		return project
	}
	target := writeProject("Target", "[[mission]]\nid = \"m-12345678\"\ntitle = \"Target\"\nstatus = \"next\"\n")
	source := writeProject("Source", "[[mission]]\nid = \"m-87654321\"\ntitle = \"Source\"\nstatus = \"next\"\ndepends_on = [\"Target#1\", \"Target@m-deadbeef\", \"Remote@m-abcdef12\"]\n")
	projects := []registry.ProjectConfig{source, target}

	findings, applied, err := auditMissionRefs(projects, false)
	if err != nil || applied != 0 || len(findings) != 2 {
		t.Fatalf("dry-run findings=%+v applied=%d err=%v", findings, applied, err)
	}
	if findings[0].Replacement != "Target@m-12345678" || findings[1].Error != "target Mission does not resolve" {
		t.Fatalf("unexpected dependency findings: %+v", findings)
	}

	findings, applied, err = auditMissionRefs(projects, true)
	if err != nil || applied != 1 || len(findings) != 2 {
		t.Fatalf("apply findings=%+v applied=%d err=%v", findings, applied, err)
	}
	manifest, err := registry.LoadManifest(source.WorkingDir)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(manifest.Missions[0].DependsOn, ",")
	if got != "Target@m-12345678,Target@m-deadbeef,Remote@m-abcdef12" {
		t.Fatalf("dependency migration = %q", got)
	}
}
