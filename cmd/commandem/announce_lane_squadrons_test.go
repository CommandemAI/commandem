package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestLaneSquadronsReportsEnrollment(t *testing.T) {
	st := squadron.OpenAt(t.TempDir())
	sq := squadron.New("Ship it", "alpha", time.Now())
	if err := st.Create(sq); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(sq.ID, func(s *squadron.Squadron) error {
		_, err := s.Join(squadron.JoinInput{ID: "claude-1", SessionID: "sess-in", EnrolledBy: "dispatch"}, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	in, out := "sess-in", "sess-out"
	rows := laneSquadrons([]chatlanes.Entry{{SessionID: &in}, {SessionID: &out}}, st)
	if len(rows) != 2 || rows[0].SquadronID != sq.ID || rows[0].SquadronName != "Ship it" || rows[0].EnrolledBy != "dispatch" {
		t.Fatalf("enrolled lane: %+v", rows)
	}
	if rows[1].EnrolledBy != "none" || rows[1].SquadronID != "" {
		t.Fatalf("unenrolled lane must read none: %+v", rows[1])
	}
}
