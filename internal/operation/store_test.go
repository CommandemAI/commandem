package operation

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

func newStoredOperation(t *testing.T, st *Store, name string, created time.Time) *Operation {
	t.Helper()
	c := New(name, "2026-W42", created)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{ID: "s0-l1", Project: "alpha", MissionRef: "alpha@m-0000000a", Title: "t", Task: "do it", State: LanePlanned}}},
	}
	if err := st.Create(c); err != nil {
		t.Fatalf("Create(%s): %v", name, err)
	}
	return c
}

// TestStoreCreateLoadRoundTrip is the P1 acceptance test "round-trip
// durability": a record written by Create reads back byte-for-byte
// equivalent (id, name, schema, stages/lanes) with mode 0600.
func TestStoreCreateLoadRoundTrip(t *testing.T) {
	st := OpenAt(t.TempDir())
	c := newStoredOperation(t, st, "week-42", t0)
	got, err := st.Load(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != c.ID || got.Name != "week-42" || got.SchemaVersion != CurrentSchemaVersion {
		t.Fatalf("round trip lost top-level data: %+v", got)
	}
	if len(got.Stages) != 1 || len(got.Stages[0].Lanes) != 1 || got.Stages[0].Lanes[0].MissionRef != "alpha@m-0000000a" {
		t.Fatalf("round trip lost stage/lane data: %+v", got.Stages)
	}
	info, err := os.Stat(filepath.Join(st.Dir(), c.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("record mode = %v, want 0600", info.Mode().Perm())
	}
}

func TestStoreCreateRefusesDuplicateIDAndPathEscape(t *testing.T) {
	st := OpenAt(t.TempDir())
	c := newStoredOperation(t, st, "a", t0)
	dup := *c
	if err := st.Create(&dup); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate Create err = %v, want ErrExists", err)
	}
	bad := New("g", "2026-W42", t0)
	bad.ID = "../escape"
	if err := st.Create(bad); err == nil {
		t.Fatal("Create accepted a non-operation id (path traversal)")
	}
}

func TestStoreCreateRefusesStructuralOverflow(t *testing.T) {
	st := OpenAt(t.TempDir())
	c := New("big", "2026-W42", t0)
	for i := 0; i < MaxStages+1; i++ {
		c.Stages = append(c.Stages, Stage{Index: i})
	}
	if err := st.Create(c); !errors.Is(err, ErrTooManyStages) {
		t.Fatalf("Create() err = %v, want ErrTooManyStages", err)
	}
	if _, err := os.Stat(filepath.Join(st.Dir(), c.ID+".json")); err == nil {
		t.Fatal("Create() wrote a file despite refusing the record")
	}
}

// TestStoreUpdateRefusesNewerSchema is the P1 acceptance test "newer-schema
// write refused": a read tolerates a future schema version (unknown fields
// ignored), but a read-modify-write refuses outright so an older binary can
// never strip fields a newer one wrote.
func TestStoreUpdateRefusesNewerSchema(t *testing.T) {
	st := OpenAt(t.TempDir())
	c := newStoredOperation(t, st, "a", t0)
	p := filepath.Join(st.Dir(), c.ID+".json")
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
	if _, err := st.Load(c.ID); err != nil {
		t.Fatalf("Load of a newer-schema record failed: %v", err)
	}
	// ...but a read-modify-write must refuse.
	err := st.Update(c.ID, func(cc *Operation) error { cc.Name = "clobbered"; return nil })
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("Update err = %v, want ErrNewerSchema", err)
	}
	after, _ := os.ReadFile(p)
	if !strings.Contains(string(after), "keep me") || strings.Contains(string(after), "clobbered") {
		t.Fatalf("refused Update still rewrote the file: %s", after)
	}
}

// TestStoreQuarantinesCorruptRecord is the P1 acceptance test "corrupt file
// quarantined": a record that fails to parse is renamed to <id>.json.corrupt
// (bytes survive for recovery) rather than silently read as empty and
// re-saved over.
func TestStoreQuarantinesCorruptRecord(t *testing.T) {
	st := OpenAt(t.TempDir())
	good := newStoredOperation(t, st, "good", t0)
	bad := newStoredOperation(t, st, "bad", t0.Add(time.Minute))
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
	if err := st.Update(bad.ID, func(*Operation) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Update(corrupt) err = %v, want ErrNotFound", err)
	}
}

