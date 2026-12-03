package main

import (
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestSwarmProjectBoardsWriteMissionRef(t *testing.T) {
	swarmTestHome(t)
	const project = "MissionFlag Fixture"
	const ref = project + "@m-1234abcd"
	spec := newSwarmSpec(swarm.OriginOrchestrate, "fixture", "", "fixture")
	spec.missionRefs = map[string]string{project: ref}
	launch, err := beginSwarm(spec, []swarm.Worker{
		{Project: project, Task: "first"},
		{Project: project, Task: "second"},
		{Project: "Other Project", Task: "independent"},
	}, swarm.Caps{Fanout: 3}, "")
	if err != nil {
		t.Fatal(err)
	}
	for project, want := range map[string]string{project: ref, "Other Project": ""} {
		board, err := squadron.Open().Load(launch.teams[project])
		if err != nil {
			t.Fatal(err)
		}
		if board.MissionRef != want {
			t.Errorf("%s board mission_ref = %q, want %q", project, board.MissionRef, want)
		}
	}
}

func TestSwarmAssignmentMissionRefsRequireUnanimityAndProject(t *testing.T) {
	const project = "MissionFlag Fixture"
	const valid = project + "@m-1234abcd"
	cfg := registry.ProjectConfig{Name: project, WorkingDir: missionFlagFixtureDir(t)}
	other := registry.ProjectConfig{Name: "Other Project", WorkingDir: cfg.WorkingDir}
	tests := []struct {
		name          string
		first, second string
		want          string
	}{
		{"canonical", valid, valid, valid},
		{"missing first", "", valid, ""},
		{"missing second", valid, "", ""},
		{"disagree", valid, project + "@m-ffffffff", ""},
		{"foreign", "Other Project@m-1234abcd", "Other Project@m-1234abcd", ""},
		{"dangling", project + "@m-ffffffff", project + "@m-ffffffff", ""},
		{"legacy", project + "#1", project + "#1", ""},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got := swarmAssignmentMissionRefs([]projectAssignment{
				{proj: cfg}, {proj: other}, {proj: cfg}, {proj: cfg},
			}, map[int]acrossRunOpts{
				1: {missionRef: test.first}, 2: {missionRef: valid},
				3: {missionRef: test.second}, 4: {missionRef: test.first},
			})
			if got[project] != test.want || got[other.Name] != "" {
				t.Fatalf("refs = %v, want %q for %s only", got, test.want, project)
			}
		})
	}
}
