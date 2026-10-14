package campaign

import "testing"

func TestDeriveGroupStatusPendingWhenAllPlanned(t *testing.T) {
	g := Group{Lanes: []Lane{{State: LanePlanned}, {State: LanePlanned}}}
	if got := DeriveGroupStatus(&g); got != GroupPending {
		t.Fatalf("DeriveGroupStatus() = %s, want pending", got)
	}
}

func TestDeriveGroupStatusSkippedWhenEveryLaneSkipped(t *testing.T) {
	g := Group{Lanes: []Lane{{State: LaneSkipped}, {State: LaneSkipped}}}
	if got := DeriveGroupStatus(&g); got != GroupSkipped {
		t.Fatalf("DeriveGroupStatus() = %s, want skipped", got)
	}
}

func TestDeriveGroupStatusRunningWhenALaneIsDispatched(t *testing.T) {
	g := Group{Lanes: []Lane{{State: LaneDispatched}, {State: LanePlanned}}}
	if got := DeriveGroupStatus(&g); got != GroupRunning {
		t.Fatalf("DeriveGroupStatus() = %s, want running", got)
	}
}

func TestDeriveGroupStatusDoneWhenEveryLaneIntegratedOrSkipped(t *testing.T) {
	g := Group{Lanes: []Lane{{State: LaneIntegrated}, {State: LaneSkipped}}}
	if got := DeriveGroupStatus(&g); got != GroupDone {
		t.Fatalf("DeriveGroupStatus() = %s, want done", got)
	}
}

func TestDeriveGroupStatusFollowsIntegrationStatusWhenPresent(t *testing.T) {
	for _, tc := range []struct {
		integrationStatus string
		want              GroupStatus
	}{
		{"passed", GroupDone},
		{"partial", GroupDegraded},
		{"failed", GroupDegraded},
		{"conflict", GroupDegraded},
		{"running", GroupIntegrating},
	} {
		g := Group{
			Lanes:       []Lane{{State: LaneDispatched}},
			Integration: &Integration{Status: tc.integrationStatus},
		}
		if got := DeriveGroupStatus(&g); got != tc.want {
			t.Fatalf("DeriveGroupStatus() with Integration.Status=%q = %s, want %s", tc.integrationStatus, got, tc.want)
		}
	}
}

func TestGroupDisplayStatusesResolvesReadyOnlyWhenUnblocked(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{State: LanePlanned}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
		{Index: 2, Lanes: []Lane{{State: LanePlanned}}},
	}
	got := GroupDisplayStatuses(c)
	if got[0] != GroupReady {
		t.Fatalf("group 0 = %s, want ready (nothing blocks the first group)", got[0])
	}
	if got[1] != GroupPending || got[2] != GroupPending {
		t.Fatalf("groups 1/2 = %s/%s, want pending (blocked behind an unfinished group 0)", got[1], got[2])
	}

	// Once group 0 is done, group 1 (and only group 1) becomes ready.
	c.Groups[0].Lanes[0].State = LaneIntegrated
	got = GroupDisplayStatuses(c)
	if got[0] != GroupDone {
		t.Fatalf("group 0 = %s, want done", got[0])
	}
	if got[1] != GroupReady {
		t.Fatalf("group 1 = %s, want ready once group 0 is done", got[1])
	}
	if got[2] != GroupPending {
		t.Fatalf("group 2 = %s, want still pending behind group 1", got[2])
	}
}

func TestReadyGroupsMatchesGroupDisplayStatuses(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
	}
	ready := ReadyGroups(c)
	if len(ready) != 1 || ready[0] != 1 {
		t.Fatalf("ReadyGroups() = %v, want [1]", ready)
	}
}

func TestDeriveDraftNeverAutoTransitions(t *testing.T) {
	c := New("draft", "2026-W42", t0)
	c.Groups = []Group{{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}}}
	if got := Derive(c, t0); got != StatusDraft {
		t.Fatalf("Derive() of a draft with a fully-integrated group = %s, want draft (never auto-authorized)", got)
	}
}

func TestDeriveFinishedWhenEveryGroupDoneOrSkipped(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}},
		{Index: 1, Lanes: []Lane{{State: LaneSkipped}}},
	}
	if got := Derive(c, t0); got != StatusFinished {
		t.Fatalf("Derive() = %s, want finished", got)
	}
}

func TestDeriveRunningWhileAGroupIsInFlight(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{State: LaneDispatched}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
	}
	if got := Derive(c, t0); got != StatusRunning {
		t.Fatalf("Derive() = %s, want running", got)
	}
}

func TestDeriveDegradedWhenAGroupFailedAndNothingLaterIsRunning(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{
		{Index: 0, Lanes: []Lane{{State: LaneDispatched}}, Integration: &Integration{Status: "failed"}},
	}
	if got := Derive(c, t0); got != StatusDegraded {
		t.Fatalf("Derive() = %s, want degraded", got)
	}
}

func TestDeriveStopRequestedBecomesStoppingThenStopped(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{{Index: 0, Lanes: []Lane{{State: LaneDispatched}}}}
	stopAt := t0
	c.StopRequested = &stopAt
	if got := Derive(c, t0); got != StatusStopping {
		t.Fatalf("Derive() with an in-flight group and StopRequested = %s, want stopping", got)
	}
	c.Groups[0].Lanes[0].State = LaneIntegrated
	if got := Derive(c, t0); got != StatusStopped {
		t.Fatalf("Derive() once the active group finishes = %s, want stopped", got)
	}
}

func TestDeriveKillRequestedBecomesStoppingThenStopped(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Groups = []Group{{Index: 0, Lanes: []Lane{{State: LaneDispatched}}}}
	killAt := t0
	c.KillRequested = &killAt
	if got := Derive(c, t0); got != StatusStopping {
		t.Fatalf("Derive() with an in-flight group and KillRequested = %s, want stopping", got)
	}
	c.Groups[0].Lanes[0].State = LaneIntegrated
	if got := Derive(c, t0); got != StatusStopped {
		t.Fatalf("Derive() once the active group finishes = %s, want stopped", got)
	}
}
