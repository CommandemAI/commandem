package main

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestStandingBuildAdmissionUsesCanonicalLedgerAndMembership(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_SQUADRON", "")
	t.Setenv("COMMANDEM_SQUADRON_MEMBER", "coordinator")
	s := squadron.New("Staff fixture", "Fixture", time.Now())
	s.Coordinator = "coordinator"
	if err := json.Unmarshal([]byte(`{"standing":true}`), s); err != nil {
		t.Fatal(err)
	}
	for id, key := range map[string]string{"coordinator": "lane-coord", "researcher": "lane-staff"} {
		if _, err := s.Join(squadron.JoinInput{ID: id}, time.Now()); err != nil {
			t.Fatal(err)
		}
		if s.TrustedMemberLanes == nil {
			s.TrustedMemberLanes = map[string]string{}
		}
		s.TrustedMemberLanes[id] = key
	}
	s.CoordinatorBinding = &squadron.CoordinatorBinding{MemberID: "coordinator", LaneKey: "lane-coord"}
	s.StaffSeatLanes = map[squadron.StaffSeat]string{squadron.StaffAuditor: "lane-staff"}
	if _, err := s.Join(squadron.JoinInput{ID: "builder"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.TrustedMemberLanes["builder"] = "lane-builder"
	if err := squadron.OpenAt(filepath.Join(root, "squadrons")).Create(s); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		lane string
		deny bool
	}{
		{"lane-staff", true},
		{"lane-coord", false},
		{"lane-builder", false},
		{"ordinary-lane", false},
		{"", false},
	} {
		t.Run(tc.lane, func(t *testing.T) {
			err := checkStandingBuildAdmission(root, func(ledger string) string {
				if ledger != filepath.Join(root, "chat_processes.json") {
					t.Fatal("admission trusted a caller-selected ledger")
				}
				return tc.lane
			})
			if denied := err != nil; denied != tc.deny {
				t.Errorf("denied=%t, want %t: %v", denied, tc.deny, err)
			}
		})
	}
}

func TestStandingBuildAdmissionRefusesUnboundCoordinatorLabel(t *testing.T) {
	root := t.TempDir()
	s := squadron.New("Staff fixture", "Fixture", time.Now())
	s.Coordinator = "coordinator"
	if err := json.Unmarshal([]byte(`{"standing":true}`), s); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(squadron.JoinInput{ID: "coordinator"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	s.TrustedMemberLanes = map[string]string{"coordinator": "lane-unbound"}
	if err := squadron.OpenAt(filepath.Join(root, "squadrons")).Create(s); err != nil {
		t.Fatal(err)
	}
	if err := checkStandingBuildAdmission(root, func(string) string { return "lane-unbound" }); err == nil {
		t.Fatal("advisory coordinator label granted build admission")
	}
}

func TestStandingBuildAdmissionRefusesAssignedSeatBeforeJoin(t *testing.T) {
	root := t.TempDir()
	board := squadron.New("Staff fixture", "Fixture", time.Now())
	board.Standing = true
	board.StaffSeatLanes = map[squadron.StaffSeat]string{squadron.StaffAuditor: "Fixture\x01staff-auditor"}
	if err := squadron.OpenAt(filepath.Join(root, "squadrons")).Create(board); err != nil {
		t.Fatal(err)
	}
	if err := checkStandingBuildAdmission(root, func(string) string { return "Fixture|staff-auditor" }); err == nil {
		t.Fatal("verified staff seat received build admission before joining")
	}
}
