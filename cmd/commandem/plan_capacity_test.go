package main

import "testing"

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
	row := planHumanCapacity()
	if row.State != "unknown" || row.UsedPct != nil || row.Total != nil {
		t.Fatalf("human capacity must not invent a value: %#v", row)
	}
}
