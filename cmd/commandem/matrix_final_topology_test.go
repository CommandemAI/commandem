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
	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func topologyEntry(path, state string) contextmanifest.Entry {
	return contextmanifest.IdentityEntry(state, "attachment", "synthetic:topology", "rev:one", "Fixture", "default", "allowed", "user", "", 12, nil, &contextmanifest.Ref{Kind: "file", ID: path})
}

func TestMatrixFinalTopologyAfterFileEvidence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		shared int
		state  string
	}{
		{"two_shared_files", 2, "delivered"}, {"one_shared_file", 1, "delivered"}, {"unshared_files", 0, "delivered"}, {"available_only", 0, "available"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			g := sessiongraph.Generate("", []sessiongraph.SessionData{{ID: "native-a", Project: "Fixture", Source: "codex", Account: "default", Summary: "alpha"}, {ID: "native-b", Project: "Fixture", Source: "codex", Account: "default", Summary: "beta"}}, nil, nil)
			if len(g.Edges) != 0 || g.Nodes[0].Community == g.Nodes[1].Community {
				t.Fatal("fixture must start disconnected")
			}
			for i, n := range g.Nodes {
				paths := []string{"/synthetic/shared-one.md", "/synthetic/shared-two.md"}
				if tc.name == "one_shared_file" {
					paths = paths[:1]
				}
				if tc.name == "unshared_files" {
					paths = []string{fmt.Sprintf("/synthetic/distinct-%d.md", i)}
				}
				var entries []contextmanifest.Entry
				for _, p := range paths {
					entries = append(entries, topologyEntry(p, tc.state))
				}
				writeFileEvidenceManifest(t, n, 1, entries...)
				// Another delivered turn referring to the same file must not add support.
				writeFileEvidenceManifest(t, n, 2, entries...)
			}
			attachSessionEvidence(&g)
			shared := 0
			support := 0.0
			files := 0
			for _, e := range g.Edges {
				if e.Kind == "shared-file" {
					shared++
					support += e.Weight
				}
			}
			for _, e := range g.Evidence {
				if e.Kind == "file" {
					files++
				}
			}
			if shared != tc.shared || support != float64(tc.shared) {
				t.Errorf("delivered file support edges=%d weight=%g want=%d", shared, support, tc.shared)
			}
			wantFiles := 0
			if tc.state == "delivered" {
				wantFiles = 2
				if tc.name == "two_shared_files" {
					wantFiles = 4
				}
			}
			if files != wantFiles {
				t.Errorf("distinct observed file count=%d want=%d", files, wantFiles)
			}
			for _, n := range g.Nodes {
				if n.Degree != tc.shared || n.Hub != (tc.shared > 0) || !n.Root {
					t.Errorf("final annotations %+v want degree=%d hub=%v lineage-root=true", n, tc.shared, tc.shared > 0)
				}
			}
			if got := g.Nodes[0].Community == g.Nodes[1].Community; got != (tc.shared > 0) {
				t.Errorf("final weak connectivity=%v want=%v", got, tc.shared > 0)
			}
			before := append([]sessiongraph.Node(nil), g.Nodes...)
			sessiongraph.Annotate(&g)
			if !reflect.DeepEqual(before, g.Nodes) {
				t.Error("published final annotations were stale before explicit reannotation")
			}
		})
	}
}

