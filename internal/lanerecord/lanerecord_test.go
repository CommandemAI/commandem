package lanerecord

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func setup(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", d)
	return d
}

func TestRoundTripAndModes(t *testing.T) {
	d := setup(t)
	r := &Record{LaneID: "pane\x01tab:1", Project: "P", Open: true, Agent: "claude", State: StateIdle}
	if err := Write(r); err != nil {
		t.Fatal(err)
	}
	got, err := Read(r.LaneID)
	if err != nil || got == nil || got.State != StateIdle || got.SchemaVersion != SchemaVersion {
		t.Fatalf("got %+v err %v", got, err)
	}
	st, _ := os.Stat(filepath.Join(d, "lanes"))
	if st.Mode().Perm() != 0o700 {
		t.Fatalf("dir mode %v", st.Mode().Perm())
	}
	fi, _ := os.Stat(Path(r.LaneID))
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("file mode %v", fi.Mode().Perm())
	}
}

func TestAbsentReadsNil(t *testing.T) {
	setup(t)
	got, err := Read("nope")
	if got != nil || err != nil {
		t.Fatalf("got %v %v", got, err)
	}
}

func TestNewerSchemaRefusesWrite(t *testing.T) {
	setup(t)
	id := "lane-a"
	if err := os.MkdirAll(filepath.Dir(Path(id)), 0o700); err != nil {
		t.Fatal(err)
	}
	orig := []byte(`{"schema_version":99,"lane_id":"lane-a","state":"idle"}`)
	if err := os.WriteFile(Path(id), orig, 0o600); err != nil {
		t.Fatal(err)
	}
	err := Write(&Record{LaneID: id, State: StateStopped})
	if !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("want ErrNewerSchema, got %v", err)
	}
	b, _ := os.ReadFile(Path(id))
	if string(b) != string(orig) {
		t.Fatalf("file was rewritten: %s", b)
	}
}

func TestCorruptIsQuarantined(t *testing.T) {
	setup(t)
	id := "lane-b"
	os.MkdirAll(filepath.Dir(Path(id)), 0o700)
	os.WriteFile(Path(id), []byte("{not json"), 0o600)
	got, err := Read(id)
	if got != nil || err != nil {
		t.Fatalf("want absent, got %v %v", got, err)
	}
	if _, err := os.Stat(Path(id) + ".corrupt"); err != nil {
		t.Fatalf("no quarantine: %v", err)
	}
	if _, err := os.Stat(Path(id)); !os.IsNotExist(err) {
		t.Fatalf("original still present")
	}
	// A write after quarantine succeeds.
	if err := Write(&Record{LaneID: id, State: StateNeverStarted}); err != nil {
		t.Fatal(err)
	}
}

func TestInvalidStateRejected(t *testing.T) {
	setup(t)
	if err := Write(&Record{LaneID: "x", State: "bogus"}); err == nil {
		t.Fatal("want error for unknown state")
	}
}

func TestStatesMatchVocab(t *testing.T) {
	b, err := os.ReadFile("../../contract/vocab.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct {
		States []string `json:"lane_record_states"`
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(v.States, States) {
		t.Fatalf("vocab %v != code %v", v.States, States)
	}
}
