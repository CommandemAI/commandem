package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/steer"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func swarmTestHome(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
}

// Defect B: recipe broadcast workers share the parent's PID exactly like
// conduct/orchestrate workers, so a TARGETED kill of one must not SIGTERM it.
// Any swarm-stamped run is a shared-PID fan-out worker by construction.
func TestKillShouldSignalSparesSharedPIDWorkers(t *testing.T) {
	cases := []struct {
		name     string
		run      agents.AgentRun
		targeted bool
		want     bool
	}{
		{"targeted recipe worker", agents.AgentRun{Kind: "recipe", PID: 4242}, true, false},
		{"targeted swarm-stamped worker", agents.AgentRun{SwarmID: "sw-1760000000-0123456789ab", PID: 4242}, true, false},
		{"targeted conduct worker", agents.AgentRun{Kind: "conduct", PID: 4242}, true, false},
		{"targeted single autopilot", agents.AgentRun{Kind: "autopilot", PID: 4242}, true, true},
		{"emergency brake still signals recipe", agents.AgentRun{Kind: "recipe", PID: 4242}, false, true},
		{"no pid never signals", agents.AgentRun{Kind: "autopilot"}, true, false},
	}
	for _, c := range cases {
		r := c.run
		if got := killShouldSignal(&r, c.targeted); got != c.want {
			t.Errorf("%s: killShouldSignal = %v, want %v", c.name, got, c.want)
		}
	}
}

// Defect A: a fleet worker's hooks must drain steer notes scoped to ITS run
// (and project-wide notes), formatted with the trusted [operator] marker,
// exactly like bare autopilot -- otherwise `steer --run <worker>` is staged,
// never delivered, and silently expires.
func TestFleetWorkerHooksDeliverRunSteer(t *testing.T) {
	swarmTestHome(t)
	for _, r := range []steer.Record{
		{ID: "n1", Project: "alpha", RunID: "run-1", Message: "focus on the parser"},
		{ID: "n2", Project: "alpha", RunID: "run-2", Message: "not for run-1"},
	} {
		if err := steer.Write(r); err != nil {
			t.Fatal(err)
		}
	}
	stopped := false
	h := fleetWorkerHooks("alpha", func() string { return "run-1" }, func() bool { return stopped })
	if h.Steer == nil || h.ShouldStop == nil {
		t.Fatal("fleet worker hooks lack Steer/ShouldStop")
	}
	blocks := h.Steer()
	if len(blocks) != 1 || !strings.Contains(blocks[0], "[operator] focus on the parser") {
		t.Fatalf("steer blocks = %q, want exactly the run-1 note with the [operator] marker", blocks)
	}
	if again := h.Steer(); len(again) != 0 {
		t.Fatalf("note delivered twice: %q", again)
	}
	stopped = true
	if !h.ShouldStop() {
		t.Fatal("ShouldStop does not delegate")
	}
}

func TestRegisterFleetRunStampsSwarm(t *testing.T) {
	swarmTestHome(t)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	rec, err := registerFleetRun(store, "alpha", "task", acrossRunOpts{kind: "conduct", swarmID: "sw-1760000000-0123456789ab", swarmWorker: "w2"})
	if err != nil {
		t.Fatal(err)
	}
	if rec.SwarmID != "sw-1760000000-0123456789ab" || rec.SwarmWorker != "w2" {
		t.Fatalf("in-memory run not stamped: %+v", rec)
	}
	reloaded, _ := agents.LoadStore()
	got := reloaded.GetRun(rec.RunID)
	if got == nil || got.SwarmID != rec.SwarmID || got.SwarmWorker != "w2" {
		t.Fatalf("persisted run not stamped: %+v", got)
	}
	plain, _ := registerFleetRun(store, "alpha", "task", acrossRunOpts{kind: "conduct"})
	if plain.SwarmID != "" {
		t.Fatalf("unstamped launch got a swarm id %q", plain.SwarmID)
	}
}

