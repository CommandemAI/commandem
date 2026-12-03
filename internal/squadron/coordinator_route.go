package squadron

// VerifiedCoordinatorLaneKey returns the recorded binding key only when the
// board's current coordinator and trusted membership agree. The caller must
// still resolve the current live address independently.
func (s *Squadron) VerifiedCoordinatorLaneKey() string {
	binding := s.CoordinatorBinding
	if binding == nil || binding.MemberID == "" || binding.MemberID != s.CurrentCoordinator() ||
		binding.LaneKey == "" || s.TrustedMemberLanes[binding.MemberID] != binding.LaneKey ||
		!s.laneAvailableTo(binding.MemberID, binding.LaneKey) {
		return ""
	}
	member := s.Member(binding.MemberID)
	if member == nil || !member.Live() || member.InProcess || s.Closed() {
		return ""
	}
	return binding.LaneKey
}
