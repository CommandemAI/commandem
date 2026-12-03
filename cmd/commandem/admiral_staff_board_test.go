package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestAdmiralStaffCreatorAuthority(t *testing.T) {
	project, raw, normalized := "Fixture", "Fixture\x01admiral", "Fixture|admiral"
	binding := announce.NameBinding{Name: admiralRegisteredName, Project: project, PreferenceKey: raw}
	valid := chatlanes.Entry{Project: &project, PreferenceKey: &raw}
	otherProject := "Other"
	for _, tc := range []struct {
		name              string
		binding           announce.NameBinding
		caller            *chatlanes.Entry
		terminal, allowed bool
	}{
		{"verified_admiral", binding, &valid, false, true},
		{"owner_terminal", binding, nil, true, true},
		{"unattended_without_lane", binding, nil, false, false},
		{"other_lane_with_terminal_hint", binding, &chatlanes.Entry{Project: &project, PreferenceKey: &normalized}, true, false},
		{"wrong_project", binding, &chatlanes.Entry{Project: &otherProject, PreferenceKey: &raw}, true, false},
		{"unidentified_lane", binding, &chatlanes.Entry{}, true, false},
		{"name_spoof", announce.NameBinding{Name: "admiral-copy", Project: project, PreferenceKey: raw}, &valid, true, false},
		{"legacy_tab", announce.NameBinding{Name: admiralRegisteredName, Project: project, PreferenceKey: "Fixture\x01tab:1"}, nil, true, false},
		{"registered_alias", announce.NameBinding{Name: admiralRegisteredName, AliasFor: "other", Project: project, PreferenceKey: raw}, nil, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := admitAdmiralStaffCreator(tc.binding, tc.caller, tc.terminal)
			if (err == nil) != tc.allowed {
				t.Fatalf("admitted = %t, want %t, error = %v", err == nil, tc.allowed, err)
			}
		})
	}
}

func TestAdmiralStaffBoardHasOnlyItsBoundCoordinator(t *testing.T) {
	project, key := "Fixture", "Fixture\x01admiral"
	binding := announce.NameBinding{Name: admiralRegisteredName, Project: project, PreferenceKey: key}
	board, err := newAdmiralStaffBoard(binding, chatlanes.Entry{Project: &project, PreferenceKey: &key}, time.Unix(100, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !board.Standing || board.Title != admiralStaffBoardTitle || board.Project != project || len(board.Members) != 1 ||
		board.CurrentCoordinator() != admiralRegisteredName || board.CoordinatorBinding == nil ||
		board.CoordinatorBinding.MemberID != admiralRegisteredName ||
		board.CoordinatorBinding.LaneKey != laneid.NormalizeKey(key) ||
		board.TrustedMemberLanes[admiralRegisteredName] != laneid.NormalizeKey(key) {
		t.Fatalf("unexpected staff board: %+v", board)
	}
	st := squadron.OpenAt(t.TempDir())
	first, err := storeAdmiralStaffBoard(st, board)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := newAdmiralStaffBoard(binding, chatlanes.Entry{Project: &project, PreferenceKey: &key}, time.Unix(200, 0))
	if err != nil {
		t.Fatal(err)
	}
	retry, err := storeAdmiralStaffBoard(st, candidate)
	if err != nil || retry.ID != first.ID {
		t.Fatalf("retry created a different board: %+v, %v", retry, err)
	}
}
