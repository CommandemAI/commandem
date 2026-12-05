package localgraph

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fact(id string, revision uint64) Record {
	return Record{SchemaVersion: SchemaVersion, ID: id, SourceID: "verified-registry", SourceRevision: revision,
		ObservedAt: time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)}
}

func nodeFact(id string, revision uint64, key NodeKey) Record {
	r := fact(id, revision)
	r.Node = &key
	return r
}

func edgeFact(id string, revision uint64, from, to NodeKey, relation Relation) Record {
	r := fact(id, revision)
	r.Edge = &Edge{From: from, To: to, Relation: relation, Reason: "verified-binding"}
	return r
}

func encodeFacts(t *testing.T, records ...Record) *bytes.Buffer {
	t.Helper()
	b := new(bytes.Buffer)
	enc := json.NewEncoder(b)
	for _, r := range records {
		if err := enc.Encode(r); err != nil {
			t.Fatal(err)
		}
	}
	return b
}

func TestReplayHierarchyAndMembershipReplacement(t *testing.T) {
	theater := NodeKey{Theater, "local", "beta"}
	campaign := NodeKey{Campaign, "repo-a", "c-a"}
	mission := NodeKey{Mission, "repo-a", "m-a"}
	first := NodeKey{Squadron, "repo-a", "sq-a"}
	next := NodeKey{Squadron, "repo-a", "sq-b"}
	lane := NodeKey{Lane, "repo-a", "lane-a"}
	old := edgeFact("edge-old", 10, lane, first, Membership)
	newer := edgeFact("edge-new", 11, lane, next, Membership)
	stale := edgeFact("edge-stale", 9, lane, first, Membership)
	snapshot, err := Replay(encodeFacts(t,
		nodeFact("theater", 1, theater), nodeFact("campaign", 1, campaign),
		nodeFact("mission", 1, mission), nodeFact("sq-a", 1, first), nodeFact("sq-b", 1, next),
		nodeFact("lane", 1, lane), edgeFact("campaign-parent", 1, campaign, theater, Parent),
		edgeFact("mission-parent", 1, mission, campaign, Parent),
		edgeFact("squadron-parent", 1, next, mission, Parent), old, newer, newer, stale,
	))
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 12 || len(snapshot.Nodes) != 6 || len(snapshot.Edges) != 4 {
		t.Fatalf("unexpected replay: %+v", snapshot)
	}
	for _, e := range snapshot.Edges {
		if e.From == lane && e.To != next {
			t.Fatalf("stale membership became current: %+v", e)
		}
	}
}

func TestReplayRefusesInvalidHistory(t *testing.T) {
	node := NodeKey{Lane, "repo-a", "lane-a"}
	valid := nodeFact("first", 1, node)
	newer := valid
	newer.SchemaVersion++
	conflict := nodeFact("first", 2, NodeKey{Lane, "repo-a", "lane-b"})
	badKey := nodeFact("private", 1, NodeKey{Lane, "repo-a", "person@example.invalid"})
	cases := []struct {
		name  string
		input ioReader
		want  error
	}{
		{"unsupported schema", encodeFacts(t, valid, newer), ErrUnsupportedSchema},
		{"conflicting retry", encodeFacts(t, valid, conflict), ErrConflict},
		{"private-shaped identifier", encodeFacts(t, badKey), ErrInvalid},
		{"torn final record", strings.NewReader(strings.TrimSuffix(encodeFacts(t, valid).String(), "\n")), ErrInvalid},
		{"oversized record", strings.NewReader(strings.Repeat("x", MaxRecordBytes+1) + "\n"), ErrLimit},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			snapshot, err := Replay(tt.input)
			if !errors.Is(err, tt.want) || snapshot.Revision != 0 || len(snapshot.Nodes) != 0 {
				t.Fatalf("replay returned %+v, %v; want no snapshot and %v", snapshot, err, tt.want)
			}
		})
	}
}

type ioReader interface{ Read([]byte) (int, error) }

func privateJournalFixture(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "graph")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "graph.jsonl")
}

func TestAppendKeepsPrivateIdempotentJournal(t *testing.T) {
	path := privateJournalFixture(t)
	key := NodeKey{Theater, "local", "beta"}
	r := nodeFact("one", 1, key)
	if err := Append(path, r); err != nil {
		t.Fatal(err)
	}
	if err := Append(path, r); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0600 || bytes.Count(raw, []byte("\n")) != 1 {
		t.Fatalf("journal mode = %o and record count = %d", info.Mode().Perm(), bytes.Count(raw, []byte("\n")))
	}
	snapshot, err := Load(path)
	if err != nil || snapshot.Revision != 1 || len(snapshot.Nodes) != 1 || snapshot.Nodes[0] != key {
		t.Fatalf("load returned %+v, %v", snapshot, err)
	}
}

func TestReplayNodeTombstoneDoesNotResurrectMembership(t *testing.T) {
	lane := NodeKey{Lane, "repo", "lane-a"}
	squad := NodeKey{Squadron, "repo", "sq-a"}
	deleted := nodeFact("lane-tombstone", 2, lane)
	deleted.Delete = true
	first := nodeFact("lane-one", 1, lane)
	recreated := nodeFact("lane-three", 3, lane)
	membership := edgeFact("membership-one", 1, lane, squad, Membership)
	records := []Record{first, nodeFact("squad", 1, squad), membership, deleted, recreated, membership}
	snapshot, err := Replay(encodeFacts(t, records...))
	if err != nil || len(snapshot.Nodes) != 2 || len(snapshot.Edges) != 0 {
		t.Fatalf("recreating a node restored stale edges: %+v, %v", snapshot, err)
	}
	newer := edgeFact("membership-two", 2, lane, squad, Membership)
	snapshot, err = Replay(encodeFacts(t, append(records, newer)...))
	if err != nil || len(snapshot.Edges) != 1 || snapshot.Edges[0].RecordID != newer.ID {
		t.Fatalf("fresh membership was not admitted: %+v, %v", snapshot, err)
	}
}

func TestUnsupportedJournalCanBeReadNeitherAsEmptyNorOverwritten(t *testing.T) {
	path := privateJournalFixture(t)
	newer := []byte("{\"schema_version\":999,\"future\":true}\n")
	if err := os.WriteFile(path, newer, 0600); err != nil {
		t.Fatal(err)
	}
	if snapshot, err := Load(path); !errors.Is(err, ErrUnsupportedSchema) || snapshot.Revision != 0 {
		t.Fatalf("newer journal returned %+v, %v", snapshot, err)
	}
	if err := Append(path, nodeFact("one", 1, NodeKey{Theater, "local", "beta"})); !errors.Is(err, ErrUnsupportedSchema) {
		t.Fatalf("append to newer journal returned %v", err)
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(newer, got) {
		t.Fatalf("append rewrote protected journal: %v", err)
	}
}

func TestConcurrentAppendRetriesAreIdempotent(t *testing.T) {
	path := privateJournalFixture(t)
	r := nodeFact("once", 1, NodeKey{Theater, "local", "beta"})
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- Append(path, r) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || bytes.Count(got, []byte("\n")) != 1 {
		t.Fatalf("concurrent retry journal had %d records, error %v", bytes.Count(got, []byte("\n")), err)
	}
}