func TestStoreUpdateSerializesConcurrentWriters(t *testing.T) {
	st := OpenAt(t.TempDir())
	c := newStoredOperation(t, st, "race", t0)
	const n = 24
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- st.Update(c.ID, func(cc *Operation) error {
				cc.AppendEvent(Event{At: t0, Kind: EventResumed, Actor: "owner"})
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
	got, _ := st.Load(c.ID)
	resumed := 0
	for _, e := range got.Events {
		if e.Kind == EventResumed {
			resumed++
		}
	}
	if resumed != n {
		t.Fatalf("resumed events = %d, want %d (a lost update means writers were not serialized)", resumed, n)
	}
}

func TestResolveByIDPrefixAndName(t *testing.T) {
	st := OpenAt(t.TempDir())
	a := newStoredOperation(t, st, "Week Of Oct", t0)
	b := newStoredOperation(t, st, "catchup week", t0.Add(time.Hour))
	if got, err := st.Resolve(a.ID); err != nil || got.ID != a.ID {
		t.Fatalf("exact id: %v %v", got, err)
	}
	if got, err := st.Resolve("week of oct"); err != nil || got.ID != a.ID {
		t.Fatalf("name (case-insensitive): %v %v", got, err)
	}
	if got, err := st.Resolve(b.ID[:len(b.ID)-4]); err != nil || got.ID != b.ID {
		t.Fatalf("id prefix: %v %v", got, err)
	}
	_, err := st.Resolve("op-")
	if !errors.Is(err, ErrAmbiguous) || !strings.Contains(err.Error(), a.ID) || !strings.Contains(err.Error(), b.ID) {
		t.Fatalf("ambiguous err = %v", err)
	}
	if _, err := st.Resolve("nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown err = %v, want ErrNotFound", err)
	}
	all, _ := st.List()
	if len(all) != 2 || all[0].ID != b.ID {
		t.Fatalf("List order wrong: %v", []string{all[0].ID, all[1].ID})
	}
}

// TestOperationSurvivesReloadFromDisk is the P1 acceptance test "a restart
// test proving state alone reconstructs the plan": build an operation with
// stage 0 already integrated and stage 1 still planned, persist it, then
// open a BRAND NEW Store value (no shared Go state with the writer beyond
// the directory path -- the same shape a fresh `commandem runner` process
// would see after a crash/restart) and confirm Derive/StageDisplayStatuses
// on the reloaded record agree with the pre-restart view, using nothing but
// the bytes on disk.
func TestOperationSurvivesReloadFromDisk(t *testing.T) {
	dir := t.TempDir()
	st := OpenAt(dir)

	c := New("restart", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{
			Index:       0,
			Lanes:       []Lane{{ID: "s0-l1", Project: "alpha", MissionRef: "alpha@m-0000000a", Title: "A", Task: "x", State: LaneIntegrated}},
			Integration: &Integration{Status: "passed", Landed: []string{"s0-l1"}},
		},
		{
			Index: 1,
			Lanes: []Lane{{ID: "s1-l1", Project: "beta", MissionRef: "beta@m-0000000b", Title: "B", Task: "y", State: LanePlanned}},
		},
	}
	if err := st.Create(c); err != nil {
		t.Fatal(err)
	}

	wantStatus := Derive(c, t0)
	wantStageStatuses := StageDisplayStatuses(c)

	// Simulate a process restart: a fresh Store value, a fresh Load -- no
	// Go-level state survives from the writer above except the file on disk.
	reloaded, err := OpenAt(dir).Load(c.ID)
	if err != nil {
		t.Fatal(err)
	}

	gotStatus := Derive(reloaded, t0)
	gotStageStatuses := StageDisplayStatuses(reloaded)

	if gotStatus != wantStatus {
		t.Fatalf("status after reload = %s, want %s (derived purely from disk must match the pre-restart view)", gotStatus, wantStatus)
	}
	if len(gotStageStatuses) != len(wantStageStatuses) {
		t.Fatalf("stage status count after reload = %d, want %d", len(gotStageStatuses), len(wantStageStatuses))
	}
	for i := range wantStageStatuses {
		if gotStageStatuses[i] != wantStageStatuses[i] {
			t.Fatalf("stage %d status after reload = %s, want %s", i, gotStageStatuses[i], wantStageStatuses[i])
		}
	}
	if gotStatus != StatusScheduled {
		t.Fatalf("status = %s, want scheduled (stage 1 still has work left)", gotStatus)
	}
	if gotStageStatuses[0] != StageDone {
		t.Fatalf("stage 0 = %s, want done", gotStageStatuses[0])
	}
	if gotStageStatuses[1] != StageReady {
		t.Fatalf("stage 1 = %s, want ready: unblocked because stage 0 is done, reconstructed from the reloaded record alone", gotStageStatuses[1])
	}
}
