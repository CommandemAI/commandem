package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/localgraph"
)

func TestDaemonLocalGraphAdmitsOnlyValidJournal(t *testing.T) {
	defer daemonLocalGraph.Store(nil)
	path := filepath.Join(t.TempDir(), "graph", "graph.jsonl")
	if err := loadDaemonLocalGraph(path); err != nil {
		t.Fatal(err)
	}
	if got := daemonLocalGraph.Load(); got == nil || got.Revision != 0 || len(got.Nodes) != 0 {
		t.Fatalf("missing journal did not publish an empty projection: %+v", got)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("load created a journal: %v", err)
	}
	node := localgraph.NodeKey{Kind: localgraph.Mission, Namespace: "repo-a", ID: "m-a"}
	fact := localgraph.Record{
		SchemaVersion: localgraph.SchemaVersion, ID: "mission", SourceID: "registry",
		SourceRevision: 1, ObservedAt: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), Node: &node,
	}
	if err := localgraph.Append(path, fact); err != nil {
		t.Fatal(err)
	}
	if err := loadDaemonLocalGraph(path); err != nil {
		t.Fatal(err)
	}
	if got := daemonLocalGraph.Load(); got == nil || got.Revision != 1 || len(got.Nodes) != 1 || got.Nodes[0] != node {
		t.Fatalf("valid journal did not publish its graph: %+v", got)
	}
	if err := os.WriteFile(path, []byte("synthetic-malformed\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := loadDaemonLocalGraph(path); !errors.Is(err, localgraph.ErrInvalid) {
		t.Fatalf("malformed journal error = %v", err)
	}
	if got := daemonLocalGraph.Load(); got != nil {
		t.Fatalf("malformed journal left a usable projection: %+v", got)
	}
}
