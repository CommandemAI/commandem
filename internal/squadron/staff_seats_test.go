package squadron

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
)

func TestStaffSeatRequiresAuthorityAndSpawnEvidence(t *testing.T) {
	now := time.Unix(100, 0)
	project, admiral, worker := "Fixture", "Fixture\x01admiral", "Fixture\x01worker"
	pid, birth := int64(42), "process start"
	sq := New("the Admiral's staff", project, now)
	sq.Standing, sq.Coordinator, sq.OriginChatTab = true, "admiral", admiral
	if _, err := sq.Join(JoinInput{ID: "admiral", Role: "coordinator"}, now); err != nil {
		t.Fatal(err)
	}
	if err := sq.BindCoordinator("admiral", laneid.NormalizeKey(admiral), now); err != nil {
		t.Fatal(err)
	}
	store := OpenAt(t.TempDir())
	if err := store.Create(sq); err != nil {
		t.Fatal(err)
	}
	evidence := StaffSeatEvidence{
		ObservedAdmiralKey: admiral,
		SpawnPID:           pid,
		SpawnStart:         birth,
		Spawn:              chatlanes.Entry{Project: &project, PreferenceKey: &worker, PID: &pid, Lstart: &birth},
	}
	match := func(gotPID int, gotBirth string) bool { return gotPID == int(pid) && gotBirth == birth }
	bind := func(seat StaffSeat, expected string, evidence StaffSeatEvidence, live func(int, string) bool) error {
		return store.BindStaffSeat(sq.ID, seat, expected, func() (StaffSeatEvidence, error) { return evidence, nil }, live)
	}
	for _, tc := range []struct {
		name   string
		change func(*StaffSeatEvidence)
	}{
		{"self assigned despite terminal hint", func(e *StaffSeatEvidence) { e.ObservedAdmiralKey = worker; e.VerifiedOwnerTerminal = true }},
		{"normalized key spoof", func(e *StaffSeatEvidence) { e.ObservedAdmiralKey = laneid.NormalizeKey(admiral) }},
		{"missing authority", func(e *StaffSeatEvidence) { e.ObservedAdmiralKey = "" }},
		{"placeholder app process only", func(e *StaffSeatEvidence) { e.Spawn.OwnerPID = e.Spawn.PID; e.Spawn.PID = nil }},
		{"stale birth", func(e *StaffSeatEvidence) { e.SpawnStart = "different" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := evidence
			tc.change(&bad)
			if err := bind(StaffAuditor, "", bad, match); err == nil {
				t.Fatal("ineligible evidence installed a seat")
			}
			saved, err := store.Load(sq.ID)
			if err != nil || len(saved.StaffSeatLanes) != 0 {
				t.Fatalf("refusal changed the board, err=%v", err)
			}
		})
	}
	if err := bind(StaffAuditor, "", evidence, func(int, string) bool { return false }); err == nil {
		t.Fatal("dead proxy installed a seat")
	}
	if err := bind(StaffAuditor, "", evidence, match); err != nil {
		t.Fatal(err)
	}
	if err := bind(StaffResearcher, "", evidence, match); err == nil {
		t.Fatal("one proxy occupied two seats")
	}
	next := "Fixture\x01next"
	evidence.Spawn.PreferenceKey = &next
	evidence.ObservedAdmiralKey, evidence.VerifiedOwnerTerminal = "", true
	if err := bind(StaffAuditor, "", evidence, match); err == nil {
		t.Fatal("stale creator moved the seat")
	}
	if err := bind(StaffAuditor, worker, evidence, match); err != nil {
		t.Fatal(err)
	}
	saved, err := store.Load(sq.ID)
	if err != nil || saved.StaffSeatLanes[StaffAuditor] != next || len(saved.Members) != 1 {
		t.Fatalf("move did not persist exactly the raw key, err=%v", err)
	}
}
