package squadron

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// HandoffAuthority is the locally observed caller and target lane identity.
// A caller must obtain it from verified process and ledger facts.
type HandoffAuthority struct {
	CallerLaneKey string
	TargetLaneKey string
}

// HandOffBound transfers authority from the verified coordinator's chat lane
// to a verified live member's lane. Call inside Store.Update with observations
// made for the currently locked record. Membership's session and address are
// informational and do not authorize this write.
func (s *Squadron) HandOffBound(to string, evidence HandoffAuthority, now time.Time) error {
	to = strings.TrimSpace(to)
	binding := s.CoordinatorBinding
	if binding == nil || binding.MemberID == "" || binding.MemberID != s.CurrentCoordinator() ||
		binding.LaneKey == "" || evidence.CallerLaneKey != binding.LaneKey ||
		s.TrustedMemberLanes[binding.MemberID] != binding.LaneKey || !s.laneAvailableTo(binding.MemberID, binding.LaneKey) {
		return fmt.Errorf("bound handoff requires the authenticated current coordinator")
	}
	current := s.Member(binding.MemberID)
	if current == nil || !current.Live() || current.InProcess {
		return fmt.Errorf("bound handoff requires a live coordinator with its own chat lane")
	}
	targetKey := s.TrustedMemberLanes[to]
	target := s.Member(to)
	if targetKey == "" || targetKey == binding.LaneKey || targetKey != evidence.TargetLaneKey ||
		target == nil || !target.Live() || target.InProcess || !s.laneAvailableTo(to, targetKey) {
		return fmt.Errorf("bound handoff target needs its own independently verified live chat lane")
	}
	if err := s.handOff(to, now); err != nil {
		return err
	}
	s.CoordinatorBinding = &CoordinatorBinding{MemberID: to, LaneKey: targetKey}
	return nil
}

// ErrVerifiedEnrollment refuses a new authority binding while leaving the
// caller free to request ordinary, advisory membership.
var ErrVerifiedEnrollment = errors.New("verified lane enrollment refused")

// JoinWithVerifiedLane enrolls a new member with a separately authenticated
// lane key. A reported identity cannot claim an existing unbound label.
// Rejoining an already bound label is limited to that same verified lane.
// Call this only with authenticated enrollment evidence inside Store.Update.
func (s *Squadron) JoinWithVerifiedLane(in JoinInput, laneKey string, now time.Time) ([]ClaimWarning, error) {
	in.ID = strings.TrimSpace(in.ID)
	if strings.TrimSpace(laneKey) == "" || in.InProcess || in.Status == StatusDone || in.Status == StatusStopped {
		return nil, fmt.Errorf("%w: member needs its own live authenticated chat lane", ErrVerifiedEnrollment)
	}
	if member := s.Member(in.ID); member != nil && s.TrustedMemberLanes[in.ID] != laneKey {
		return nil, fmt.Errorf("%w: existing member label has no matching verified binding", ErrVerifiedEnrollment)
	}
	if !s.laneAvailableTo(in.ID, laneKey) {
		return nil, fmt.Errorf("%w: verified lane already belongs to another member", ErrVerifiedEnrollment)
	}
	warnings, err := s.Join(in, now)
	if err != nil {
		return nil, err
	}
	s.setVerifiedLane(in.ID, laneKey)
	return warnings, nil
}

// BindCoordinator installs an independently verified owner-selected binding.
// The caller verifies the owner's confirmation and target lane under the
// record lock. Existing unbound labels are eligible only through this path.
func (s *Squadron) BindCoordinator(memberID, verifiedLaneKey string, now time.Time) error {
	memberID = strings.TrimSpace(memberID)
	target := s.Member(memberID)
	if s.Closed() || strings.TrimSpace(verifiedLaneKey) == "" ||
		target == nil || !target.Live() || target.InProcess || !s.laneAvailableTo(memberID, verifiedLaneKey) {
		return fmt.Errorf("owner binding requires an open squadron and a live member with its own verified lane")
	}
	if binding := s.CoordinatorBinding; binding != nil && *binding == (CoordinatorBinding{MemberID: memberID, LaneKey: verifiedLaneKey}) &&
		s.CurrentCoordinator() == memberID && s.TrustedMemberLanes[memberID] == verifiedLaneKey {
		return fmt.Errorf("coordinator is already bound to that lane")
	}
	if memberID != s.CurrentCoordinator() {
		if err := s.handOff(memberID, now); err != nil {
			return err
		}
	}
	s.setVerifiedLane(memberID, verifiedLaneKey)
	s.CoordinatorBinding = &CoordinatorBinding{MemberID: memberID, LaneKey: verifiedLaneKey}
	return nil
}

func (s *Squadron) laneAvailableTo(memberID, key string) bool {
	for otherID, otherKey := range s.TrustedMemberLanes {
		if otherID != memberID && otherKey == key {
			return false
		}
	}
	return true
}

func (s *Squadron) setVerifiedLane(memberID, key string) {
	if s.TrustedMemberLanes == nil {
		s.TrustedMemberLanes = make(map[string]string)
	}
	s.TrustedMemberLanes[memberID] = key
	if member := s.Member(memberID); member != nil {
		member.LaneKey = key
	}
}
