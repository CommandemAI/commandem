package main

import (
	"github.com/CommandemAI/commandem/internal/registry"
	"testing"
)

func TestAuditSyncWriteBackPreservesIDsAssignedDuringFetch(t *testing.T) {
	fresh := registry.Mission{Tasks: []registry.MissionTask{{Id: "t-11111111", Title: "same"}, {Id: "t-22222222", Title: "same"}}}
	merged := registry.Mission{Tasks: []registry.MissionTask{{Title: "same", Done: true}, {Title: "same"}}}
	applyMergedMission(&fresh, merged, "fixture-time", "")
	if fresh.Tasks[0].Id != "t-11111111" || fresh.Tasks[1].Id != "t-22222222" || !fresh.Tasks[0].Done {
		t.Fatalf("fresh local IDs lost by stale sync write-back: %+v", fresh.Tasks)
	}
}
