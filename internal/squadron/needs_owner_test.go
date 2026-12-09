package squadron

import (
	"testing"
	"time"
)

func TestMemberNeedsOwner(t *testing.T) {
	left := t0
	cases := []struct {
		name string
		m    Member
		st   Staleness
		want bool
	}{
		{"running fresh", Member{Status: StatusRunning}, StalenessFresh, false},
		{"waiting owner", Member{Status: StatusWaitingOwner}, StalenessFresh, true},
		{"blocked", Member{Status: StatusBlocked}, StalenessFresh, true},
		{"running stale", Member{Status: StatusRunning}, StalenessStale, true},
		{"running dead", Member{Status: StatusRunning}, StalenessDead, true},
		{"done dead", Member{Status: StatusDone}, StalenessDead, false},
		{"stopped", Member{Status: StatusStopped}, StalenessDead, false},
		{"waiting build slot", Member{Status: StatusWaitingBuildSlot}, StalenessQuiet, false},
		{"left", Member{Status: StatusBlocked, LeftAt: &left}, StalenessFresh, false},
		{"dismissed", Member{Status: StatusBlocked, Dismissed: true}, StalenessFresh, false},
	}
	for _, c := range cases {
		if got := memberNeedsOwner(c.m, c.st); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDeriveSetsNeedsOwner(t *testing.T) {
	s := New("t", "Proj", t0)
	if _, err := s.Join(JoinInput{ID: "a", Task: "x"}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(JoinInput{ID: "b", Task: "y"}, t0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Beat(BeatInput{ID: "b", Status: StatusWaitingOwner}, t0); err != nil {
		t.Fatal(err)
	}
	v := Derive(s, t0.Add(time.Second), Deps{})
	got := map[string]bool{}
	for _, m := range v.Members {
		got[m.ID] = m.NeedsOwner
	}
	if got["a"] || !got["b"] {
		t.Fatalf("needs_owner = %v, want only b", got)
	}
}
