package squadron

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func boundHandoffFixture(t *testing.T) (*Store, string) {
	t.Helper()
	st := OpenAt(t.TempDir())
	s := New("Bound handoff", "fixture", t0)
	for _, id := range []string{"coordinator", "builder", "reviewer"} {
		if _, err := s.Join(JoinInput{ID: id}, t0); err != nil {
			t.Fatal(err)
		}
	}
	s.Coordinator = "coordinator"
	s.CoordinatorBinding = &CoordinatorBinding{MemberID: "coordinator", LaneKey: "coordinator-lane"}
	s.TrustedMemberLanes = map[string]string{"coordinator": "coordinator-lane", "builder": "builder-lane", "reviewer": "reviewer-lane"}
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	return st, s.ID
}

func TestBoundHandoffRequiresProtectedCallerAndTarget(t *testing.T) {
	st, id := boundHandoffFixture(t)
	if err := st.Update(id, func(s *Squadron) error {
		_, err := s.Join(JoinInput{ID: "coordinator", SessionID: "builder-session", ChatAddress: "builder-address"}, t0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		obs  HandoffAuthority
	}{
		{"copied literals from unbound caller", HandoffAuthority{}},
		{"live builder spoofed coordinator member metadata", HandoffAuthority{CallerLaneKey: "builder-lane", TargetLaneKey: "builder-lane"}},
		{"target not observable", HandoffAuthority{CallerLaneKey: "coordinator-lane"}},
		{"different live target", HandoffAuthority{CallerLaneKey: "coordinator-lane", TargetLaneKey: "reviewer-lane"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := st.Update(id, func(s *Squadron) error {
				return s.HandOffBound("builder", tc.obs, t0)
			}); err == nil {
				t.Fatal("bound handoff accepted the wrong authority")
			}
		})
	}
	if err := st.Update(id, func(s *Squadron) error { return s.HandOff("builder", t0) }); err == nil {
		t.Fatal("legacy handoff API accepted a bound squadron")
	}
	got, err := st.Load(id)
	if err != nil || got.CurrentCoordinator() != "coordinator" || got.CoordinatorBinding.LaneKey != "coordinator-lane" || len(got.Handoffs) != 0 {
		t.Fatalf("a refusal changed authority or history: %+v, %v", got, err)
	}
}

func TestBoundHandoffConcurrentWritersCommitOneBindingAndHistory(t *testing.T) {
	st, id := boundHandoffFixture(t)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, target := range []string{"builder", "reviewer"} {
		go func() {
			<-start
			results <- OpenAt(st.Dir()).Update(id, func(s *Squadron) error {
				return s.HandOffBound(target, HandoffAuthority{CallerLaneKey: "coordinator-lane", TargetLaneKey: target + "-lane"}, time.Now())
			})
		}()
	}
	close(start)
	var succeeded int
	for range 2 {
		if err := <-results; err == nil {
			succeeded++
		}
	}
	got, err := st.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if succeeded != 1 || len(got.Handoffs) != 1 || got.CoordinatorBinding.MemberID != got.CurrentCoordinator() ||
		got.CoordinatorBinding.LaneKey != got.TrustedMemberLanes[got.CurrentCoordinator()] {
		t.Fatalf("concurrent handoff did not commit one matching binding/history, successes=%d board=%+v", succeeded, got)
	}
}

func TestVerifiedMemberBindingDoesNotAdoptExistingLabels(t *testing.T) {
	st, id := boundHandoffFixture(t)
	if err := st.Update(id, func(s *Squadron) error {
		_, err := s.Join(JoinInput{ID: "old-label"}, t0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, idToSpoof := range []string{"old-label", "coordinator"} {
		if err := st.Update(id, func(s *Squadron) error {
			_, err := s.JoinWithVerifiedLane(JoinInput{ID: idToSpoof}, "new-lane", t0)
			return err
		}); err == nil {
			t.Errorf("authenticated enrollment silently appropriated an existing label %q", idToSpoof)
		}
	}
	if err := st.Update(id, func(s *Squadron) error {
		_, err := s.JoinWithVerifiedLane(JoinInput{ID: "new-member"}, "new-lane", t0)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	got, err := st.Load(id)
	if err != nil || got.TrustedMemberLanes["new-member"] != "new-lane" || got.TrustedMemberLanes["old-label"] != "" {
		t.Fatalf("verified join did not bind the new label exclusively: %+v, %v", got, err)
	}
}

func TestBoundHandoffOlderWriterRefusesRecord(t *testing.T) {
	st, id := boundHandoffFixture(t)
	if got, err := st.Load(id); err != nil || got.SchemaVersion != CurrentSchemaVersion {
		t.Errorf("bound record needs schema %d: %+v, %v", CurrentSchemaVersion, got, err)
	}
	for _, old := range []int{4, 5, 6} {
		if err := legacyRewrite(t, filepath.Join(st.Dir(), id+".json"), old); !errors.Is(err, ErrNewerSchema) {
			t.Errorf("schema-%d rewrite of bound board = %v, want newer-schema refusal", old, err)
		}
	}
}

func TestBindCoordinatorSetsAuthorityWithoutInventingHandoff(t *testing.T) {
	s := New("Legacy board", "fixture", t0)
	for _, id := range []string{"coordinator", "successor"} {
		if _, err := s.Join(JoinInput{ID: id}, t0); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.BindCoordinator("coordinator", "initial-lane", t0); err != nil {
		t.Fatal(err)
	}
	if s.CoordinatorBinding == nil || *s.CoordinatorBinding != (CoordinatorBinding{MemberID: "coordinator", LaneKey: "initial-lane"}) ||
		s.TrustedMemberLanes["coordinator"] != "initial-lane" || len(s.Handoffs) != 0 {
		t.Fatalf("binding same member changed the wrong state: %+v", s)
	}
	if err := s.BindCoordinator("successor", "initial-lane", t0); err == nil {
		t.Fatal("bound an owner recovery target to another member's lane")
	}
	if err := s.BindCoordinator("successor", "successor-lane", t0); err != nil {
		t.Fatal(err)
	}
	if s.Coordinator != "coordinator" || s.CurrentCoordinator() != "successor" ||
		s.CoordinatorBinding.MemberID != "successor" || s.CoordinatorBinding.LaneKey != "successor-lane" || len(s.Handoffs) != 1 {
		t.Fatalf("changing owner-bound member must advance binding and history together: %+v", s)
	}
}

func TestBoundHandoffRefusesRecordedInProcessMember(t *testing.T) {
	for _, inProcess := range []string{"coordinator", "builder"} {
		t.Run(inProcess, func(t *testing.T) {
			st, id := boundHandoffFixture(t)
			if err := st.Update(id, func(s *Squadron) error {
				_, err := s.Join(JoinInput{ID: inProcess, InProcess: true}, t0)
				return err
			}); err != nil {
				t.Fatal(err)
			}
			err := st.Update(id, func(s *Squadron) error {
				return s.HandOffBound("builder", HandoffAuthority{CallerLaneKey: "coordinator-lane", TargetLaneKey: "builder-lane"}, t0)
			})
			if err == nil {
				t.Fatal("accepted a member recorded as sharing another lane's process")
			}
		})
	}
}
