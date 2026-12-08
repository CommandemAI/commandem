package squadron

import (
	"encoding/json"
	"testing"
)

func TestVerifiedEnrollmentPersistsMemberLaneKey(t *testing.T) {
	s := &Squadron{}
	if _, err := s.JoinWithVerifiedLane(JoinInput{
		ID: "builder", ChatAddress: "claude@old",
	}, "builder-lane", t0); err != nil {
		t.Fatal(err)
	}
	newAddress := "claude@new"
	if _, _, err := s.Beat(BeatInput{ID: "builder", ChatAddress: &newAddress}, t0); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(s.Member("builder"))
	if err != nil {
		t.Fatal(err)
	}
	var stored map[string]any
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	if stored["lane_key"] != "builder-lane" || stored["chat_address"] != newAddress {
		t.Fatalf("expected a stable lane key and changed address, got %s", raw)
	}
}

func TestAdvisoryMemberLaneKeySurvivesStoreUpdate(t *testing.T) {
	st, id := boundHandoffFixture(t)
	if err := st.Update(id, func(s *Squadron) error {
		_, err := s.Join(JoinInput{ID: "new-member", LaneKey: "new-lane"}, t0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.Update(id, func(s *Squadron) error {
		_, err := s.Join(JoinInput{ID: "new-member", LaneKey: "other-lane"}, t0)
		return err
	}); err == nil {
		t.Fatal("rejoin replaced the member lane key")
	}
	if err := st.Update(id, func(s *Squadron) error {
		_, _, err := s.Beat(BeatInput{ID: "new-member"}, t0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s, err := st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	member := s.Member("new-member")
	if member == nil || member.LaneKey != "new-lane" || member.FirstBeatAt == nil ||
		s.TrustedMemberLanes["new-member"] != "" {
		t.Fatalf("advisory lane key or heartbeat drifted: %+v", member)
	}
}
