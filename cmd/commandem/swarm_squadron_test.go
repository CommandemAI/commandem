package main

import (
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestSwarmLaunchAutomaticallyTracksSquadrons(t *testing.T) {
	swarmTestHome(t)
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "codex@synthetic-coordinator")
	spec := newSwarmSpec(swarm.OriginConduct, "Synthetic release", "", "Inspect fixtures")
	roster := append(templateLaunchRoster(), swarm.Worker{Project: "synthetic-alpha", Task: "Check second assignment"})
	launch, err := beginSwarm(spec, roster, swarm.Caps{Fanout: 2}, "")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := squadron.Open().List()
	if err != nil || len(rows) != 2 {
		t.Fatalf("expected one squadron per project, got %d (err=%v)", len(rows), err)
	}
	for _, row := range rows {
		coordinator := row.Member(row.Coordinator)
		if coordinator == nil || coordinator.PID != os.Getpid() || coordinator.ChatAddress != "codex@synthetic-coordinator" {
			t.Fatalf("missing launcher liveness or chat binding for project %q", row.Project)
		}
		stop := squadronPlanStop(*coordinator, squadron.Deps{})
		if stop.Action != "note" || stop.PID != 0 {
			t.Fatalf("project %q could target the shared launcher: %+v", row.Project, stop)
		}
	}
	launch.launched(0, "synthetic-run")
	launch.launched(0, "synthetic-run")
	launch.finished(0, orchestrate.SubResult{RunID: "synthetic-run"}, "done", time.Now())
	launch.close(nil)
	rows, err = squadron.Open().List()
	if err != nil || len(rows) != 2 {
		t.Fatalf("squadron membership duplicated: %v, %v", rows, err)
	}
	for _, row := range rows {
		if row.SwarmID != launch.id || !row.Closed() {
			t.Fatalf("wrong squadron lifecycle: %+v", row)
		}
		if row.Project == "synthetic-alpha" {
			member := row.Member(launch.workerFor(0))
			if member == nil || member.RunID != "synthetic-run" || member.Status != squadron.StatusDone || len(row.Members) != 2 {
				t.Fatalf("worker result missing or duplicated: %+v", row.Members)
			}
		}
	}
}

func TestSingleWorkerSwarmDoesNotCreateSquadron(t *testing.T) {
	swarmTestHome(t)
	spec := newSwarmSpec(swarm.OriginConduct, "Single worker", "", "Inspect fixture")
	if _, err := beginSwarm(spec, templateLaunchRoster()[:1], swarm.Caps{Fanout: 1}, ""); err != nil {
		t.Fatal(err)
	}
	rows, err := squadron.Open().List()
	if err != nil || len(rows) != 0 {
		t.Fatalf("single worker should be ungrouped, got %d (err=%v)", len(rows), err)
	}
}
