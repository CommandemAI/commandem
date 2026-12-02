package squadron

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// legacySquadron is the record as a binary built before the handoff verb
// (24c55761d) knew it: no Handoffs field, so a decode/encode drops it.
type legacySquadron struct {
	SchemaVersion int      `json:"schema_version"`
	ID            string   `json:"id"`
	Title         string   `json:"title"`
	Project       string   `json:"project"`
	Coordinator   string   `json:"coordinator,omitempty"`
	Members       []Member `json:"members"`
}

// legacyRewrite mimics the old Update: refuse a file newer than knownSchema,
// otherwise decode into the old struct and write it back.
func legacyRewrite(t *testing.T, p string, knownSchema int) error {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var l legacySquadron
	if err := json.Unmarshal(b, &l); err != nil {
		t.Fatal(err)
	}
	if l.SchemaVersion > knownSchema {
		return ErrNewerSchema
	}
	out, _ := json.MarshalIndent(l, "", "  ")
	return os.WriteFile(p, out, 0o600)
}

func handoffFixture(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	st := &Store{dir: dir}
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := New("t", "p", now)
	s.Coordinator = "a"
	s.Members = []Member{{ID: "a"}, {ID: "b"}}
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	return st, s.ID
}

func TestOldSchemaWriterRefusesFileWithHandoffs(t *testing.T) {
	st, id := handoffFixture(t)
	p := filepath.Join(st.dir, id+".json")
	if err := st.Update(id, func(s *Squadron) error { return s.HandOff("b", time.Now()) }); err != nil {
		t.Fatal(err)
	}
	if err := legacyRewrite(t, p, 3); err == nil {
		b, _ := os.ReadFile(p)
		t.Fatalf("a schema-3 writer rewrote a file carrying handoffs (handoffs dropped): %s", b)
	}
	got, err := st.Load(id)
	if err != nil || len(got.Handoffs) != 1 || got.CurrentCoordinator() != "b" || got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("current writer must keep handoffs in the current schema: %v %+v", err, got)
	}
	// A further current-version update round-trips them.
	if err := st.Update(id, func(s *Squadron) error { s.Title = "t2"; return nil }); err != nil {
		t.Fatal(err)
	}
	got, _ = st.Load(id)
	if len(got.Handoffs) != 1 || got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("round trip lost handoffs: %+v", got)
	}
}

func TestCurrentWriterMigratesV4Handoff(t *testing.T) {
	st := OpenAt(t.TempDir())
	const id = "sq-0000beef"
	path := filepath.Join(st.dir, id+".json")
	body := []byte(`{"schema_version":4,"id":"sq-0000beef","title":"Legacy handoff","handle":"legacy-handoff","coordinator":"a","handoffs":[{"from":"a","to":"b","at":"2026-12-01T00:00:00Z"}],"members":[]}`)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(id, func(s *Squadron) error { s.Title = "Updated handoff"; return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load(id)
	if err != nil || got.SchemaVersion != CurrentSchemaVersion || got.CurrentCoordinator() != "b" || got.Title != "Updated handoff" {
		t.Fatalf("v4 handoff migration = %+v, %v", got, err)
	}
}
