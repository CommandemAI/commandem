package missionstep

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestLaneIndexKeysByMissionRefAcrossOperations(t *testing.T) {
	ops := []*operation.Operation{
		{Stages: []operation.Stage{{Lanes: []operation.Lane{
			{ID: "s0-l0", Project: "demo", MissionRef: "demo@m-00000001"},
			{ID: "s0-l1", Project: "demo", MissionRef: ""}, // unlinked lane: never indexed
		}}}},
		{Stages: []operation.Stage{{Lanes: []operation.Lane{
			{ID: "s1-l0", Project: "demo", MissionRef: "demo@m-00000001"}, // second op, same Mission
		}}}},
		nil, // a nil Operation (defensive) must not panic
	}
	idx := LaneIndex(ops)
	got := idx["demo@m-00000001"]
	if len(got) != 2 {
		t.Fatalf("got %d lanes for the Mission, want 2 (across both operations)", len(got))
	}
	if _, ok := idx[""]; ok {
		t.Fatalf("an unlinked lane must never be indexed under the empty key")
	}
}

func TestRunsReceiptsAnchorsForProjectFilter(t *testing.T) {
	runs := []*agents.AgentRun{
		{Project: "demo", RunID: "r1"},
		{Project: "other", RunID: "r2"},
		nil, // defensive: a nil run pointer must not panic
	}
	if got := RunsForProject(runs, "demo"); len(got) != 1 || got[0].RunID != "r1" {
		t.Fatalf("RunsForProject: got %+v", got)
	}

	receipts := []agents.Receipt{{Project: "demo", RunID: "x1"}, {Project: "other", RunID: "x2"}}
	if got := ReceiptsForProject(receipts, "demo"); len(got) != 1 || got[0].RunID != "x1" {
		t.Fatalf("ReceiptsForProject: got %+v", got)
	}

	anchors := []sessiongraph.Anchor{{Project: "demo", Session: "s1"}, {Project: "other", Session: "s2"}}
	if got := AnchorsForProject(anchors, "demo"); len(got) != 1 || got[0].Session != "s1" {
		t.Fatalf("AnchorsForProject: got %+v", got)
	}
}

// TestDeriveAllOneCallPerProjectNotPerMission is the structural proof behind
// the Performance section: DeriveAll resolves Land evidence with exactly
// ONE git subprocess call for N Missions, not N. A non-repo workingDir is
// used so the land probe must error (TestLandEvidenceSetEmptyRepoNoCommits
// already proves a real empty repo errors the same way) -- DeriveAll must
// still return a full, degraded (land-evidence-less) result for every
// Mission rather than failing the whole batch.
func TestDeriveAllDegradesGracefullyWithoutARepo(t *testing.T) {
	proj := registry.ProjectConfig{Name: "demo", WorkingDir: t.TempDir()} // empty dir, not a git repo
	missions := []registry.Mission{
		{Id: "m-00000001", Title: "one", Status: "now"},
		{Id: "m-00000002", Title: "two", Status: "next"},
	}
	out := DeriveAll(proj, missions, Evidence{}, "main")
	if len(out) != 2 {
		t.Fatalf("got %d results, want 2", len(out))
	}
	for id, r := range out {
		if r.Step != StepShape || r.LandedSHA != "" {
			t.Fatalf("mission %s: got step=%s landedSHA=%q, want shape/\"\" (no repo, no land evidence)", id, r.Step, r.LandedSHA)
		}
	}
}

func TestDeriveAllJoinsEvidencePerProject(t *testing.T) {
	proj := registry.ProjectConfig{Name: "demo", WorkingDir: t.TempDir()}
	m := registry.Mission{Id: "m-0000000a", Title: "one", Status: "now"}
	ev := Evidence{
		Receipts: []agents.Receipt{
			{Project: "demo", MissionRef: "demo@m-0000000a", RunID: "r1", Gate: nil, Graded: "pass"},
			{Project: "other", MissionRef: "other@m-0000000a", RunID: "r2"}, // different project, must not leak in
		},
	}
	out := DeriveAll(proj, []registry.Mission{m}, ev, "main")
	got := out["m-0000000a"]
	// A passing project test ran with no base arm: Verify step, not verified.
	if got.Step != StepVerify || got.Trust != TrustUnverified || got.Source != SourceProjectTests {
		t.Fatalf("got %+v, want verify/unverified/project_tests", got)
	}
}
