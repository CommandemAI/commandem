package roadmapsyncstate

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

// Behavioral controls retain prefix-only RED and snapshot-aware GREEN receipts.
// Uses store_test.go isolate(t); same-value replacement/ABA is outside this schedule.
func TestCleanMissionPruneRespectsCapturedDecisions(t *testing.T) {
	cases := []struct {
		name   string
		change string
	}{
		{name: "unchanged captured key is removed", change: "none"},
		{name: "new unseen same mission key survives", change: "new"},
		{name: "changed captured choice survives", change: "changed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			isolate(t)
			const project = "P"
			const otherProject = "Q"
			const prefix = "m-1:"
			const capturedKey = "m-1:task_state:captured"
			const newKey = "m-1:task_state:new"
			const otherKey = "m-2:task_state:other"
			remember := func(p, key, side string) {
				t.Helper()
				if err := RememberConflict(p, key, side); err != nil {
					t.Fatal(err)
				}
			}
			remember(project, capturedKey, roadmap.ConflictSideApp)
			remember(project, otherKey, roadmap.ConflictSideApp)
			remember(otherProject, capturedKey, roadmap.ConflictSideGitHub)
			if err := RememberKind(project, roadmap.ConflictTaskState, roadmap.ConflictSideGitHub); err != nil {
				t.Fatal(err)
			}

			// Exact source schedule: snapshot captured BEFORE the remote read;
			// the inserted/replaced decision lands DURING that read interval.
			snapshot := LoadRules(project)
			if snapshot.ByConflict[capturedKey] != roadmap.ConflictSideApp {
				t.Fatal("captured decision not delivered")
			}
			if _, ok := snapshot.ByConflict[newKey]; ok {
				t.Fatal("new key unexpectedly existed in captured snapshot")
			}
			switch tc.change {
			case "new":
				remember(project, newKey, roadmap.ConflictSideGitHub)
			case "changed":
				remember(project, capturedKey, roadmap.ConflictSideGitHub)
			}
			// LoadRules promises copies. These witnesses show the old snapshot
			// did not observe the later write and the write actually reached store.
			if snapshot.ByConflict[capturedKey] != roadmap.ConflictSideApp {
				t.Fatal("snapshot changed after later write")
			}
			if _, ok := snapshot.ByConflict[newKey]; ok {
				t.Fatal("snapshot observed the later insertion")
			}
			beforePrune := LoadRules(project)
			if tc.change == "new" && beforePrune.ByConflict[newKey] != roadmap.ConflictSideGitHub {
				t.Fatal("new decision was not persisted before pruning")
			}
			if tc.change == "changed" && beforePrune.ByConflict[capturedKey] != roadmap.ConflictSideGitHub {
				t.Fatal("replacement decision was not persisted before pruning")
			}

			// The admitted treatment supplies only the earlier detached snapshot.
			// The prefix-only baseline and its actual two failures remain in receipts.
			if err := ClearMissionOneShotRules(project, prefix, snapshot.ByConflict); err != nil {
				t.Fatal(err)
			}
			after := LoadRules(project)
			if tc.change == "changed" {
				if after.ByConflict[capturedKey] != roadmap.ConflictSideGitHub {
					t.Error("changed choice unobserved by snapshot was deleted")
				}
			} else if _, ok := after.ByConflict[capturedKey]; ok {
				t.Error("unchanged captured stale key was not pruned")
			}
			if tc.change == "new" && after.ByConflict[newKey] != roadmap.ConflictSideGitHub {
				t.Error("new key unobserved by snapshot was deleted")
			}
			if after.ByConflict[otherKey] != roadmap.ConflictSideApp {
				t.Error("other mission decision changed")
			}
			if after.ByKind[roadmap.ConflictTaskState] != roadmap.ConflictSideGitHub {
				t.Error("persistent by-kind rule changed")
			}
			if LoadRules(otherProject).ByConflict[capturedKey] != roadmap.ConflictSideGitHub {
				t.Error("other project decision changed")
			}
		})
	}
}
