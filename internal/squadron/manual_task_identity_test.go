package squadron

import (
	"testing"
	"time"
)

// Join and Beat already accept durable task IDs when resolving task titles.
// The board must resolve the same identity when deriving assignment and state.
func TestManualBoardDurableTaskIdentity(t *testing.T) {
	for _, operation := range []string{"join", "beat", "legacy"} {
		t.Run(operation, func(t *testing.T) {
			s := manualBoard()
			in := JoinInput{ID: "worker", ChatAddress: "chat:worker"}
			if operation == "join" {
				in.TaskRef = "t-a"
			}
			if _, err := s.Join(in, t0); err != nil {
				t.Fatal(err)
			}
			switch operation {
			case "beat":
				if _, _, err := s.Beat(BeatInput{ID: "worker", TaskRef: ptr("t-a")}, t0); err != nil {
					t.Fatal(err)
				}
			case "legacy":
				// Older records can carry the member ref without a task claim.
				s.Member("worker").TaskRef = "t-a"
			}
			assertState := func(want string) {
				t.Helper()
				v := Derive(s, t0.Add(time.Minute), Deps{})
				got := boardState(v, "1")
				if got.BoardState != want || got.Holder != "worker" || got.HolderAddress != "chat:worker" || got.Unassigned {
					t.Fatalf("durable task ID: want %s held by worker, got %+v", want, got)
				}
				other := boardState(v, "2")
				if other.BoardState != BoardPending || !other.Unassigned || other.Holder != "" {
					t.Fatalf("unassigned control: %+v", other)
				}
				if s.PlannedTasks[0].State != "" || s.PlannedTasks[0].BoardState != "" {
					t.Fatal("manual derivation must not persist queue or board state")
				}
			}
			assertState(BoardClaimed)
			if _, _, err := s.Beat(BeatInput{ID: "worker", Status: StatusDone}, t0.Add(time.Minute)); err != nil {
				t.Fatal(err)
			}
			assertState(BoardReady)
		})
	}
}
