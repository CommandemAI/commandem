package squadron

import (
	"fmt"
	"strings"
	"time"
)

// Duty is a member's standing-board duty state (vocab squadron_member_duties).
//
// Token rule: a standby or parked member spends zero model tokens. Nothing
// polls it and nothing wakes it. Its status comes from beats and the
// token-free activity readout only, and it is woken only when it claims a task.
type Duty string

const (
	DutyActive  Duty = "active"
	DutyStandby Duty = "standby"
	DutyParked  Duty = "parked"
)

// Duties lists every duty state, in vocab order.
var Duties = []Duty{DutyActive, DutyStandby, DutyParked}

// Valid reports whether d is a known duty state.
func (d Duty) Valid() bool {
	for _, k := range Duties {
		if d == k {
			return true
		}
	}
	return false
}

// EffectiveDuty reads an empty duty as active.
func (m Member) EffectiveDuty() Duty {
	if m.Duty == "" {
		return DutyActive
	}
	return m.Duty
}

// OffDuty reports a standby or parked member. Off-duty members are skipped by
// every staleness report and Lookout check, though their staleness is still
// computed honestly.
func (m Member) OffDuty() bool {
	return m.Duty == DutyStandby || m.Duty == DutyParked
}

// SetDuty changes a member's duty on a standing squadron and reports whether
// anything changed. Going off duty is refused while the member holds a claim,
// so standby can never hide stuck work. Call it inside Store.Update.
func (s *Squadron) SetDuty(memberID string, d Duty, reason string, now time.Time) (bool, error) {
	if s.Closed() {
		return false, ErrClosed
	}
	if !s.Standing {
		return false, fmt.Errorf("duty applies only to a standing squadron; %s is not one", s.ID)
	}
	if !d.Valid() {
		return false, fmt.Errorf("unknown duty %q (active, standby or parked)", d)
	}
	m := s.Member(memberID)
	if m == nil || !m.Live() {
		return false, fmt.Errorf("%w: %q is not an active member", ErrNoMember, memberID)
	}
	if d != DutyActive {
		for _, t := range s.PlannedTasks {
			if t.State == TaskClaimed && t.ClaimedBy == memberID {
				return false, fmt.Errorf("%s holds a claim on task %s; finish or release it before going %s", memberID, t.Ref, d)
			}
		}
	}
	reason = truncate(strings.TrimSpace(reason), MaxReasonBytes)
	if d == DutyActive {
		reason = ""
	}
	if m.EffectiveDuty() == d && m.DutyReason == reason {
		return false, nil
	}
	if m.EffectiveDuty() != d || m.DutySince == nil {
		at := now.UTC()
		m.DutySince = &at
	}
	m.Duty, m.DutyReason = d, reason
	return true, nil
}

// wake puts an off-duty member back on duty. A claim is the only wake.
func (m *Member) wake(now time.Time) {
	if !m.OffDuty() {
		return
	}
	at := now.UTC()
	m.Duty, m.DutySince, m.DutyReason = DutyActive, &at, ""
}
