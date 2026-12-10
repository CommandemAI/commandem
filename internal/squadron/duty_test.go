package squadron

import (
	"strings"
	"testing"
	"time"
)

// dutyBoard is a standing board: a coordinator, and members that joined at t0.
func dutyBoard(t *testing.T, ids ...string) *Squadron {
	t.Helper()
	s := New("Guard", "Proj", t0)
	s.Standing = true
	s.Coordinator = "coord"
	for _, id := range append([]string{"coord"}, ids...) {
		if _, err := s.Join(JoinInput{ID: id, Task: "work"}, t0); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestDutyVocabAndEffectiveDuty(t *testing.T) {
	for _, d := range Duties {
		if !d.Valid() {
			t.Errorf("%q should be valid", d)
		}
	}
	if Duty("asleep").Valid() || Duty("").Valid() {
		t.Error("unknown or empty duty must not be valid")
	}
	if got := (Member{}).EffectiveDuty(); got != DutyActive {
		t.Errorf("empty duty reads %q, want active", got)
	}
	if (Member{}).OffDuty() || (Member{Duty: DutyActive}).OffDuty() {
		t.Error("active members are on duty")
	}
	if !(Member{Duty: DutyStandby}).OffDuty() || !(Member{Duty: DutyParked}).OffDuty() {
		t.Error("standby and parked members are off duty")
	}
}

func TestSetDutyRules(t *testing.T) {
	s := dutyBoard(t, "builder")
	changed, err := s.SetDuty("builder", DutyStandby, "waiting for work", t0)
	m := s.Member("builder")
	if err != nil || !changed || m.Duty != DutyStandby || m.DutyReason != "waiting for work" || m.DutySince == nil || !m.DutySince.Equal(t0) {
		t.Fatalf("standby = %v, %v, %+v", changed, err, m)
	}
	if changed, err := s.SetDuty("builder", DutyStandby, "waiting for work", t0.Add(time.Hour)); err != nil || changed || !m.DutySince.Equal(t0) {
		t.Fatalf("repeat must not change or restamp: %v, %v, %v", changed, err, m.DutySince)
	}
	if _, err := s.SetDuty("builder", Duty("asleep"), "", t0); err == nil {
		t.Error("an unknown duty must be refused")
	}
	if _, err := s.SetDuty("nobody", DutyStandby, "", t0); err == nil {
		t.Error("an unknown member must be refused")
	}
	other := New("Plain", "Proj", t0)
	if _, err := other.Join(JoinInput{ID: "builder"}, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := other.SetDuty("builder", DutyStandby, "", t0); err == nil {
		t.Error("duty is only for a standing squadron")
	}
	// A claim holder cannot go off duty: standby must never hide stuck work.
	s.Queue = &TaskQueue{Enabled: true}
	s.PlannedTasks = []PlannedTask{{Ref: "1", Title: "T"}}
	if _, err := s.SetDuty("builder", DutyActive, "", t0); err != nil {
		t.Fatal(err)
	}
	if out, err := s.ClaimNext("builder", t0, ClaimConstraints{}); err != nil || out.Next == nil {
		t.Fatalf("claim = %+v, %v", out, err)
	}
	if _, err := s.SetDuty("builder", DutyParked, "", t0); err == nil || !strings.Contains(err.Error(), "claim") {
		t.Errorf("a claim holder must not go off duty: %v", err)
	}
}

func TestClaimWakesStandbyMember(t *testing.T) {
	s := dutyBoard(t, "builder")
	s.Queue = &TaskQueue{Enabled: true}
	s.PlannedTasks = []PlannedTask{{Ref: "1", Title: "T"}}
	if _, err := s.SetDuty("builder", DutyStandby, "idle", t0); err != nil {
		t.Fatal(err)
	}
	later := t0.Add(2 * time.Hour)
	out, err := s.ClaimNext("builder", later, ClaimConstraints{})
	m := s.Member("builder")
	if err != nil || out.Next == nil {
		t.Fatalf("claim = %+v, %v", out, err)
	}
	if m.EffectiveDuty() != DutyActive || m.Status != StatusRunning || !m.HeartbeatAt.Equal(later) || m.DutySince == nil || !m.DutySince.Equal(later) {
		t.Errorf("a claim must flip standby to active and wake it: %+v", m)
	}
	// Control: a refused claim wakes nothing.
	s2 := dutyBoard(t, "builder")
	s2.Queue = &TaskQueue{Enabled: false}
	s2.PlannedTasks = []PlannedTask{{Ref: "1", Title: "T"}}
	_, _ = s2.SetDuty("builder", DutyStandby, "idle", t0)
	if _, err := s2.ClaimNext("builder", later, ClaimConstraints{}); err != nil {
		t.Fatal(err)
	}
	if got := s2.Member("builder"); got.Duty != DutyStandby {
		t.Errorf("a refused claim must not wake: %+v", got)
	}
}

func TestDoneWithNoNextTaskGoesStandbyOnStandingBoard(t *testing.T) {
	for _, standing := range []bool{true, false} {
		s := dutyBoard(t, "builder")
		s.Standing = standing
		s.Queue = &TaskQueue{Enabled: true}
		s.PlannedTasks = []PlannedTask{{Ref: "1", Title: "T"}}
		if _, err := s.ClaimNext("builder", t0, ClaimConstraints{}); err != nil {
			t.Fatal(err)
		}
		if _, err := s.CompleteAndClaim("builder", ClaimToken{"1", 1}, TaskCompletion{}, t0.Add(time.Minute), ClaimConstraints{}); err != nil {
			t.Fatal(err)
		}
		got := s.Member("builder")
		if standing && (got.Duty != DutyStandby || got.DutyReason == "") {
			t.Errorf("standing board: done with no next task must set standby: %+v", got)
		}
		if !standing && got.OffDuty() {
			t.Errorf("an ordinary squadron never sets duty: %+v", got)
		}
	}
	// The coordinator never idles itself off duty.
	s := dutyBoard(t)
	s.Queue = &TaskQueue{Enabled: true}
	s.PlannedTasks = []PlannedTask{{Ref: "1", Title: "T"}}
	_, _ = s.ClaimNext("coord", t0, ClaimConstraints{})
	_, _ = s.CompleteAndClaim("coord", ClaimToken{"1", 1}, TaskCompletion{}, t0, ClaimConstraints{})
	if s.Member("coord").OffDuty() {
		t.Error("the coordinator must stay on duty")
	}
}

// A standby member generates no stale and no never-beat line (token rule:
// nothing pings it); an active member in the same state does (control).
func TestStandbyMemberNeverReportedAsStaleOrNeverBeat(t *testing.T) {
	for _, duty := range []Duty{DutyActive, DutyStandby, DutyParked} {
		s := dutyBoard(t, "silent", "quiet")
		// quiet beat once long ago, silent never did.
		beat := t0.Add(time.Minute)
		s.Member("quiet").FirstBeatAt, s.Member("quiet").HeartbeatAt = &beat, beat
		for _, id := range []string{"silent", "quiet"} {
			s.Member(id).Duty = duty
		}
		now := t0.Add(6 * time.Hour)
		v := Derive(s, now, Deps{})
		var kinds []string
		for _, it := range PendingReports(s, v, now) {
			kinds = append(kinds, it.Kind+":"+it.Member)
		}
		got := strings.Join(kinds, ",")
		if duty == DutyActive {
			if !strings.Contains(got, "never_beat:silent") || !strings.Contains(got, "stale:quiet") {
				t.Fatalf("control: an active silent member must be reported, got %q", got)
			}
			continue
		}
		if got != "" {
			t.Errorf("%s members must produce no report line, got %q", duty, got)
		}
		for _, mv := range v.Members {
			if mv.ID != "coord" && mv.NeedsOwner {
				t.Errorf("%s member %s must not need the owner", duty, mv.ID)
			}
		}
	}
}

func TestOffDutyMembersLeaveStaleSummaryAndCoordinatorSilence(t *testing.T) {
	for _, duty := range []Duty{DutyActive, DutyStandby} {
		s := dutyBoard(t, "builder")
		s.Member("builder").Duty = duty
		s.Member("coord").Duty = duty
		now := t0.Add(6 * time.Hour)
		v := Derive(s, now, Deps{})
		if duty == DutyActive {
			if v.Summary.Stale != 2 || v.CoordinatorSilent == "" || v.Summary.Standby != 0 {
				t.Fatalf("control: active stale members count: %+v %q", v.Summary, v.CoordinatorSilent)
			}
			continue
		}
		if v.Summary.Stale != 0 || v.CoordinatorSilent != "" || v.Summary.Standby != 2 || v.Summary.Parked != 0 {
			t.Errorf("standby members must leave stale counts: %+v %q", v.Summary, v.CoordinatorSilent)
		}
	}
}

func TestParkedMemberDeadPidIsExpectedNotStopped(t *testing.T) {
	dead := Deps{PIDAlive: func(int, string) bool { return false }}
	for _, tc := range []struct {
		duty Duty
		want Status
	}{{DutyActive, StatusStopped}, {DutyStandby, StatusStopped}, {DutyParked, StatusRunning}} {
		s := dutyBoard(t, "builder")
		s.Member("builder").PID = 4242
		s.Member("builder").Duty = tc.duty
		v := Derive(s, t0.Add(time.Minute), dead)
		for _, mv := range v.Members {
			if mv.ID == "builder" && (mv.Status != tc.want || mv.Staleness != StalenessDead) {
				t.Errorf("%s: status %s staleness %s, want %s and dead", tc.duty, mv.Status, mv.Staleness, tc.want)
			}
		}
	}
}
