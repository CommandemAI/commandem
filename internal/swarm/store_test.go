package swarm

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func newStored(t *testing.T, st *Store, name string, created time.Time) *Swarm {
	t.Helper()
	s := New(OriginConduct, "goal "+name, created)
	s.Name = name
	if _, err := s.AddWorker(Worker{Project: "alpha", Task: "task"}, "owner", created); err != nil {
		t.Fatal(err)
	}
	if err := st.Create(s); err != nil {
		t.Fatalf("Create(%s): %v", name, err)
	}
	return s
}

func TestStoreCreateLoadRoundTrip(t *testing.T) {
	st := OpenAt(t.TempDir())
	s := newStored(t, st, "audit", t0)
	got, err := st.Load(s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != s.ID || got.Name != "audit" || got.SchemaVersion != CurrentSchemaVersion || len(got.Workers) != 1 {
		t.Fatalf("round trip lost data: %+v", got)
	}
	info, err := os.Stat(filepath.Join(st.Dir(), s.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("record mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestStoreCreateRefusesDuplicateID(t *testing.T) {
	st := OpenAt(t.TempDir())
	s := newStored(t, st, "a", t0)
	dup := *s
	if err := st.Create(&dup); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate Create err = %v, want ErrExists", err)
	}
	bad := New(OriginConduct, "g", t0)
	bad.ID = "../escape"
	if err := st.Create(bad); err == nil {
		t.Fatal("Create accepted a non-swarm id (path traversal)")
	}
}

func TestStoreUpdateRefusesNewerSchema(t *testing.T) {
	st := OpenAt(t.TempDir())
	s := newStored(t, st, "a", t0)
	p := filepath.Join(st.Dir(), s.ID+".json")
	raw, _ := os.ReadFile(p)
	var m map[string]any
	_ = json.Unmarshal(raw, &m)
	m["schema_version"] = CurrentSchemaVersion + 1
	m["future_field"] = "keep me"
	raw, _ = json.Marshal(m)
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	// Reads tolerate a future version...
	if _, err := st.Load(s.ID); err != nil {
		t.Fatalf("Load of a newer-schema record failed: %v", err)
	}
	// ...but a read-modify-write must refuse, so an older binary can't strip
	// fields a newer one wrote.
	err := st.Update(s.ID, func(sw *Swarm) error { sw.Name = "clobbered"; return nil })
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Update err = %v, want ErrNewerSchema", err)
	}
	after, _ := os.ReadFile(p)
	if !strings.Contains(string(after), "keep me") || strings.Contains(string(after), "clobbered") {
		t.Fatalf("refused Update still rewrote the file: %s", after)
	}
}

func TestStoreQuarantinesCorruptRecord(t *testing.T) {
	st := OpenAt(t.TempDir())
	good := newStored(t, st, "good", t0)
	bad := newStored(t, st, "bad", t0.Add(time.Minute))
	p := filepath.Join(st.Dir(), bad.ID+".json")
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Load(bad.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Load(corrupt) err = %v, want ErrNotFound", err)
	}
	if _, err := os.Stat(p + ".corrupt"); err != nil {
		t.Fatalf("corrupt bytes were not quarantined: %v", err)
	}
	// One corrupt record never hides the others.
	all, err := st.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].ID != good.ID {
		t.Fatalf("List after corruption = %d records, want only %s", len(all), good.ID)
	}
	// And an Update of the quarantined id reports it missing rather than
	// seeding an empty record over recoverable bytes.
	if err := st.Update(bad.ID, func(*Swarm) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(corrupt) err = %v, want ErrNotFound", err)
	}
}

func TestStoreUpdateSerializesConcurrentWriters(t *testing.T) {
	st := OpenAt(t.TempDir())
	s := newStored(t, st, "race", t0)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- st.Update(s.ID, func(sw *Swarm) error {
				sw.AppendEvent(Event{At: t0, Kind: EventSteered, Actor: "owner"})
				return nil
			})
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, _ := st.Load(s.ID)
	steered := 0
	for _, e := range got.Events {
		if e.Kind == EventSteered {
			steered++
		}
	}
	if steered != n {
		t.Fatalf("steered events = %d, want %d (a lost update means writers were not serialized)", steered, n)
	}
}

func TestResolveByIDPrefixAndName(t *testing.T) {
	st := OpenAt(t.TempDir())
	a := newStored(t, st, "Dep Audit", t0)
	b := newStored(t, st, "readme pass", t0.Add(time.Hour))
	if got, err := st.Resolve(a.ID); err != nil || got.ID != a.ID {
		t.Fatalf("exact id: %v %v", got, err)
	}
	if got, err := st.Resolve("dep audit"); err != nil || got.ID != a.ID {
		t.Fatalf("name (case-insensitive): %v %v", got, err)
	}
	// A unique id prefix resolves.
	if got, err := st.Resolve(b.ID[:len(b.ID)-4]); err != nil || got.ID != b.ID {
		t.Fatalf("id prefix: %v %v", got, err)
	}
	// "sw-" prefixes both: ambiguity is an error that names the candidates.
	_, err := st.Resolve("sw-")
	if !errors.Is(err, ErrAmbiguous) || !strings.Contains(err.Error(), a.ID) || !strings.Contains(err.Error(), b.ID) {
		t.Fatalf("ambiguous err = %v", err)
	}
	if _, err := st.Resolve("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown err = %v, want ErrNotFound", err)
	}
	// List is newest first.
	all, _ := st.List()
	if len(all) != 2 || all[0].ID != b.ID {
		t.Fatalf("List order wrong: %v", []string{all[0].ID, all[1].ID})
	}
}