func TestBeginSwarmRecordsRosterAndPlanRevision(t *testing.T) {
	swarmTestHome(t)
	spec := &swarmSpec{origin: swarm.OriginConduct, name: "dep audit", goal: "audit deps"}
	roster := []swarm.Worker{
		{Project: "alpha", Task: "fix a", Agent: "claude", Model: "sonnet", Account: "work", Role: "worker"},
		{Project: "beta", Task: "fix b", Agent: "codex"},
	}
	launch, err := beginSwarm(spec, roster, swarm.Caps{MaxTurns: 30, MaxBudgetUSD: 10, Fanout: 3}, "go test ./...")
	if err != nil {
		t.Fatal(err)
	}
	if spec.launch != launch || !swarm.IsID(launch.id) {
		t.Fatalf("spec not linked to launch (%v) or bad id %q", spec.launch, launch.id)
	}
	rec, err := swarm.Open().Load(launch.id)
	if err != nil {
		t.Fatal(err)
	}
	if rec.Origin != swarm.OriginConduct || rec.Name != "dep audit" || rec.Goal != "audit deps" || rec.Verify != "go test ./..." {
		t.Fatalf("header wrong: %+v", rec)
	}
	if rec.Caps.MaxTurns != 30 || rec.Caps.MaxBudgetUSD != 10 || rec.Caps.Fanout != 3 {
		t.Fatalf("caps wrong: %+v", rec.Caps)
	}
	if len(rec.Workers) != 2 || rec.Workers[0].ID != "w1" || rec.Workers[1].Project != "beta" || rec.Workers[0].State != swarm.WorkerPending {
		t.Fatalf("roster wrong: %+v", rec.Workers)
	}
	if rec.Workers[0].Account != "work" || rec.Workers[1].Agent != "codex" || rec.Workers[0].Verify != "go test ./..." {
		t.Fatalf("routing/verify not recorded: %+v", rec.Workers)
	}
	if rec.PlanRevision == "" || rec.PlanRevision != swarm.PlanRevision(rec.Workers) {
		t.Fatalf("plan revision %q != hash of the roster", rec.PlanRevision)
	}
	if rec.Launcher == nil || rec.Launcher.PID != os.Getpid() {
		t.Fatalf("launcher not recorded: %+v", rec.Launcher)
	}
	if launch.workerFor(0) != "w1" || launch.workerFor(1) != "w2" || launch.workerFor(5) != "" {
		t.Fatalf("assignment->worker mapping wrong")
	}

	// A detached child reuses the id its parent minted and reported...
	minted := swarm.NewID()
	child := &swarmSpec{origin: swarm.OriginBroadcast, goal: "g", id: minted}
	l2, err := beginSwarm(child, roster[:1], swarm.Caps{}, "")
	if err != nil || l2.id != minted {
		t.Fatalf("detached child did not reuse the parent's id: %v %v", l2, err)
	}
	// ...and a malformed id is refused before anything launches.
	if _, err := beginSwarm(&swarmSpec{origin: swarm.OriginBroadcast, goal: "g", id: "../x"}, roster, swarm.Caps{}, ""); err == nil {
		t.Fatal("beginSwarm accepted a malformed --swarm-id")
	}
}

func TestFinishFleetRunSnapshotsOutcome(t *testing.T) {
	swarmTestHome(t)
	spec := &swarmSpec{origin: swarm.OriginRecipe, goal: "g"}
	launch, err := beginSwarm(spec, []swarm.Worker{{Project: "alpha", Task: "t"}}, swarm.Caps{}, "")
	if err != nil {
		t.Fatal(err)
	}
	if !launch.shouldLaunch(0) {
		t.Fatal("a fresh pending worker should launch")
	}
	launch.launched(0, "run-xyz")
	launch.finished(0, orchestrate.SubResult{
		RunID: "run-xyz", Reason: "sentinel", Turns: 7, CostUSD: 1.25,
		Branch: "rcp-alpha/x", DiffStat: "2 files changed", Graded: "pass",
	}, string(agents.Done), time.Unix(1760000000, 0))
	launch.close(func(id string) (string, bool) { return string(agents.Done), id == "run-xyz" })

	rec, _ := swarm.Open().Load(launch.id)
	w := rec.Workers[0]
	if w.State != swarm.WorkerLaunched || w.RunID != "run-xyz" || w.Branch != "rcp-alpha/x" {
		t.Fatalf("worker link wrong: %+v", w)
	}
	if w.Outcome == nil || w.Outcome.Phase != "done" || w.Outcome.Turns != 7 || w.Outcome.CostUSD != 1.25 || w.Outcome.Graded != "pass" || w.Outcome.DiffStat != "2 files changed" {
		t.Fatalf("outcome not snapshotted: %+v", w.Outcome)
	}
	if rec.Status != swarm.StatusFinished || rec.EndedAt == nil {
		t.Fatalf("close did not record the derived terminal status: %q %v", rec.Status, rec.EndedAt)
	}
}

func TestSwarmLaunchSkipsAfterStopOrRemoval(t *testing.T) {
	swarmTestHome(t)
	launch, err := beginSwarm(&swarmSpec{origin: swarm.OriginConduct, goal: "g"},
		[]swarm.Worker{{Project: "a", Task: "t"}, {Project: "b", Task: "t"}, {Project: "c", Task: "t"}}, swarm.Caps{}, "")
	if err != nil {
		t.Fatal(err)
	}
	st := swarm.Open()
	_ = st.Update(launch.id, func(s *swarm.Swarm) error { return s.RemoveWorker("w2", "owner", time.Now()) })
	if !launch.shouldLaunch(0) || launch.shouldLaunch(1) {
		t.Fatal("removed worker w2 would still launch, or w1 was blocked")
	}
	_ = st.Update(launch.id, func(s *swarm.Swarm) error { s.RequestStop("owner", time.Now()); return nil })
	if launch.shouldLaunch(2) {
		t.Fatal("a pending worker launched after the swarm stop")
	}
}

