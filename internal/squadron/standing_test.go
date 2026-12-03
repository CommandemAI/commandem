package squadron

import (
	"encoding/json"
	"testing"
)

func TestStandingSquadronSuppressesAutomaticClose(t *testing.T) {
	for _, standing := range []bool{false, true} {
		board := abandonBoard(t, "coord", "coord", "builder")
		if standing {
			if err := json.Unmarshal([]byte(`{"standing":true}`), board); err != nil {
				t.Fatal(err)
			}
		}

		view := Derive(board, pastBound, inventory(false))
		if view.AutoCloseAbandoned == standing {
			t.Errorf("standing=%t: abandonment close = %t", standing, view.AutoCloseAbandoned)
		}
		wire, err := json.Marshal(view)
		if err != nil {
			t.Fatal(err)
		}
		var keys map[string]json.RawMessage
		if err := json.Unmarshal(wire, &keys); err != nil {
			t.Fatal(err)
		}
		if value, present := keys["standing"]; present != standing || (present && string(value) != "true") {
			t.Errorf("standing=%t: unexpected public standing key %s", standing, value)
		}
		for i := range board.Members {
			board.Members[i].Status = StatusDone
		}
		probes := 0
		deps := Deps{AutoClose: func(Member) string {
			probes++
			return ""
		}}
		if got := Derive(board, pastBound, deps); got.AutoCloseReady == standing || board.MayAutoClose() == standing {
			t.Errorf("standing=%t: landed work close = %t, candidate = %t", standing, got.AutoCloseReady, board.MayAutoClose())
		}
		if standing && probes != 0 {
			t.Error("standing board ran automatic-close Git probes")
		}
		if err := board.Close(pastBound); err != nil || !board.Closed() {
			t.Fatalf("standing=%t: explicit close failed: %v", standing, err)
		}
	}
}

func TestStandingSquadronUsesNewSchemaStamp(t *testing.T) {
	board := New("Standing fixture", "Fixture", t0)
	if err := json.Unmarshal([]byte(`{"standing":true}`), board); err != nil {
		t.Fatal(err)
	}
	if board.SchemaVersion <= 7 {
		t.Error("standing board can be rewritten by a v7 writer")
	}
	dir := t.TempDir()
	store := OpenAt(dir)
	if err := store.Create(board); err != nil {
		t.Fatal(err)
	}
	loaded, err := store.Load(board.ID)
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(loaded)
	if err != nil {
		t.Fatal(err)
	}
	var flags struct {
		Standing bool `json:"standing"`
	}
	if err := json.Unmarshal(wire, &flags); err != nil || !flags.Standing {
		t.Fatal("standing flag was lost on persisted read")
	}
}
