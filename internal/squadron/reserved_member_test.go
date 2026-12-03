package squadron

import (
	"errors"
	"strings"
	"testing"
)

// Stage 6 (Mission m-004f079c): admiral and commander name the fleet
// orchestrator, so neither may be a squadron member name.
func TestJoinRejectsAdmiralAndCommanderAsMemberNames(t *testing.T) {
	for _, name := range []string{"admiral", "Admiral", "commander", "COMMANDER", "@admiral", " commander "} {
		s := New("t", "P", t0)
		_, err := s.Join(JoinInput{ID: name}, t0)
		if !errors.Is(err, ErrReservedMemberName) {
			t.Fatalf("%q: want ErrReservedMemberName, got %v", name, err)
		}
		if !strings.Contains(err.Error(), "Admiral") || !strings.Contains(err.Error(), "--as") {
			t.Errorf("%q: the error must say why and what to do: %v", name, err)
		}
		if len(s.Members) != 0 {
			t.Errorf("%q: a rejected name must not enroll a member", name)
		}
	}
}

func TestJoinStillAcceptsOrdinaryMemberNames(t *testing.T) {
	for _, name := range []string{"claude-4", "admiralty", "commanders", "coordinator"} {
		s := New("t", "P", t0)
		if _, err := s.Join(JoinInput{ID: name}, t0); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
}