func TestConductPersistsSynthesis(t *testing.T) {
	swarmTestHome(t)
	spec := &swarmSpec{origin: swarm.OriginConduct, goal: "g"}
	if _, err := beginSwarm(spec, []swarm.Worker{{Project: "a", Task: "t"}}, swarm.Caps{}, ""); err != nil {
		t.Fatal(err)
	}
	spec.setSynthesis("three of four landed; beta needs a rebase")
	rec, _ := swarm.Open().Load(spec.launch.id)
	if rec.Synthesis != "three of four landed; beta needs a rebase" {
		t.Fatalf("synthesis = %q", rec.Synthesis)
	}
	var nilSpec *swarmSpec
	nilSpec.setSynthesis("no-op on an unstamped launch") // must not panic
}

// The detached child must learn the swarm id from an ARGUMENT, never from the
// environment: env is inherited by every worker agent, so an env-borne id
// would stamp any nested commandem invocation into the swarm.
func TestDetachForwardsSwarmIDArgNotEnv(t *testing.T) {
	id := "sw-1760000000-0123456789ab"
	args := detachChildArgs([]string{"conduct", "ship it", "--execute", "--yes", "--detach"}, id)
	joined := strings.Join(args, " ")
	if !strings.HasSuffix(joined, "--swarm-id "+id) {
		t.Fatalf("child args %q do not carry --swarm-id", joined)
	}
	if again := detachChildArgs(args, id); len(again) != len(args) {
		t.Fatalf("--swarm-id appended twice: %q", again)
	}
	if none := detachChildArgs([]string{"autopilot", "x"}, ""); strings.Contains(strings.Join(none, " "), "swarm-id") {
		t.Fatalf("non-swarm detach got a swarm id: %q", none)
	}
	for _, kv := range detachChildEnv([]string{"PATH=/bin"}) {
		if strings.Contains(kv, id) || strings.HasPrefix(kv, "COMMANDEM_SWARM") {
			t.Fatalf("swarm id leaked into the child env: %q", kv)
		}
	}
	if !detachIsSwarmVerb("conduct") || !detachIsSwarmVerb("orchestrate") || detachIsSwarmVerb("autopilot") || detachIsSwarmVerb("runner") {
		t.Fatal("detachIsSwarmVerb classification wrong")
	}
}

func TestDetachJSONIncludesSwarmID(t *testing.T) {
	with := detachReply("conduct", 99, "/tmp/x.log", "sw-1760000000-0123456789ab")
	if with["swarm_id"] != "sw-1760000000-0123456789ab" || with["detached"] != true || with["pid"] != 99 {
		t.Fatalf("reply = %v", with)
	}
	if _, ok := detachReply("autopilot", 1, "l", "")["swarm_id"]; ok {
		t.Fatal("non-swarm detach reply carries swarm_id")
	}
}

func TestKillSwarmSelectorTargetsMembersOnly(t *testing.T) {
	swarmTestHome(t)
	spec := &swarmSpec{origin: swarm.OriginConduct, goal: "g"}
	launch, err := beginSwarm(spec, []swarm.Worker{{Project: "a", Task: "t"}, {Project: "b", Task: "t"}, {Project: "c", Task: "t"}}, swarm.Caps{}, "")
	if err != nil {
		t.Fatal(err)
	}
	other, _ := beginSwarm(&swarmSpec{origin: swarm.OriginConduct, goal: "other"}, []swarm.Worker{{Project: "a", Task: "t"}}, swarm.Caps{}, "")
	store, _ := agents.LoadStore()
	pid, lstart := os.Getpid(), agents.ProcLstart(os.Getpid())
	mk := func(id, swarmID, worker string) {
		_ = store.PutRun(&agents.AgentRun{RunID: id, Project: "a", Task: "t", Phase: agents.Executing, Kind: "conduct",
			PID: pid, ProcStarted: lstart, SwarmID: swarmID, SwarmWorker: worker, EnqueuedAt: time.Now()})
	}
	mk("m1", launch.id, "w1")
	mk("m2", launch.id, "w2")
	mk("o1", other.id, "w1")
	mk("u1", "", "")
	launch.launched(0, "m1")
	launch.launched(1, "m2")

	code, out := execVerb(t, "kill", "--swarm", launch.id[:len(launch.id)-3])
	if code != 0 {
		t.Fatalf("kill --swarm exit %d: %s", code, out)
	}
	after, _ := agents.LoadStore()
	for id, want := range map[string]agents.Phase{"m1": agents.Killed, "m2": agents.Killed, "o1": agents.Executing, "u1": agents.Executing} {
		if got := after.GetRun(id).Phase; got != want {
			t.Errorf("run %s phase = %s, want %s", id, got, want)
		}
	}
	rec, _ := swarm.Open().Load(launch.id)
	if rec.StopRequested == nil {
		t.Fatal("kill --swarm did not request the swarm stop (pending w3 could still launch)")
	}
	killedEvents := 0
	for _, e := range rec.Events {
		if e.Kind == swarm.EventWorkerKilled {
			killedEvents++
		}
	}
	if killedEvents != 2 {
		t.Fatalf("worker_killed events = %d, want 2", killedEvents)
	}
	if !strings.Contains(out, "killed 2") {
		t.Fatalf("output does not report the member count: %s", out)
	}
	if code, _ := execVerb(t, "kill", "--swarm", "sw-nope"); code == 0 {
		t.Fatal("kill --swarm of an unknown swarm exited 0")
	}
}
