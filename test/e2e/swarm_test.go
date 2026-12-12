package e2e

// Swarms S12 (Mission 772, the swarms workspace design note (internal) section 11): the
// e2e acceptance for the plain `swarm` verb surface -- ls/show/report
// against a SEEDED record (no real agent spawn, unlike the heavier S17
// TestSwarmSmoke fan-out harness), stop on a fake in-flight run, and the
// verb's exit-code contracts. Template save + run dry-run are already
// covered end to end by TestSwarmTemplateBinary* (swarm_template_test.go)
// and TestSwarmTemplateExecuteBinary* (swarm_template_execute_test.go), so
// this file does not duplicate them.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

// seedSwarmFixture seeds one swarm record (one worker, launched) and its
// matching in-flight AgentRun directly via the Go APIs the real binary
// itself persists through -- the same technique TestTriggersLifecycle
// (e2e_test.go) uses for AgentRun fixtures, extended to internal/swarm.
// No real agent is spawned. The caller test must NOT be t.Parallel: this
// sets HOME via t.Setenv so the in-process write lands under the same
// support dir the subprocess binary (given HOME=c.home by c.run) reads.
func seedSwarmFixture(t *testing.T, c *cli, runID string) (swarmID string) {
	t.Helper()
	t.Setenv("HOME", c.home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	now := time.Now()
	s := swarm.New(swarm.OriginOrchestrate, "seed the swarm e2e fixture", now)
	s.Name = "e2e-fixture"
	w, err := s.AddWorker(swarm.Worker{Project: "gamma", Surface: "local", Task: "do a thing"}, "owner", now)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.MarkLaunched(w.ID, runID, "", now); err != nil {
		t.Fatal(err)
	}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := store.PutRun(&agents.AgentRun{
		RunID: runID, Project: "gamma", Phase: agents.Executing,
		SwarmID: s.ID, SwarmWorker: w.ID, EnqueuedAt: now, StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	return s.ID
}

// TestSwarmLsShowReportOnSeededRecord drives the real binary's `swarm ls`,
// `swarm show` and `swarm report` against one seeded, in-flight swarm.
func TestSwarmLsShowReportOnSeededRecord(t *testing.T) {
	c := newCLI(t)
	id := seedSwarmFixture(t, c, "swarm-e2e-run-ls")

	out, stderr, code := c.run("swarm", "ls", "--json")
	if code != 0 {
		t.Fatalf("swarm ls --json exit %d: %s", code, stderr)
	}
	var list struct {
		Swarms []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"swarms"`
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil {
		t.Fatalf("decode ls: %v\n%s", err, out)
	}
	if len(list.Swarms) != 1 || list.Swarms[0].ID != id || list.Swarms[0].Status != "running" {
		t.Fatalf("swarm ls --json = %+v, want one running swarm %s", list, id)
	}

	out, stderr, code = c.run("swarm", "show", id, "--json")
	if code != 0 {
		t.Fatalf("swarm show --json exit %d: %s", code, stderr)
	}
	var show struct {
		Swarm struct {
			ID     string `json:"id"`
			Status string `json:"status"`
			Name   string `json:"name"`
		} `json:"swarm"`
	}
	if err := json.Unmarshal([]byte(out), &show); err != nil {
		t.Fatalf("decode show: %v\n%s", err, out)
	}
	if show.Swarm.ID != id || show.Swarm.Name != "e2e-fixture" {
		t.Fatalf("swarm show --json = %+v, want id %s name e2e-fixture", show, id)
	}

	// Resolution by unique name, not just id.
	if _, stderr, code := c.run("swarm", "show", "e2e-fixture", "--json"); code != 0 {
		t.Fatalf("swarm show by name exit %d: %s", code, stderr)
	}

	out, stderr, code = c.run("swarm", "report", id, "--json")
	if code != 0 {
		t.Fatalf("swarm report --json exit %d: %s", code, stderr)
	}
	var report struct {
		Report struct {
			ID     string `json:"id"`
			Totals struct {
				ByState map[string]int `json:"by_state"`
			} `json:"totals"`
		} `json:"report"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("decode report: %v\n%s", err, out)
	}
	if report.Report.ID != id || report.Report.Totals.ByState["launched"] != 1 {
		t.Fatalf("swarm report --json = %+v, want id %s with one launched worker", report, id)
	}

	// The non-JSON report form is also reachable and names the swarm.
	if out, stderr, code := c.run("swarm", "report", id); code != 0 || !strings.Contains(out, id) {
		t.Fatalf("swarm report (text) exit %d, want it to name %s:\n%s\n%s", code, id, out, stderr)
	}
}

// TestSwarmStopOnFakeRun stops a swarm whose one worker is a fake
// in-flight AgentRun (no real process): the brake must kill it without any
// process to signal, and a second stop must find nothing left (idempotent,
// never an error).
func TestSwarmStopOnFakeRun(t *testing.T) {
	c := newCLI(t)
	runID := "swarm-e2e-run-stop"
	id := seedSwarmFixture(t, c, runID)

	out, stderr, code := c.run("swarm", "stop", id, "--json")
	if code != 0 {
		t.Fatalf("swarm stop --json exit %d: %s", code, stderr)
	}
	var resp struct {
		Stop struct {
			ID     string `json:"id"`
			Killed int    `json:"killed"`
		} `json:"stop"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode stop: %v\n%s", err, out)
	}
	if resp.Stop.ID != id || resp.Stop.Killed != 1 {
		t.Fatalf("swarm stop --json = %+v, want killed=1 for %s", resp, id)
	}

	// HOME is still t.Setenv'd to c.home from seedSwarmFixture (same test,
	// same process), so this in-process read sees exactly what the
	// subprocess above just wrote.
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := store.GetRun(runID)
	if run == nil || run.Phase != agents.Killed {
		t.Fatalf("run %s phase = %+v, want killed", runID, run)
	}

	// Stop is promptless and idempotent: nothing is left in flight, so a
	// second call succeeds with killed=0, never an error or a re-kill.
	out, stderr, code = c.run("swarm", "stop", id, "--json")
	if code != 0 {
		t.Fatalf("second swarm stop --json exit %d: %s", code, stderr)
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		t.Fatalf("decode second stop: %v\n%s", err, out)
	}
	if resp.Stop.Killed != 0 {
		t.Errorf("second stop killed = %d, want 0 (nothing left in flight)", resp.Stop.Killed)
	}
}

// TestSwarmExitCodeContracts pins the verb's exit-code surface: a clean
// empty list needs no project source, an unknown action is a usage error
// (exit 2), and an unresolvable reference is exit 1 with clean stdout
// (errors go to stderr only -- never a partial stdout write).
func TestSwarmExitCodeContracts(t *testing.T) {
	t.Parallel()
	c := newCLI(t)

	// Bare `swarm` defaults to ls; an empty registry/swarms dir is a clean
	// empty list, exit 0 (this path needs no project source, unlike status).
	if out, stderr, code := c.run("swarm", "--json"); code != 0 || !strings.Contains(out, `"swarms":[]`) {
		t.Fatalf("bare swarm --json exit %d, want 0 and an empty swarms array: %s\n%s", code, out, stderr)
	}

	// An unknown action is a clean usage error, exit 2.
	if out, stderr, code := c.run("swarm", "bogus-action"); code != 2 {
		t.Errorf("swarm bogus-action exit %d, want 2: %s\n%s", code, out, stderr)
	}

	// `swarm show` on an unresolvable ref: exit 1, nothing on stdout, the
	// error named on stderr with the commandem: prefix every verb uses.
	out, stderr, code := c.run("swarm", "show", "sw-0000000000-000000000000")
	if code != 1 {
		t.Errorf("swarm show <missing> exit %d, want 1: %s", code, stderr)
	}
	if out != "" {
		t.Errorf("swarm show <missing> wrote to stdout: %q", out)
	}
	if !strings.HasPrefix(stderr, "commandem:") {
		t.Errorf("swarm show <missing> stderr = %q, want a commandem: prefix", stderr)
	}

	// `swarm show` with no reference is a usage error, exit 2.
	if _, stderr, code := c.run("swarm", "show"); code != 2 {
		t.Errorf("swarm show (no args) exit %d, want 2: %s", code, stderr)
	}
}
