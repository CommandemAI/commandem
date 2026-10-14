package operation

import "testing"

func TestDeriveStageStatusPendingWhenAllPlanned(t *testing.T) {
	g := Stage{Lanes: []Lane{{State: LanePlanned}, {State: LanePlanned}}}
	if got := DeriveStageStatus(&g); got != StagePending {
		t.Fatalf("DeriveStageStatus() = %s, want pending", got)
	}
}

func TestDeriveStageStatusSkippedWhenEveryLaneSkipped(t *testing.T) {
	g := Stage{Lanes: []Lane{{State: LaneSkipped}, {State: LaneSkipped}}}
	if got := DeriveStageStatus(&g); got != StageSkipped {
		t.Fatalf("DeriveStageStatus() = %s, want skipped", got)
	}
}

func TestDeriveStageStatusRunningWhenALaneIsDispatched(t *testing.T) {
	g := Stage{Lanes: []Lane{{State: LaneDispatched}, {State: LanePlanned}}}
	if got := DeriveStageStatus(&g); got != StageRunning {
		t.Fatalf("DeriveStageStatus() = %s, want running", got)
	}
}

func TestDeriveStageStatusDoneWhenEveryLaneIntegratedOrSkipped(t *testing.T) {
	g := Stage{Lanes: []Lane{{State: LaneIntegrated}, {State: LaneSkipped}}}
	if got := DeriveStageStatus(&g); got != StageDone {
		t.Fatalf("DeriveStageStatus() = %s, want done", got)
	}
}

func TestDeriveStageStatusFollowsIntegrationStatusWhenPresent(t *testing.T) {
	for _, tc := range []struct {
		integrationStatus string
		want              StageStatus
	}{
		{"passed", StageDone},
		{"partial", StageDegraded},
		{"failed", StageDegraded},
		{"conflict", StageDegraded},
		{"running", StageIntegrating},
	} {
		g := Stage{
			Lanes:       []Lane{{State: LaneDispatched}},
			Integration: &Integration{Status: tc.integrationStatus},
		}
		if got := DeriveStageStatus(&g); got != tc.want {
			t.Fatalf("DeriveStageStatus() with Integration.Status=%q = %s, want %s", tc.integrationStatus, got, tc.want)
		}
	}
}

func TestStageDisplayStatusesResolvesReadyOnlyWhenUnblocked(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{State: LanePlanned}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
		{Index: 2, Lanes: []Lane{{State: LanePlanned}}},
	}
	got := StageDisplayStatuses(c)
	if got[0] != StageReady {
		t.Fatalf("stage 0 = %s, want ready (nothing blocks the first stage)", got[0])
	}
	if got[1] != StagePending || got[2] != StagePending {
		t.Fatalf("stages 1/2 = %s/%s, want pending (blocked behind an unfinished stage 0)", got[1], got[2])
	}

	// Once stage 0 is done, stage 1 (and only stage 1) becomes ready.
	c.Stages[0].Lanes[0].State = LaneIntegrated
	got = StageDisplayStatuses(c)
	if got[0] != StageDone {
		t.Fatalf("stage 0 = %s, want done", got[0])
	}
	if got[1] != StageReady {
		t.Fatalf("stage 1 = %s, want ready once stage 0 is done", got[1])
	}
	if got[2] != StagePending {
		t.Fatalf("stage 2 = %s, want still pending behind stage 1", got[2])
	}
}

func TestReadyStagesMatchesStageDisplayStatuses(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
	}
	ready := ReadyStages(c)
	if len(ready) != 1 || ready[0] != 1 {
		t.Fatalf("ReadyStages() = %v, want [1]", ready)
	}
}

func TestDeriveDraftNeverAutoTransitions(t *testing.T) {
	c := New("draft", "2026-W42", t0)
	c.Stages = []Stage{{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}}}
	if got := Derive(c, t0); got != StatusDraft {
		t.Fatalf("Derive() of a draft with a fully-integrated stage = %s, want draft (never auto-authorized)", got)
	}
}

func TestDeriveFinishedWhenEveryStageDoneOrSkipped(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}},
		{Index: 1, Lanes: []Lane{{State: LaneSkipped}}},
	}
	if got := Derive(c, t0); got != StatusFinished {
		t.Fatalf("Derive() = %s, want finished", got)
	}
}

func TestDeriveRunningWhileAStageIsInFlight(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{State: LaneDispatched}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
	}
	if got := Derive(c, t0); got != StatusRunning {
		t.Fatalf("Derive() = %s, want running", got)
	}
}

func TestDeriveDegradedWhenAStageFailedAndNothingLaterIsRunning(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{State: LaneDispatched}}, Integration: &Integration{Status: "failed"}},
	}
	if got := Derive(c, t0); got != StatusDegraded {
		t.Fatalf("Derive() = %s, want degraded", got)
	}
}

func TestDeriveStopRequestedBecomesStoppingThenStopped(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{{Index: 0, Lanes: []Lane{{State: LaneDispatched}}}}
	stopAt := t0
	c.StopRequested = &stopAt
	if got := Derive(c, t0); got != StatusStopping {
		t.Fatalf("Derive() with an in-flight stage and StopRequested = %s, want stopping", got)
	}
	c.Stages[0].Lanes[0].State = LaneIntegrated
	if got := Derive(c, t0); got != StatusStopped {
		t.Fatalf("Derive() once the active stage finishes = %s, want stopped", got)
	}
}

func TestDeriveKillRequestedBecomesStoppingThenStopped(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{{Index: 0, Lanes: []Lane{{State: LaneDispatched}}}}
	killAt := t0
	c.KillRequested = &killAt
	if got := Derive(c, t0); got != StatusStopping {
		t.Fatalf("Derive() with an in-flight stage and KillRequested = %s, want stopping", got)
	}
	c.Stages[0].Lanes[0].State = LaneIntegrated
	if got := Derive(c, t0); got != StatusStopped {
		t.Fatalf("Derive() once the active stage finishes = %s, want stopped", got)
	}
}

func TestDerivePausedOnceNothingIsActive(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	// Two stages: 0 is in flight, 1 is still pending behind it -- the
	// realistic "graceful pause" case (stage 0 finishes, pause holds stage
	// 1 back from ever dispatching).
	c.Stages = []Stage{
		{Index: 0, Lanes: []Lane{{State: LaneDispatched}}},
		{Index: 1, Lanes: []Lane{{State: LanePlanned}}},
	}
	pausedAt := t0
	c.PausedAt = &pausedAt
	if got := Derive(c, t0); got != StatusRunning {
		t.Fatalf("Derive() with an in-flight stage and PausedAt set = %s, want running (graceful: finish the active stage)", got)
	}
	c.Stages[0].Lanes[0].State = LaneIntegrated
	if got := Derive(c, t0); got != StatusPaused {
		t.Fatalf("Derive() once the active stage finishes = %s, want paused (stage 1 is held, not dispatched)", got)
	}
}

func TestDeriveFinishedOverridesStalePause(t *testing.T) {
	c := New("n", "2026-W42", t0)
	c.Status = StatusScheduled
	c.Stages = []Stage{{Index: 0, Lanes: []Lane{{State: LaneIntegrated}}}}
	pausedAt := t0
	c.PausedAt = &pausedAt
	if got := Derive(c, t0); got != StatusFinished {
		t.Fatalf("Derive() of a fully-done plan with a stale PausedAt = %s, want finished (nothing left to resume into)", got)
	}
}
