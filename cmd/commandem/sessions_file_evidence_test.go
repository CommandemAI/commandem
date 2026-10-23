package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// These controls exercise the real persisted-manifest join, not a parallel
// eligibility helper. A file reference alone is not evidence of delivery.
func TestSessionFileEvidenceRequiresDeliveredAllowedEntry(t *testing.T) {
	cases := []struct {
		name       string
		state      string
		permission string
		exclusion  string
		wantFile   bool
	}{
		{"delivered_allowed", "delivered", "allowed", "", true},
		{"available", "available", "allowed", "", false},
		{"considered", "considered", "allowed", "", false},
		{"selected", "selected", "allowed", "", false},
		{"excluded", "excluded", "allowed", "", false},
		{"unsupported_observed_state", "observed", "allowed", "", false},
		{"unknown_state", "future", "allowed", "", false},
		{"missing_state", "", "allowed", "", false},
		{"denied", "delivered", "denied", "", false},
		{"unknown_permission", "delivered", "unknown", "", false},
		{"missing_permission", "delivered", "", "", false},
		{"excluded_delivery", "delivered", "allowed", "not_selected", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			entry := contextmanifest.IdentityEntry(tc.state, "attachment", "synthetic:guide", "rev:one", "Fixture", "work", tc.permission, "user", tc.exclusion, 12, nil,
				&contextmanifest.Ref{Kind: "file", ID: "/synthetic/project/guide.md"})
			// Preserve a genuinely missing permission in the fixture; the
			// constructor intentionally defaults an empty argument to unknown.
			entry.Permission = tc.permission
			g := fileEvidenceFixtureGraph()
			for _, node := range g.Nodes {
				writeFileEvidenceManifest(t, node, 1, entry)
			}
			attachSessionEvidence(&g)
			assertFileEvidencePair(t, g, 2, tc.wantFile)
		})
	}
}

func TestSessionFileEvidenceDiscoverableGuidanceIsNotDelivered(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "CLAUDE.md"), []byte("Synthetic project guidance.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries := contextmanifest.ProjectEntries(project, "Fixture", "work")
	if len(entries) != 1 || entries[0].State != "available" || entries[0].Permission != "allowed" {
		t.Fatalf("discoverable fixture did not reach the availability contract: %+v", entries)
	}
	g := fileEvidenceFixtureGraph()
	for _, node := range g.Nodes {
		writeFileEvidenceManifest(t, node, 1, entries...)
	}
	attachSessionEvidence(&g)
	assertFileEvidencePair(t, g, 2, false)
}

func TestSessionFileEvidenceLaterDeliveryPreservesSharing(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	g := fileEvidenceFixtureGraph()
	entry := contextmanifest.TextEntry("delivered", "attachment", "synthetic:guide", "Synthetic delivered content.", "Fixture", "work", "user",
		&contextmanifest.Ref{Kind: "file", ID: "/synthetic/project/guide.md"})
	available := entry
	available.State = "available"
	writeFileEvidenceManifest(t, g.Nodes[0], 1, available)
	writeFileEvidenceManifest(t, g.Nodes[0], 2, entry)
	writeFileEvidenceManifest(t, g.Nodes[1], 1, entry)
	attachSessionEvidence(&g)
	assertFileEvidencePair(t, g, 3, true)
}

