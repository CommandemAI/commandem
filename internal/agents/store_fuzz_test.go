package agents

import (
	"os"
	"path/filepath"
	"testing"
)

// FuzzLoadStoreAt drives the agents.json read-and-quarantine path with arbitrary
// bytes written to a real (temp) file, then EXERCISES the loaded store. The
// decode itself is json.Unmarshal (panic-safe); the point is the whole contract:
// a corrupt or hostile agents.json must (1) never panic, (2) never surface a
// hard error for a readable file -- it self-heals to an empty store, quarantining
// the bytes -- and (3) leave the store safe to USE (ListRuns iterates + sorts the
// decoded runs; a malformed runs array must not crash that).
//
// One reused temp file (not t.TempDir per iteration) keeps -fuzz from spawning
// millions of dirs.
//
//	go test ./internal/agents -run x -fuzz FuzzLoadStoreAt
func FuzzLoadStoreAt(f *testing.F) {
	dir, err := os.MkdirTemp("", "agentsfuzz")
	if err != nil {
		f.Fatal(err)
	}
	f.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "agents.json")

	f.Add([]byte(""))
	f.Add([]byte("{}"))
	f.Add([]byte("not json at all"))
	f.Add([]byte(`{"schema_version":2,"agents":{},"runs":[]}`))
	f.Add([]byte(`{"runs":[null,{"run_id":""},{"run_id":"r1","project":"p","phase":"queued"}]}`))
	f.Add([]byte(`{"runs":[{"run_id":"r","phase":"executing","pid":-1,"turns":-5}]}`))
	f.Add([]byte(`{"schema_version":99999,"runs":[{"run_id":"r"}]}`)) // future schema (read tolerates)
	f.Add([]byte(`{"agents":{"p":{"phase":"weird-phase"}}}`))

	f.Fuzz(func(t *testing.T, data []byte) {
		if err := os.WriteFile(path, data, 0o644); err != nil {
			t.Skip()
		}
		// Clear any quarantine sibling from a prior iteration so it can't
		// accumulate; LoadStoreAt re-creates it on the next corrupt input.
		defer os.Remove(path + ".corrupt")

		s, err := LoadStoreAt(path)
		if err != nil {
			t.Fatalf("LoadStoreAt errored on a readable file: %v", err)
		}
		if s == nil {
			t.Fatal("nil store with nil error")
		}
		// Post-decode use must be total: iterate + sort the runs, look one up,
		// and read a project state. None of these may panic on hostile data.
		for _, r := range s.ListRuns() {
			if r == nil {
				t.Fatal("ListRuns returned a nil run (nil entries must be filtered)")
			}
		}
		_ = s.GetRun("r1")
		_ = s.Get("p")
	})
}