func topologyIndexFixture(t *testing.T) MatrixIndex {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	t.Setenv("POLARIS_EMBED_MODEL", "")
	project := filepath.Join(home, "project")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	rd := filepath.Join(home, "support", "projects")
	if err := os.MkdirAll(rd, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rd, "Fixture.toml"), []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Fixture", project)), 0600); err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{{Name: "Fixture", WorkingDir: project}}
	profiles := map[string][]agentaccount.Profile{}
	for _, provider := range []string{"claude", "codex", "gemini"} {
		profiles[provider] = sessionProfiles(provider)
	}
	_, identity := matrixProjects(configs)
	idx := MatrixIndex{Schema: matrixIndexSchema, TombstoneSchema: matrixTombstoneSchema, Registry: matrixInventoryIdentity(identity, profiles), UpdatedAt: time.Now().UTC(), Entries: map[string]matrixIndexEntry{}, Tombstones: map[string]matrixTombstone{}}
	for _, id := range []string{"native-a", "native-b"} {
		idx.Entries[id] = matrixIndexEntry{Provider: "codex", Account: "default", Valid: true, CWD: project, SourceKey: id, Path: filepath.Join(home, "missing-"+id), Data: sessiongraph.SessionData{ID: id, Summary: id}}
	}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	return idx
}

func topologyRewriteRevision(t *testing.T, revision string) {
	t.Helper()
	body, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]json.RawMessage
	if err = json.Unmarshal(body, &raw); err != nil {
		t.Fatal(err)
	}
	var p map[string]json.RawMessage
	if err = json.Unmarshal(raw["projection"], &p); err != nil {
		t.Fatal(err)
	}
	p["evidence_revision"], err = json.Marshal(revision)
	if err != nil {
		t.Fatal(err)
	}
	raw["projection"], err = json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	body, err = json.Marshal(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(matrixIndexPath(), body, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMatrixFinalTopologyProjectionCompatibility(t *testing.T) {
	for _, tc := range []struct{ name, revision string }{{"old_exact_revision", "delivered-files-v1"}, {"current", matrixProjectionEvidenceRevision}} {
		name, revision := tc.name, tc.revision
		t.Run(name, func(t *testing.T) {
			idx := topologyIndexFixture(t)
			g := sessiongraph.Generate("", []sessiongraph.SessionData{{ID: "native-a", Source: "codex", Account: "default", Project: "Fixture", Summary: "alpha"}, {ID: "native-b", Source: "codex", Account: "default", Project: "Fixture", Summary: "beta"}}, nil, nil)
			for _, n := range g.Nodes {
				writeFileEvidenceManifest(t, n, 1, topologyEntry("/synthetic/shared.md", "delivered"))
			}
			// Simulate the actual old projection: edge appended after isolated annotations.
			g.Edges = append(g.Edges, sessiongraph.Edge{Parent: g.Nodes[0].ID, Child: g.Nodes[1].ID, Kind: "shared-file", Weight: 1})
			if name == "current" {
				sessiongraph.Annotate(&g)
			}
			if err := saveMatrixProjection(matrixIndexPath(), idx.Registry, idx.UpdatedAt, g, 1, false); err != nil {
				t.Fatal(err)
			}
			topologyRewriteRevision(t, revision)
			loaded := loadMatrixIndex(matrixIndexPath())
			if !reflect.DeepEqual(idx.Entries, loaded.Entries) || !idx.UpdatedAt.Equal(loaded.UpdatedAt) {
				t.Fatal("projection revision discarded independent inventory")
			}
			if got := loaded.Projection != nil; got != true {
				t.Errorf("projection admission=%v want=%v for %s", got, true, revision)
			}
			got, _, _, err := loadCombinedSessionGraph(true)
			if err != nil {
				t.Fatal(err)
			}
			if len(got.Nodes) != 2 {
				t.Fatalf("inventory reconstruction nodes=%d", len(got.Nodes))
			}
			for _, n := range got.Nodes {
				if n.Degree != 1 || !n.Hub || !n.Root {
					t.Errorf("cached final topology stale: %+v", n)
				}
			}
			if got.Nodes[0].Community != got.Nodes[1].Community {
				t.Error("cached final shared-file connectivity omitted")
			}
			if got.Stats == nil || got.Stats.RootsScanned != 0 || got.Stats.FilesScanned != 0 || got.Stats.TranscriptParses != 0 {
				t.Errorf("reconstruction unexpectedly rescanned transcripts: %+v", got.Stats)
			}
		})
	}
}
