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

// The Admiral's own standing staff board enrolls the Admiral as its coordinator member; nothing else may.
func TestAdmiralOwnStaffBoardMayEnrollTheAdmiralOnly(t *testing.T) {
	staff := New("the Admiral's staff", "P", t0)
	staff.Standing, staff.OriginChatTab = true, "P\x01admiral"
	if _, err := staff.Join(JoinInput{ID: "admiral", Role: "coordinator"}, t0); err != nil {
		t.Fatalf("the Admiral's own staff board must enroll the Admiral: %v", err)
	}
	if _, err := staff.Join(JoinInput{ID: "commander"}, t0); !errors.Is(err, ErrReservedMemberName) {
		t.Fatalf("commander stays reserved even on the staff board: %v", err)
	}
	plain := New("t", "P", t0)
	plain.OriginChatTab = "P\x01admiral"
	if _, err := plain.Join(JoinInput{ID: "admiral"}, t0); !errors.Is(err, ErrReservedMemberName) {
		t.Fatalf("a non-standing squadron must still refuse admiral: %v", err)
	}
}
