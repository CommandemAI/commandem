package main

import (
	"errors"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// handOffSquadron runs while the record is locked. Legacy boards keep their
// existing handoff path until explicitly bound by the owner.
func handOffSquadron(s *squadron.Squadron, to string, now time.Time) error {
	if s.CoordinatorBinding == nil {
		return s.HandOff(to, now)
	}
	callerKey := verifiedSquadronLaneKey()
	evidence := squadron.HandoffAuthority{CallerLaneKey: callerKey}
	if callerKey != "" && callerKey == s.CoordinatorBinding.LaneKey {
		targetKey := s.TrustedMemberLanes[strings.TrimSpace(to)]
		if _, err := squadronResolveProjectLane(s.Project, targetKey); err != nil {
			return err
		}
		evidence.TargetLaneKey = targetKey
	}
	return s.HandOffBound(to, evidence, now)
}

// joinSquadronMember can bind a new label using process evidence observed
// while the record is locked. Reports still join normally when the binding
// cannot be established. Existing labels are never elevated here.
func joinSquadronMember(s *squadron.Squadron, in squadron.JoinInput, now time.Time, observe func() string) ([]squadron.ClaimWarning, error) {
	if s.CoordinatorBinding != nil && s.Member(strings.TrimSpace(in.ID)) == nil && !in.InProcess {
		if key := observe(); key != "" {
			warnings, err := s.JoinWithVerifiedLane(in, key, now)
			if !errors.Is(err, squadron.ErrVerifiedEnrollment) {
				return warnings, err
			}
		}
	}
	return s.Join(in, now)
}

func verifiedSquadronLaneKey() string {
	caller, ok := laneid.AuthenticatedCaller()
	if !ok {
		return ""
	}
	row, unique := laneid.ResolveLiveLaneKey(caller.LaneKey)
	if !unique || row.PID == nil || *row.PID != int64(caller.PID) || row.Lstart == nil ||
		strings.Join(strings.Fields(*row.Lstart), " ") != strings.Join(strings.Fields(caller.PIDStart), " ") {
		return ""
	}
	return caller.LaneKey
}
