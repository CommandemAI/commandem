package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/steer"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// Each control test owns its support home and uses a non-terminal, closed
// stdin. Brakes must succeed without even attempting a confirmation read.
func swarmControlFixture(t *testing.T) *swarm.Swarm {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	w.Close()
	r.Close()
	old := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = old })
	s := swarm.New(swarm.OriginConduct, "control fixture", time.Now())
	s.Caps = swarm.Caps{MaxTurns: 10, MaxBudgetUSD: 5, Fanout: 2}
	s.AuthorizedCaps = &swarm.Caps{MaxTurns: 20, MaxBudgetUSD: 8, Fanout: 2}
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 3; i++ {
		phase := agents.Executing
		if i == 3 {
			phase = agents.Done
		}
		wid, rid := fmt.Sprintf("w%d", i), fmt.Sprintf("control-r%d", i)
		s.Workers = append(s.Workers, swarm.Worker{ID: wid, Project: "fixture", Surface: "local", Task: "task", State: swarm.WorkerLaunched, RunID: rid})
		if err := st.PutRun(&agents.AgentRun{RunID: rid, Project: "fixture", Phase: phase, PID: os.Getpid(), SwarmID: s.ID, SwarmWorker: wid}); err != nil {
			t.Fatal(err)
		}
	}
	s.Workers = append(s.Workers, swarm.Worker{ID: "w4", Project: "fixture", Task: "pending", State: swarm.WorkerPending})
	if err := st.PutRun(&agents.AgentRun{RunID: "unrelated", Phase: agents.Executing}); err != nil {
		t.Fatal(err)
	}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	return s
}

func swarmControlRun(t *testing.T, want int, args ...string) string {
	t.Helper()
	code, out := execVerb(t, append([]string{"swarm"}, args...)...)
	if code != want {
		t.Fatalf("%v: exit %d want %d: %s", args, code, want, out)
	}
	return out
}

