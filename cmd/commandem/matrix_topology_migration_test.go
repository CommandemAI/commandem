package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestMatrixTopologyMigrationExactRevisionOnly(t *testing.T) {
	for _, tc := range []struct {
		name, revision string
		stale          bool
		want           bool
	}{
		{"known_v1", "delivered-files-v1", false, true}, {"future", "unsupported-future", false, false}, {"absent", "", false, false}, {"stale_inventory", "delivered-files-v1", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			idx := topologyIndexFixture(t)
			g := sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: "a", Root: true, Community: 0}, {ID: "b", Root: true, Community: 1}}, Edges: []sessiongraph.Edge{{Parent: "a", Child: "b", Kind: "shared-file", Weight: 1}, {Parent: "a", Child: "b", Kind: "shared-file", Weight: 1}}, Evidence: []sessiongraph.EvidenceEdge{{Session: "a", Kind: "file", ID: "/synthetic/a", Confidence: "observed"}}}
			idx.Projection = &matrixGraphProjection{EvidenceRevision: tc.revision, IndexUpdatedAt: idx.UpdatedAt, Graph: g, ProjectsWithSession: 1}
			if tc.stale {
				idx.Projection.IndexUpdatedAt = idx.UpdatedAt.Add(-1)
			}
			if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(matrixIndexPath())
			if err != nil {
				t.Fatal(err)
			}
			got := loadMatrixIndex(matrixIndexPath())
			if (got.Projection != nil) != tc.want {
				t.Fatalf("migration admission=%v want=%v", got.Projection != nil, tc.want)
			}
			if tc.want {
				p := got.Projection
				if p.EvidenceRevision != matrixProjectionEvidenceRevision || !reflect.DeepEqual(g.Edges, p.Graph.Edges) || !reflect.DeepEqual(g.Evidence, p.Graph.Evidence) {
					t.Fatal("migration changed relationship evidence or failed revision")
				}
				for _, n := range p.Graph.Nodes {
					if n.Degree != 2 || !n.Hub || !n.Root || n.Community != 0 {
						t.Errorf("migration did not repair annotations preserving roots: %+v", n)
					}
				}
			}
			if !reflect.DeepEqual(idx.Entries, got.Entries) || !idx.UpdatedAt.Equal(got.UpdatedAt) {
				t.Fatal("migration changed source inventory")
			}
			after, err := os.ReadFile(matrixIndexPath())
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(before, after) {
				t.Fatal("read-only migration wrote index bytes")
			}
		})
	}
}

func TestMatrixTopologyMigrationRealBridgePreview(t *testing.T) {
	project, node := transitionFixture(t)
	path := filepath.Join(t.TempDir(), "synthetic-session.jsonl")
	text := fmt.Sprintf(`{"timestamp":"2026-10-23T09:00:00Z","type":"session_meta","payload":{"id":"s1","cwd":%q}}
{"timestamp":"2026-10-23T09:00:01Z","type":"event_msg","payload":{"type":"user_message","message":"continue the synthetic graph task"}}
{"timestamp":"2026-10-23T09:00:02Z","type":"event_msg","payload":{"type":"agent_message","message":"synthetic source evidence"}}
`, project)
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	digest, err := matrixDigest(path)
	if err != nil {
		t.Fatal(err)
	}
	idx := loadMatrixIndex(matrixIndexPath())
	for key, entry := range idx.Entries {
		entry.Path = path
		entry.Digest = digest
		entry.Size = int64(len(text))
		idx.Entries[key] = entry
	}
	idx.Projection = &matrixGraphProjection{EvidenceRevision: "delivered-files-v1", IndexUpdatedAt: idx.UpdatedAt, ProjectsWithSession: 1, Graph: sessiongraph.Graph{Nodes: []sessiongraph.Node{{ID: node, SessionID: "s1", Project: "P", Source: "codex", Account: "default", Root: true}}}}
	if err := saveMatrixIndex(matrixIndexPath(), idx); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "transition", "preview", "--json", "--from-project", "P", "--from-provider", "codex", "--from-session", "s1", "--from-node", node, "--to-project", "P", "--to-provider", "claude", "--reason", "agent_change", "--intent", "continue", "--policy", "matrix_bridge")
	if code != 0 {
		t.Fatalf("known-compatible upgrade must preserve bridge preview: code=%d output=%s", code, output)
	}
	var result transitionPreviewResult
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Preview.Items) != 1 || result.Preview.Items[0].SourceRevision != digest {
		t.Fatalf("real preview did not deliver exact synthetic source: %+v", result)
	}
	after, err := os.ReadFile(matrixIndexPath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("upgrade preview wrote index bytes")
	}
}
