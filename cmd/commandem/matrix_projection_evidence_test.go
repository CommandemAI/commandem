package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestMatrixProjectionDiskLoadInvalidatesOnlyIncompatibleEvidence(t *testing.T) {
	for _, revision := range []string{"legacy_absent", "future_unknown", "current"} {
		t.Run(revision, func(t *testing.T) {
			_, _ = transitionFixture(t)
			idx := loadMatrixIndex(matrixIndexPath())
			idx.Tombstones["synthetic-deletion"] = matrixTombstone{Provider: "codex", Account: "default", SourceKey: "synthetic-deletion", Reason: "source_missing", DeletedAt: idx.UpdatedAt}
			if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
				t.Fatal(err)
			}
			if err := saveMatrixProjection(matrixIndexPath(), idx.Registry, idx.UpdatedAt, fileEvidenceFixtureGraph(), 1, false); err != nil {
				t.Fatal(err)
			}
			if revision != "current" {
				body, err := os.ReadFile(matrixIndexPath())
				if err != nil {
					t.Fatal(err)
				}
				var raw map[string]json.RawMessage
				if err := json.Unmarshal(body, &raw); err != nil {
					t.Fatal(err)
				}
				var projection map[string]json.RawMessage
				if err := json.Unmarshal(raw["projection"], &projection); err != nil {
					t.Fatal(err)
				}
				delete(projection, "evidence_revision")
				if revision == "future_unknown" {
					projection["evidence_revision"] = json.RawMessage(`"unsupported-future"`)
				}
				raw["projection"], err = json.Marshal(projection)
				if err != nil {
					t.Fatal(err)
				}
				body, err = json.Marshal(raw)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(matrixIndexPath(), body, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			loaded := loadMatrixIndex(matrixIndexPath())
			if !loaded.present || loaded.Schema != idx.Schema || loaded.TombstoneSchema != idx.TombstoneSchema || loaded.Registry != idx.Registry || !loaded.UpdatedAt.Equal(idx.UpdatedAt) ||
				!reflect.DeepEqual(loaded.Entries, idx.Entries) || !reflect.DeepEqual(loaded.Tombstones, idx.Tombstones) {
				t.Fatalf("projection-only invalidation changed independent inventory: before=%+v after=%+v", idx, loaded)
			}
			if got, want := loaded.Projection != nil, revision == "current"; got != want {
				t.Errorf("disk-loaded projection present = %v, want %v for %s", got, want, revision)
			}
		})
	}
}

func TestMatrixProjectionRejectsIncompatibleEvidenceWithoutDiscardingInventory(t *testing.T) {
	for _, revision := range []string{"legacy_absent", "future_unknown"} {
		t.Run(revision, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("COMMANDEM_EMBED_MODEL", "")
			supportDir := filepath.Join(home, "support", "commandem")
			t.Setenv("COMMANDEM_HOME", supportDir)
			project := filepath.Join(home, "project")
			registryDir := filepath.Join(supportDir, "projects")
			if err := os.MkdirAll(project, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(registryDir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(registryDir, "Fixture.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", project)), 0o600); err != nil {
				t.Fatal(err)
			}
			configs := []registry.ProjectConfig{{Name: "Fixture", WorkingDir: project}}
			profiles := map[string][]agentaccount.Profile{}
			for _, provider := range []string{"claude", "codex", "gemini"} {
				profiles[provider] = sessionProfiles(provider)
			}
			_, projectIdentity := matrixProjects(configs)
			updatedAt := time.Now().UTC()
			idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema,
				Registry: matrixInventoryIdentity(projectIdentity, profiles), UpdatedAt: updatedAt,
				Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
			for _, id := range []string{"native-a", "native-b"} {
				idx.Entries[id] = matrixIndexEntry{Provider: "codex", Account: "default", Valid: true,
					CWD: project, SourceKey: id, Path: filepath.Join(home, "missing-source-"+id),
					Data: sessiongraph.SessionData{ID: id, Title: "Synthetic " + id, Summary: id}}
			}
			if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
				t.Fatal(err)
			}
			// The old materialized graph claims observed shared use for files
			// that the retained inventory cannot substantiate. The projection
			// revision, not the independent index schema, must invalidate it.
			poisoned := fileEvidenceFixtureGraph()
			poisoned.Evidence = []sessiongraph.EvidenceEdge{
				{Session: "work-a", Kind: "file", ID: "/synthetic/shared.md", Confidence: "observed"},
				{Session: "work-b", Kind: "file", ID: "/synthetic/shared.md", Confidence: "observed"},
			}
			poisoned.Edges = []sessiongraph.Edge{{Parent: "work-a", Child: "work-b", Kind: "shared-file", Weight: 1}}
			if err := saveMatrixProjection(matrixIndexPath(), idx.Registry, updatedAt, poisoned, 1, false); err != nil {
				t.Fatal(err)
			}
			body, err := os.ReadFile(matrixIndexPath())
			if err != nil {
				t.Fatal(err)
			}
			var raw map[string]json.RawMessage
			if err := json.Unmarshal(body, &raw); err != nil {
				t.Fatal(err)
			}
			var projection map[string]json.RawMessage
			if err := json.Unmarshal(raw["projection"], &projection); err != nil {
				t.Fatal(err)
			}
			delete(projection, "evidence_revision")
			if revision == "future_unknown" {
				projection["evidence_revision"] = json.RawMessage(`"unsupported-future"`)
			}
			raw["projection"], err = json.Marshal(projection)
			if err != nil {
				t.Fatal(err)
			}
			body, err = json.Marshal(raw)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(matrixIndexPath(), body, 0o600); err != nil {
				t.Fatal(err)
			}
			loaded := loadMatrixIndex(matrixIndexPath())
			if !loaded.present || len(loaded.Entries) != 2 || loaded.Schema != matrixIndexSchema {
				t.Fatalf("projection compatibility discarded the usable inventory: %+v", loaded)
			}
			if _, _, _, ok := cachedMatrixProjection(loaded); ok {
				t.Error("incompatible evidence projection admitted")
			}
			g, projects, truncated, err := loadCombinedSessionGraph(true)
			if err != nil {
				t.Fatal(err)
			}
			if projects != 1 || truncated || len(g.Nodes) != 2 {
				t.Fatalf("cached-only inventory reconstruction lost nodes: projects=%d truncated=%v nodes=%+v", projects, truncated, g.Nodes)
			}
			for _, node := range g.Nodes {
				if node.Account != "default" || node.Source != "codex" || node.Project != "Fixture" {
					t.Errorf("cached-only returned incompatible projection instead of inventory: %+v", node)
				}
			}
			for _, evidence := range g.Evidence {
				if evidence.Kind == "file" {
					t.Errorf("legacy observed file evidence survived: %+v", evidence)
				}
			}
			for _, edge := range g.Edges {
				if edge.Kind == "shared-file" {
					t.Errorf("legacy shared-file relation survived: %+v", edge)
				}
			}
			if g.Stats == nil || g.Stats.RootsScanned != 0 || g.Stats.FilesScanned != 0 || g.Stats.TranscriptParses != 0 {
				t.Errorf("cached-only reconstruction scanned missing source files: %+v", g.Stats)
			}
			if after := loadMatrixIndex(matrixIndexPath()); !after.present || len(after.Entries) != 2 {
				t.Error("cached-only reconstruction rewrote/discarded inventory")
			}
		})
	}
}