func TestSessionFileEvidencePreservesProfileIdentity(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	g := fileEvidenceFixtureGraph()
	g.Nodes = append(g.Nodes, sessiongraph.Node{ID: "personal-node", SessionID: g.Nodes[0].SessionID, Project: "Fixture", Source: "codex", Account: "personal"})
	entry := contextmanifest.TextEntry("delivered", "attachment", "synthetic:guide", "Synthetic delivered content.", "Fixture", "work", "user",
		&contextmanifest.Ref{Kind: "file", ID: "/synthetic/project/guide.md"})
	writeFileEvidenceManifest(t, g.Nodes[0], 1, entry)
	writeFileEvidenceManifest(t, g.Nodes[1], 1, entry)
	legacy := contextmanifest.New("", g.Nodes[0].SessionID, 2, "codex", "", "", "Fixture", "", 0)
	legacy.Entries = []contextmanifest.Entry{entry}
	if _, err := contextmanifest.Write(legacy); err != nil {
		t.Fatal(err)
	}
	attachSessionEvidence(&g)
	assertFileEvidencePair(t, g, 2, true)
	for _, evidence := range g.Evidence {
		if evidence.Session == "personal-node" {
			t.Errorf("work or ambiguous legacy manifest crossed Profile identity: %+v", evidence)
		}
	}
	if sessiongraph.FeaturesForPair(g, "work-a", "personal-node", 0).SharedFile {
		t.Error("SharedFile crossed Profile identity")
	}
}

func TestSessionFileEvidenceInvalidReferencesStayAbsent(t *testing.T) {
	for _, tc := range []struct {
		name string
		ref  *contextmanifest.Ref
	}{
		{"nil", nil},
		{"non_file", &contextmanifest.Ref{Kind: "memory", ID: "synthetic:memory"}},
		{"blank_file", &contextmanifest.Ref{Kind: "file", ID: " \t"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			g := fileEvidenceFixtureGraph()
			entry := contextmanifest.TextEntry("delivered", "attachment", "synthetic:guide", "Synthetic content.", "Fixture", "work", "user", tc.ref)
			for _, node := range g.Nodes {
				writeFileEvidenceManifest(t, node, 1, entry)
			}
			attachSessionEvidence(&g)
			assertFileEvidencePair(t, g, 2, false)
		})
	}
}

func fileEvidenceFixtureGraph() sessiongraph.Graph {
	return sessiongraph.Graph{Nodes: []sessiongraph.Node{
		{ID: "work-a", SessionID: "native-a", Project: "Fixture", Source: "codex", Account: "work"},
		{ID: "work-b", SessionID: "native-b", Project: "Fixture", Source: "codex", Account: "work"},
	}}
}

func writeFileEvidenceManifest(t *testing.T, node sessiongraph.Node, turn int, entries ...contextmanifest.Entry) {
	t.Helper()
	m := contextmanifest.New("", node.SessionID, turn, node.Source, "", "", node.Project, node.Account, 0)
	m.Entries = entries
	if _, err := contextmanifest.Write(m); err != nil {
		t.Fatal(err)
	}
}

func assertFileEvidencePair(t *testing.T, g sessiongraph.Graph, wantContexts int, wantFile bool) {
	t.Helper()
	contexts, files, shared := 0, 0, 0
	for _, evidence := range g.Evidence {
		switch evidence.Kind {
		case "context":
			contexts++
		case "file":
			files++
			if evidence.Confidence != "observed" {
				t.Errorf("recorded delivery confidence = %q, want observed", evidence.Confidence)
			}
		}
	}
	for _, edge := range g.Edges {
		if edge.Kind == "shared-file" {
			shared++
			if edge.Parent != "work-a" || edge.Child != "work-b" {
				t.Errorf("unexpected shared-file pair: %+v", edge)
			}
		}
	}
	if contexts != wantContexts {
		t.Errorf("manifest context evidence = %d, want %d", contexts, wantContexts)
	}
	wantFiles, wantShared := 0, 0
	if wantFile {
		wantFiles, wantShared = 2, 1
	}
	if files != wantFiles {
		t.Errorf("observed file evidence = %d, want %d", files, wantFiles)
	}
	if shared != wantShared {
		t.Errorf("shared-file relations = %d, want %d", shared, wantShared)
	}
	if got := sessiongraph.FeaturesForPair(g, "work-a", "work-b", 0).SharedFile; got != wantFile {
		t.Errorf("SharedFile learning feature = %v, want %v", got, wantFile)
	}
}
