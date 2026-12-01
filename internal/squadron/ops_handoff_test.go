package squadron

import (
	"testing"
	"time"
)

func TestHandOffAppendsAndLeavesCreationCoordinator(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := &Squadron{ID: "sq-1", Coordinator: "a", Members: []Member{{ID: "a"}, {ID: "b"}, {ID: "gone", LeftAt: &now}}}
	for _, bad := range []string{"", "a", "nobody", "gone"} {
		if err := s.HandOff(bad, now); err == nil {
			t.Errorf("HandOff(%q) must be refused", bad)
		}
	}
	if err := s.HandOff("b", now); err != nil {
		t.Fatal(err)
	}
	if s.Coordinator != "a" || s.CurrentCoordinator() != "b" || len(s.Handoffs) != 1 || s.Handoffs[0].From != "a" {
		t.Fatalf("state after hand-off: %+v", s)
	}
	if err := s.HandOff("a", now); err != nil || s.CurrentCoordinator() != "a" || len(s.Handoffs) != 2 {
		t.Fatalf("hand back: %v %+v", err, s.Handoffs)
	}
}
