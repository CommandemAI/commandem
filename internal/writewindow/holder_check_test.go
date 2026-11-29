package writewindow

import "testing"

func TestCheckAllowsOnlyTheHoldingSession(t *testing.T) {
	s := New(t.TempDir())
	if _, err := s.HoldWithOptions("fixture", "tests", HoldOptions{HolderSession: "s1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check("fixture", "s1"); err != nil {
		t.Fatalf("holder refused: %v", err)
	}
	for _, session := range []string{"", "s2"} {
		if _, err := s.Check("fixture", session); err == nil {
			t.Fatalf("nonholder %q admitted", session)
		}
	}
}
