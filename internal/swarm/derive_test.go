package swarm

import "testing"

// fixture builds a swarm whose workers are described compactly:
// "p" pending, "r" removed, or a run phase for a launched worker.
func fixture(states ...string) (*Swarm, Lookup) {
	s := New(OriginConduct, "goal", t0)
	phases := map[string]string{}
	for i, st := range states {
		w, _ := s.AddWorker(Worker{Project: "p", Task: "t"}, "owner", t0)
		switch st {
		case "p":
		case "r":
			_ = s.RemoveWorker(w.ID, "owner", t0)
		default:
			run := "run-" + string(rune('a'+i))
			_ = s.MarkLaunched(w.ID, run, "", t0)
			if st != "lost" {
				phases[run] = st
			}
		}
	}
	return s, func(id string) (string, bool) { p, ok := phases[id]; return p, ok }
}

func TestDeriveStatus(t *testing.T) {
	cases := []struct {
		name   string
		states []string
		alive  bool
		stop   bool
		want   Status
	}{
		{"empty roster, launcher alive (conduct still decomposing)", nil, true, false, StatusLaunching},
		{"only pending, launcher alive", []string{"p", "p"}, true, false, StatusLaunching},
		{"one executing", []string{"executing", "p"}, true, false, StatusRunning},
		{"executing even if launcher died (worker pid owns it)", []string{"executing"}, false, false, StatusRunning},
		{"launched done, pending left, launcher alive", []string{"done", "p"}, true, false, StatusRunning},
		{"pending left, launcher dead", []string{"done", "p"}, false, false, StatusAbandoned},
		{"empty roster, launcher dead", nil, false, false, StatusAbandoned},
		{"all terminal", []string{"done", "failed", "killed"}, true, false, StatusFinished},
		{"all terminal, removed ignored", []string{"done", "r"}, false, false, StatusFinished},
		{"run record gone (pruned/lost) counts terminal", []string{"lost", "done"}, false, false, StatusFinished},
		{"stop requested, one still executing", []string{"executing", "done"}, true, true, StatusStopping},
		{"stop requested, all terminal", []string{"killed", "done", "p"}, true, true, StatusStopped},
		{"queued run is in flight", []string{"queued"}, true, false, StatusRunning},
		{"waiting_quota is in flight", []string{"waiting_quota"}, false, false, StatusRunning},
	}
	for _, c := range cases {
		s, look := fixture(c.states...)
		if c.stop {
			s.RequestStop("owner", t0)
		}
		if got := Derive(s, look, c.alive); got != c.want {
			t.Errorf("%s: Derive = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDerivePrefersOutcomeSnapshotWhenRunPruned(t *testing.T) {
	s, _ := fixture("done")
	w := &s.Workers[0]
	if err := s.RecordOutcome(w.ID, Outcome{Phase: "failed", Reason: "error"}, "launcher", t0); err != nil {
		t.Fatal(err)
	}
	none := func(string) (string, bool) { return "", false }
	if got := Derive(s, none, false); got != StatusFinished {
		t.Fatalf("Derive with snapshot only = %q, want finished", got)
	}
	if v := ComputeVerdict(s, StatusFinished, none); v != VerdictFail {
		t.Fatalf("verdict from snapshot = %q, want fail (snapshot said failed)", v)
	}
}

func TestVerdict(t *testing.T) {
	cases := []struct {
		name     string
		states   []string
		outcomes map[int]Outcome
		status   Status
		want     Verdict
	}{
		{"still running", []string{"done", "executing"}, nil, StatusRunning, VerdictIncomplete},
		{"stopping is incomplete", []string{"done"}, nil, StatusStopping, VerdictIncomplete},
		{"all done", []string{"done", "done"}, nil, StatusFinished, VerdictPass},
		{"one failed", []string{"done", "failed"}, nil, StatusFinished, VerdictPartial},
		{"none passed", []string{"failed", "killed"}, nil, StatusFinished, VerdictFail},
		{"graded fail is not a pass", []string{"done", "done"}, map[int]Outcome{1: {Phase: "done", Reason: "sentinel", Graded: "fail"}}, StatusFinished, VerdictPartial},
		{"vacuous verify is not a pass", []string{"done"}, map[int]Outcome{0: {Phase: "done", Reason: "sentinel", VacuousVerify: true}}, StatusFinished, VerdictFail},
		{"ungraded done still passes", []string{"done"}, map[int]Outcome{0: {Phase: "done", Reason: "sentinel", Graded: ""}}, StatusFinished, VerdictPass},
		{"never-launched pending makes it partial", []string{"done", "p"}, nil, StatusAbandoned, VerdictPartial},
		{"removed workers do not count", []string{"done", "r"}, nil, StatusFinished, VerdictPass},
		{"done with no reason is unverified, not a pass", []string{"done"}, map[int]Outcome{0: {Phase: "done"}}, StatusFinished, VerdictFail},
		{"stopped before anything launched", []string{"p"}, nil, StatusStopped, VerdictFail},
	}
	for _, c := range cases {
		s, look := fixture(c.states...)
		for i, o := range c.outcomes {
			_ = s.RecordOutcome(s.Workers[i].ID, o, "launcher", t0)
		}
		// A worker meant to pass needs evidence of an accepted completion:
		// every done worker without an explicit outcome gets a sentinel one.
		for i, st := range c.states {
			if _, explicit := c.outcomes[i]; st == "done" && !explicit {
				_ = s.RecordOutcome(s.Workers[i].ID, Outcome{Phase: "done", Reason: "sentinel"}, "launcher", t0)
			}
		}
		if got := ComputeVerdict(s, c.status, look); got != c.want {
			t.Errorf("%s: verdict = %q, want %q", c.name, got, c.want)
		}
	}
}

// A run that hit its turn or budget cap is "done" in the AgentRun phase
// (finishFleetRun's mapping), but it never had a completion accepted. Found by
// the S17 smoke harness: without a check_command to grade the branch, a worker
// whose verify gate rejected every claim would have counted as a pass.
func TestWorkerPassedRequiresAcceptedCompletion(t *testing.T) {
	cases := []struct {
		name    string
		verify  string
		outcome Outcome
		want    bool
	}{
		{"gate declared, verified", "grep -qx 391 answer.txt", Outcome{Phase: "done", Reason: "verified"}, true},
		{"gate declared, never accepted (turn cap)", "grep -qx 391 answer.txt", Outcome{Phase: "done", Reason: "max-turns"}, false},
		{"gate declared, budget cap", "grep -qx 391 answer.txt", Outcome{Phase: "done", Reason: "budget"}, false},
		{"gate declared, bare sentinel cannot bypass it", "grep -qx 391 answer.txt", Outcome{Phase: "done", Reason: "sentinel"}, false},
		{"no gate, sentinel", "", Outcome{Phase: "done", Reason: "sentinel"}, true},
		{"no gate, --until met", "", Outcome{Phase: "done", Reason: "until"}, true},
		{"no gate, turn cap", "", Outcome{Phase: "done", Reason: "max-turns"}, false},
		{"no gate, no recorded reason is no evidence of acceptance", "", Outcome{Phase: "done"}, false},
	}
	for _, c := range cases {
		o := c.outcome
		w := Worker{ID: "w1", State: WorkerLaunched, Verify: c.verify, Outcome: &o}
		if got := WorkerPassed(w, "done"); got != c.want {
			t.Errorf("%s: WorkerPassed = %v, want %v", c.name, got, c.want)
		}
	}
}
