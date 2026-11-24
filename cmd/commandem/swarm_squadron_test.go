package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestSquadronStopRoutesToLinkedSwarm(t *testing.T) {
	linked := swarmControlFixture(t)
	now := time.Now()
	s := squadron.New("Linked control", "fixture", now)
	s.SwarmID = linked.ID
	s.Coordinator = "launcher"
	if _, err := s.Join(squadron.JoinInput{
		ID: s.Coordinator, Role: "coordinator", PID: os.Getpid(), InProcess: true,
	}, now); err != nil {
		t.Fatal(err)
	}
	if err := squadron.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "squadron", "stop", s.ID, "--all", "--dry-run")
	if code != 0 || !strings.Contains(out, linked.ID) || swarmControlRecord(t, linked.ID).StopRequested != nil {
		t.Fatalf("dry run must name the linked swarm and leave it alone: exit %d: %s", code, out)
	}
	code, out = execVerb(t, "squadron", "stop", s.ID, "--all", "--yes")
	if code != 0 || swarmControlRecord(t, linked.ID).StopRequested == nil {
		t.Fatalf("linked launcher did not receive a stop: exit %d: %s", code, out)
	}
	swarmControlPhase(t, "control-r1", agents.Killed)
	swarmControlPhase(t, "control-r2", agents.Killed)
	swarmControlPhase(t, "unrelated", agents.Executing)
}

func TestSquadronStopPreservesSiblingProject(t *testing.T) {
	linked := swarmControlFixture(t)
	if err := swarm.Open().Update(linked.ID, func(s *swarm.Swarm) error {
		s.Worker("w2").Project = "sibling"
		s.Workers = append(s.Workers, swarm.Worker{ID: "w5", Project: "sibling", Task: "pending", State: swarm.WorkerPending})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	runs, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	sibling := *runs.GetRun("control-r2")
	sibling.Project = "sibling"
	if err := runs.PutRun(&sibling); err != nil {
		t.Fatal(err)
	}
	s := squadron.New("Linked control", "fixture", time.Now())
	s.SwarmID = linked.ID
	if err := squadron.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	if code, out := execVerb(t, "squadron", "stop", s.ID, "--all", "--yes"); code != 0 {
		t.Fatalf("stop failed: exit %d: %s", code, out)
	}
	current := swarmControlRecord(t, linked.ID)
	if current.StopRequested != nil || current.Worker("w4").State != swarm.WorkerRemoved || current.Worker("w5").State != swarm.WorkerPending {
		t.Fatalf("the stop must remove only pending workers in the selected project: %+v", current)
	}
	swarmControlPhase(t, "control-r1", agents.Killed)
	swarmControlPhase(t, "control-r2", agents.Executing)

	// The worker may have passed shouldLaunch before the stop and only
	// registered its run after the stop handler read the run store.
	late := &agents.AgentRun{RunID: "late-run", Project: "fixture", Phase: agents.Executing, SwarmID: linked.ID, SwarmWorker: "w4"}
	runs, err = agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := runs.PutRun(late); err != nil {
		t.Fatal(err)
	}
	launcher := swarmLaunch{st: swarm.Open(), id: linked.ID, workers: []string{"w4"}}
	launcher.launched(0, late.RunID)
	swarmControlPhase(t, late.RunID, agents.Killed)
}

func TestSwarmLaunchAutomaticallyTracksSquadrons(t *testing.T) {
	swarmTestHome(t)
	t.Setenv("COMMANDEM_CHAT_ADDRESS", "codex@synthetic-coordinator")
	t.Setenv("COMMANDEM_CHAT_PREFERENCE_KEY", "synthetic-project\x01tab:4")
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
		assertSquadronLifecycleField(t, squadronView(row), "origin_chat", "codex@synthetic-coordinator")
		assertSquadronLifecycleField(t, squadronView(row), "finished_at", nil)
		coordinator := row.Member(row.Coordinator)
		if coordinator == nil || coordinator.PID != os.Getpid() || coordinator.ChatAddress != "codex@synthetic-coordinator" {
			t.Fatalf("missing launcher liveness or chat binding for project %q", row.Project)
		}
		if row.OriginChatTab != "synthetic-project\x01tab:4" {
			t.Fatalf("missing durable origin tab for project %q", row.Project)
		}
		stop := squadronPlanStop(*coordinator, squadron.Deps{})
		if stop.Action != "note" || stop.PID != 0 {
			t.Fatalf("project %q could target the shared launcher: %+v", row.Project, stop)
		}
	}
	launch.launched(0, "synthetic-run")
	launch.launched(0, "synthetic-run")
	launch.finished(0, orchestrate.SubResult{RunID: "synthetic-run"}, "done", time.Now())
	row, err := squadron.Open().Load(launch.teams["synthetic-alpha"])
	if err != nil {
		t.Fatal(err)
	}
	assertSquadronLifecycleField(t, squadronView(row), "finished_at", nil)
	launch.close(nil)
	rows, err = squadron.Open().List()
	if err != nil || len(rows) != 2 {
		t.Fatalf("squadron membership duplicated: %v, %v", rows, err)
	}
	for _, row := range rows {
		if row.SwarmID != launch.id || !row.Closed() {
			t.Fatalf("wrong squadron lifecycle: %+v", row)
		}
		if row.ClosedAt != nil {
			assertSquadronLifecycleField(t, squadronView(row), "finished_at", row.ClosedAt.Format(time.RFC3339Nano))
		}
		if row.Project == "synthetic-alpha" {
			member := row.Member(launch.workerFor(0))
			if member == nil || member.RunID != "synthetic-run" || member.Status != squadron.StatusDone || len(row.Members) != 2 {
				t.Fatalf("worker result missing or duplicated: %+v", row.Members)
			}
		}
	}
}

func assertSquadronLifecycleField(t *testing.T, view squadron.View, field string, want any) {
	t.Helper()
	data, err := json.Marshal(view)
	if err != nil {
		t.Fatal(err)
	}
	var payload map[string]any
	if err := json.Unmarshal(data, &payload); err != nil {
		t.Fatal(err)
	}
	if got := payload[field]; got != want {
		t.Fatalf("%s = %v, want %v", field, got, want)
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
