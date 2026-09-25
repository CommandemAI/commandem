package main

import (
	"errors"
	"testing"

	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestPlanRunUsesComputeKeepsWaitingAndReviewSlotsFree(t *testing.T) {
	for _, phase := range []string{"running", "planning", "executing"} {
		if !planRunUsesCompute(phase) {
			t.Errorf("%q should use compute", phase)
		}
	}
	for _, phase := range []string{"queued", "awaiting-approval", "waiting_quota", "done", "failed"} {
		if planRunUsesCompute(phase) {
			t.Errorf("%q should not use compute", phase)
		}
	}
}

func TestPlanHumanCapacityIsExplicitlyUnknown(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	row := planHumanCapacity()
	if row.State != "unknown" || row.UsedPct != nil || row.Total != nil {
		t.Fatalf("human capacity must not invent a value: %#v", row)
	}
}

func TestPlanHumanCapacityUsesOnlyConfiguredWeeklyBudget(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if err := support.SavePreferences(support.Preferences{PlanHumanHoursWeek: 12}); err != nil {
		t.Fatal(err)
	}
	row := planHumanCapacity()
	if row.State != "available" || row.Detail != "12 h available this week" {
		t.Fatalf("configured human capacity = %#v", row)
	}
	if row.Used != nil || row.UsedPct != nil {
		t.Fatalf("configured availability must not invent utilization: %#v", row)
	}
}

func TestPlanRemoteCapacityUsesConfiguredSlotsAndOfflineWins(t *testing.T) {
	row := planRemoteCapacity(fleet.Node{Name: "lab", Slots: 4}, 3, nil)
	if row.State != "available" || row.Used == nil || *row.Used != 3 ||
		row.Total == nil || *row.Total != 4 || row.UsedPct == nil || *row.UsedPct != 75 {
		t.Fatalf("configured remote capacity = %#v", row)
	}
	busy := planRemoteCapacity(fleet.Node{Name: "lab", Slots: 4}, 4, nil)
	if busy.State != "busy" {
		t.Fatalf("full remote capacity state = %q", busy.State)
	}
	offline := planRemoteCapacity(fleet.Node{Name: "lab", Slots: 4}, 4, errors.New("dial failed"))
	if offline.State != "offline" || offline.Detail != "Unreachable" || offline.Source != "dial failed" {
		t.Fatalf("offline evidence must win: %#v", offline)
	}
}
