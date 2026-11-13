package runreview

import (
	"testing"
	"time"
)

func TestOwnerAcknowledgmentBoundaryAndSnapshotIsolation(t *testing.T) {
	m := &Memory{}
	for _, a := range []Acknowledgment{{Kind: "seen", Actor: "agent", At: time.Now()}, {Kind: "seen", Actor: "owner"}, {Kind: "unknown", Actor: "owner", At: time.Now()}} {
		m.Record("r", a)
		s, _ := m.Read()
		if s.Reviewed("r") {
			t.Fatalf("unadmitted acknowledgment hid failure: %+v", a)
		}
	}
	m.Record("r", Acknowledgment{Kind: "seen", Actor: "owner", At: time.Now()})
	s, _ := m.Read()
	if !s.Reviewed("r") {
		t.Fatal("owner acknowledgment ignored")
	}
	delete(s.Records, "r")
	fresh, _ := m.Read()
	if !fresh.Reviewed("r") {
		t.Fatal("caller mutated backend snapshot")
	}
	restore := UseBackend(m)
	defer restore()
	s, _ = Read()
	if !s.Reviewed("r") {
		t.Fatal("composition lost projection")
	}
}
