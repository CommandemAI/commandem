package squadron

import (
	"fmt"
	"strings"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
)

type StaffSeat string

const (
	StaffAuditor       StaffSeat = "auditor"
	StaffDiagnostician StaffSeat = "diagnostician"
	StaffFleetWatch    StaffSeat = "fleet-watch"
	StaffReleaseWatch  StaffSeat = "release-watch"
	StaffResearcher    StaffSeat = "researcher"
)

// Valid reports whether seat names one of the five standing staff roles.
func (seat StaffSeat) Valid() bool {
	switch seat {
	case StaffAuditor, StaffDiagnostician, StaffFleetWatch, StaffReleaseWatch, StaffResearcher:
		return true
	default:
		return false
	}
}

// StaffSeatEvidence is constructed by the trusted launch integration. It
// must never be decoded from a lane-supplied seat request. SpawnPID/Start
// describe the new proxy returned by the launcher, never the owning app PID.
type StaffSeatEvidence struct {
	ObservedAdmiralKey    string
	VerifiedOwnerTerminal bool
	SpawnPID              int64
	SpawnStart            string
	Spawn                 chatlanes.Entry
}

// BindStaffSeat installs or moves a fixed seat in the same store update that
// validates its previous state. Observe the caller and launched proxy inside
// the callback under the record lock. expectedKey is empty for a new seat.
func (st *Store) BindStaffSeat(id string, seat StaffSeat, expectedKey string, observe func() (StaffSeatEvidence, error), matchesProcess func(int, string) bool) error {
	return st.Update(id, func(s *Squadron) error {
		evidence, err := observe()
		if err != nil {
			return err
		}
		return s.bindStaffSeat(seat, expectedKey, evidence, matchesProcess)
	})
}

func (s *Squadron) bindStaffSeat(seat StaffSeat, expectedKey string, evidence StaffSeatEvidence, matchesProcess func(int, string) bool) error {
	admiralKey := s.Project + "\x01admiral"
	binding := s.CoordinatorBinding
	if !s.Standing || s.Closed() || s.Project == "" || !seat.Valid() ||
		s.OriginChatTab != admiralKey || binding == nil || binding.MemberID != "admiral" ||
		s.CurrentCoordinator() != "admiral" || binding.LaneKey != laneid.NormalizeKey(admiralKey) ||
		s.TrustedMemberLanes["admiral"] != binding.LaneKey {
		return fmt.Errorf("staff seat requires an open standing board with a bound Admiral")
	}
	// An observed lane takes precedence over terminal authority. A different
	// lane cannot assign itself by presenting terminal or member labels.
	if evidence.ObservedAdmiralKey != admiralKey &&
		(evidence.ObservedAdmiralKey != "" || !evidence.VerifiedOwnerTerminal) {
		return fmt.Errorf("staff seat requires the Admiral or the verified owner terminal")
	}
	row := evidence.Spawn
	if evidence.SpawnPID <= 0 || int64(int(evidence.SpawnPID)) != evidence.SpawnPID || strings.TrimSpace(evidence.SpawnStart) == "" ||
		row.PID == nil || *row.PID != evidence.SpawnPID ||
		row.Lstart == nil || strings.Join(strings.Fields(*row.Lstart), " ") != strings.Join(strings.Fields(evidence.SpawnStart), " ") ||
		row.Project == nil || *row.Project != s.Project ||
		row.PreferenceKey == nil || strings.TrimSpace(*row.PreferenceKey) == "" ||
		laneid.NormalizeKey(*row.PreferenceKey) == binding.LaneKey || matchesProcess == nil || !matchesProcess(int(evidence.SpawnPID), evidence.SpawnStart) {
		return fmt.Errorf("staff seat requires the verified spawned chat proxy")
	}
	key := *row.PreferenceKey
	if current := s.StaffSeatLanes[seat]; current != expectedKey {
		return fmt.Errorf("staff seat changed since launch")
	}
	for other, bound := range s.StaffSeatLanes {
		if other != seat && bound == key {
			return fmt.Errorf("staff lane is already bound to another seat")
		}
	}
	if s.StaffSeatLanes == nil {
		s.StaffSeatLanes = make(map[StaffSeat]string)
	}
	s.StaffSeatLanes[seat] = key
	return nil
}