func swarmControlRecord(t *testing.T, id string) *swarm.Swarm {
	t.Helper()
	s, err := swarm.Open().Load(id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func swarmControlPhase(t *testing.T, id string, want agents.Phase) {
	t.Helper()
	st, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	r := st.GetRun(id)
	if r == nil || r.Phase != want {
		t.Fatalf("run %s: %+v want %s", id, r, want)
	}
}

func swarmControlEvents(s *swarm.Swarm, kind swarm.EventKind) int {
	n := 0
	for _, e := range s.Events {
		if e.Kind == kind && e.Actor == "owner" {
			n++
		}
	}
	return n
}

func TestSwarmStopKillsMembersWithoutSignal(t *testing.T) {
	s := swarmControlFixture(t)
	st, _ := agents.LoadStore()
	for _, id := range []string{"control-r1", "control-r2"} {
		if killShouldSignal(st.GetRun(id), true) {
			t.Fatal("stamped worker must not signal shared PID")
		}
	}
	swarmControlRun(t, 0, "stop", s.ID, "--json")
	for _, id := range []string{"control-r1", "control-r2"} {
		swarmControlPhase(t, id, agents.Killed)
	}
	swarmControlPhase(t, "unrelated", agents.Executing)
	swarmControlPhase(t, "control-r3", agents.Done)
	s = swarmControlRecord(t, s.ID)
	if s.StopRequested == nil || swarmControlEvents(s, swarm.EventWorkerKilled) != 2 {
		t.Fatalf("stop not recorded: %+v", s)
	}
}

func TestSwarmStopIsPromptless(t *testing.T) {
	s := swarmControlFixture(t)
	swarmControlRun(t, 0, "stop", s.ID)
	if swarmControlRecord(t, s.ID).StopRequested == nil {
		t.Fatal("missing stop")
	}
}

func TestSwarmKillTargetsOneRun(t *testing.T) {
	s := swarmControlFixture(t)
	swarmControlRun(t, 0, "kill", s.ID, "--worker", "w1")
	swarmControlPhase(t, "control-r1", agents.Killed)
	swarmControlPhase(t, "control-r2", agents.Executing)
	swarmControlPhase(t, "unrelated", agents.Executing)
	if swarmControlEvents(swarmControlRecord(t, s.ID), swarm.EventWorkerKilled) != 1 {
		t.Fatal("missing kill event")
	}
	swarmControlRun(t, 1, "kill", s.ID, "--worker", "w1")
	swarmControlRun(t, 1, "kill", s.ID, "--worker", "w4")
}

func TestSwarmSteerWritesRunScopedNotes(t *testing.T) {
	s := swarmControlFixture(t)
	swarmControlRun(t, 1, "steer", s.ID, "hold")
	notes, err := steer.List()
	if err != nil || len(notes) != 0 {
		t.Fatalf("refusal wrote notes: %v %v", notes, err)
	}
	if swarmControlEvents(swarmControlRecord(t, s.ID), swarm.EventSteered) != 0 {
		t.Fatal("refusal wrote event")
	}
	swarmControlRun(t, 0, "steer", s.ID, "hold", "--yes")
	notes, err = steer.List()
	if err != nil || len(notes) != 2 {
		t.Fatalf("notes: %v %v", notes, err)
	}
	seen := map[string]bool{}
	for _, n := range notes {
		if n.Project != "fixture" || n.Message != "hold" || n.CreatedAt.IsZero() {
			t.Fatalf("bad note: %+v", n)
		}
		seen[n.RunID] = true
	}
	if !seen["control-r1"] || !seen["control-r2"] || len(seen) != 2 {
		t.Fatalf("scope: %v", seen)
	}
	if swarmControlEvents(swarmControlRecord(t, s.ID), swarm.EventSteered) != 2 {
		t.Fatal("missing steer events")
	}
	swarmControlRun(t, 0, "steer", s.ID, "one", "--worker", "w1")
	swarmControlRun(t, 2, "steer", s.ID, " ")
}

func TestSwarmBudgetRaiseRequiresYesNonInteractive(t *testing.T) {
	s := swarmControlFixture(t)
	swarmControlRun(t, 1, "budget", s.ID, "--max-budget-usd", "8")
	for _, id := range []string{"control-r1", "control-r2"} {
		_, ok, err := agents.ReadCapsOverride(id)
		if err != nil || ok {
			t.Fatalf("refusal wrote override: %s %v", id, err)
		}
	}
	got := swarmControlRecord(t, s.ID)
	if got.Caps != s.Caps || swarmControlEvents(got, swarm.EventCapsChanged) != 0 {
		t.Fatal("refusal mutated swarm")
	}
	swarmControlRun(t, 0, "budget", s.ID, "--max-budget-usd", "3")
	o, ok, err := agents.ReadCapsOverride("control-r1")
	if err != nil || !ok || o.MaxBudgetUSD != 3 {
		t.Fatalf("lower: %+v %v %v", o, ok, err)
	}
}

func TestSwarmBudgetWritesOverridesAndEvent(t *testing.T) {
	s := swarmControlFixture(t)
	out := swarmControlRun(t, 0, "budget", s.ID, "--max-budget-usd", "8", "--max-turns", "20", "--yes")
	if !strings.Contains(out, "rais") {
		t.Fatalf("missing raise disclosure: %s", out)
	}
	for _, id := range []string{"control-r1", "control-r2"} {
		o, ok, err := agents.ReadCapsOverride(id)
		if err != nil || !ok || o.MaxTurns != 20 || o.MaxBudgetUSD != 8 || o.Actor != "owner" {
			t.Fatalf("caps: %+v %v %v", o, ok, err)
		}
	}
	if _, ok, err := agents.ReadCapsOverride("control-r3"); err != nil || ok {
		t.Fatal("terminal override")
	}
	got := swarmControlRecord(t, s.ID)
	if got.Caps.MaxTurns != 20 || got.Caps.MaxBudgetUSD != 8 || got.Caps.Fanout != 2 || swarmControlEvents(got, swarm.EventCapsChanged) == 0 {
		t.Fatalf("record: %+v", got)
	}
	swarmControlRun(t, 0, "budget", s.ID, "--worker", "w1", "--max-turns", "15")
	o, _, _ := agents.ReadCapsOverride("control-r1")
	if o.MaxBudgetUSD != 8 || o.MaxTurns != 15 || swarmControlRecord(t, s.ID).Caps.MaxTurns != 20 {
		t.Fatal("partial override lost caps or changed defaults")
	}
	// An existing override, rather than the swarm default, determines a raise.
	swarmControlRun(t, 1, "budget", s.ID, "--worker", "w1", "--max-turns", "18")
}

func TestSwarmAddRefusedWhenLauncherDeadOrTerminal(t *testing.T) {
	s := swarmControlFixture(t)
	registerForTest(t, "fixture", t.TempDir())
	mutate := func(fn func(*swarm.Swarm)) {
		t.Helper()
		if err := swarm.Open().Update(s.ID, func(s *swarm.Swarm) error { fn(s); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	mutate(func(s *swarm.Swarm) { s.Launcher = &swarm.Proc{PID: 99999999, ProcStarted: "bogus"} })
	swarmControlRun(t, 1, "add", s.ID, "fixture", "new task", "--yes")
	started := agents.ProcLstart(os.Getpid())
	if started == "" {
		t.Fatal("ps could not read test process lstart")
	}
	mutate(func(s *swarm.Swarm) { s.Launcher = &swarm.Proc{PID: os.Getpid(), ProcStarted: started} })
	swarmControlRun(t, 1, "add", s.ID, "fixture", "new task")
	mutate(func(s *swarm.Swarm) { now := time.Now(); s.StopRequested = &now })
	swarmControlRun(t, 1, "add", s.ID, "fixture", "new task", "--yes")
	mutate(func(s *swarm.Swarm) { s.StopRequested = nil; s.Origin = swarm.OriginOrchestrate })
	swarmControlRun(t, 1, "add", s.ID, "fixture", "new task", "--yes")
	mutate(func(s *swarm.Swarm) { s.Origin = swarm.OriginConduct })
	swarmControlRun(t, 0, "add", s.ID, "fixture", "new task", "--verify", "true", "--yes")
	got := swarmControlRecord(t, s.ID)
	if len(got.Workers) != 5 || got.Workers[4].State != swarm.WorkerPending || got.Workers[4].Task != "new task" || got.Workers[4].Verify != "true" || swarmControlEvents(got, swarm.EventWorkerAdded) != 1 {
		t.Fatalf("added: %+v", got)
	}
	mutate(func(s *swarm.Swarm) { s.Workers = s.Workers[2:3] })
	swarmControlRun(t, 1, "add", s.ID, "fixture", "new task", "--yes")
}

func TestSwarmRemoveRefusesLaunched(t *testing.T) {
	s := swarmControlFixture(t)
	out := swarmControlRun(t, 1, "remove", s.ID, "--worker", "w1")
	if !strings.Contains(out, "use swarm kill") {
		t.Fatalf("missing hint: %s", out)
	}
	swarmControlRun(t, 0, "remove", s.ID, "--worker", "w4")
	got := swarmControlRecord(t, s.ID)
	if got.Worker("w4").State != swarm.WorkerRemoved || got.Worker("w1").State != swarm.WorkerLaunched || swarmControlEvents(got, swarm.EventWorkerRemoved) != 1 {
		t.Fatal("incorrect removal")
	}
}

func TestSwarmControlsSelfGated(t *testing.T) {
	for _, env := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(env, func(t *testing.T) {
			s := swarmControlFixture(t)
			t.Setenv(env, "1")
			before := len(s.Events)
			for _, args := range [][]string{{"steer", s.ID, "hold", "--yes"}, {"budget", s.ID, "--max-turns", "50", "--yes"}, {"add", s.ID, "fixture", "new task", "--yes"}} {
				out := swarmControlRun(t, 1, args...)
				if !strings.Contains(out, "refused inside") {
					t.Fatalf("wrong gate: %s", out)
				}
			}
			if len(swarmControlRecord(t, s.ID).Events) != before {
				t.Fatal("gated write")
			}
			notes, err := steer.List()
			if err != nil || len(notes) != 0 {
				t.Fatal("gated notes")
			}
			if _, ok, err := agents.ReadCapsOverride("control-r1"); err != nil || ok {
				t.Fatal("gated caps")
			}
			swarmControlRun(t, 0, "remove", s.ID, "--worker", "w4")
			swarmControlRun(t, 0, "kill", s.ID, "--worker", "w1")
			swarmControlPhase(t, "control-r1", agents.Killed)
			swarmControlRun(t, 0, "stop", s.ID)
			swarmControlPhase(t, "control-r2", agents.Killed)
		})
	}
}
