package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/transitionplan"
)

// addFixtureProject registers a second project after the index was built, so
// the registry hash no longer matches the one stored in the index.
func addFixtureProject(t *testing.T, name string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := fmt.Sprintf("name = %q\nworking_dir = %q\n", name, dir)
	if err := os.WriteFile(filepath.Join(support.Path("projects"), name+".toml"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
}

func jsonKey(t *testing.T, v any, key string) any {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	_ = json.Unmarshal(b, &wire)
	return wire[key]
}

// U2: a registry change must not discard the whole cached index. Entries are
// admitted one by one against the current registry and account profiles.
func TestReadersAdmitPerEntryAfterRegistryChange(t *testing.T) {
	transitionFixture(t)
	rewriteMatrixIndexForTest(t, func(idx *MatrixIndex) {
		for _, e := range idx.Entries {
			idx.ProjectPaths = []string{matrixCanonicalPath(e.CWD)}
			break
		}
		// An entry whose account no longer exists must be dropped.
		for _, e := range idx.Entries {
			gone := e
			gone.Account = "removed-account"
			gone.Data.ID = "s-gone"
			gone.SourceKey = "source-gone"
			idx.Entries[matrixEntryKey(gone)] = gone
			break
		}
	})
	addFixtureProject(t, "Q")

	t.Run("sessions --graph --cached", func(t *testing.T) {
		g, _, _, err := loadCombinedSessionGraphObserved(true, nil)
		if err != nil {
			t.Fatalf("cached read refused after a registry change: %v", err)
		}
		if len(g.Nodes) != 1 || g.Nodes[0].SessionID != "s1" {
			t.Fatalf("per-entry admission wrong: %+v", g.Nodes)
		}
		missing, _ := jsonKey(t, g.Stats, "index_missing_roots").([]any)
		if !strings.Contains(fmt.Sprint(missing), "project/Q") {
			t.Fatalf("missing roots not reported: %v", missing)
		}
		if g.Stats.IndexReason != "registry_changed" {
			t.Fatalf("reason %q", g.Stats.IndexReason)
		}
	})
	t.Run("planner", func(t *testing.T) {
		snap, err := transitionSnapshot(transitionplan.Request{SchemaVersion: transitionplan.SchemaVersion}, false)
		if err != nil {
			t.Fatal(err)
		}
		if snap.MatrixState != "cached" || len(snap.Sessions) != 1 || snap.Sessions[0].NativeSessionID != "s1" {
			t.Fatalf("planner state=%s reason=%s sessions=%+v", snap.MatrixState, snap.MatrixReason, snap.Sessions)
		}
		missing, _ := jsonKey(t, snap, "matrix_missing_roots").([]any)
		if !strings.Contains(fmt.Sprint(missing), "project/Q") {
			t.Fatalf("planner missing roots: %v", missing)
		}
	})
}
