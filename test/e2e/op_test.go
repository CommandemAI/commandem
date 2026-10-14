package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestOpPlanDispatchesNothingAndStartAuthorizesOnly is the P2 e2e case for
// Mission 850's `op` verb (docs/design-operation-runner.md): it drives the
// REAL compiled binary (not an in-process cobra.Command, the cmd/commandem
// unit tests' TestOpPlanDispatchesNothing already covers that) through
// plan -> stage -> start -> status over a real registered project with a
// real commandem.toml `[op]` eligibility table, proving the explicit P2
// acceptance requirement: `op plan` spends nothing and dispatches nothing.
//
// The proof: COMMANDEM_CLAUDE_BIN points at a fake "claude" that writes a
// marker file and exits 1 if ever invoked -- a runner that FAILS IF CALLED.
// `op plan --stage` and `op start --yes` both succeed and the marker never
// appears, so nothing in either command path ever shelled out to an agent.
func TestOpPlanDispatchesNothingAndStartAuthorizesOnly(t *testing.T) {
	c := newCLI(t)

	repo := filepath.Join(c.home, "Code", "op-e2e")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(repo, "commandem.toml"),
		"name = \"op-e2e\"\n\n[op]\nmissions = [\"m-0000000a\"]\n\n"+
			"[[mission]]\nid = \"m-0000000a\"\ntitle = \"Ship the e2e thing\"\nstatus = \"now\"\n")
	writeF(t, filepath.Join(repo, "README.md"), "scratch op e2e repo\n")
	for _, a := range [][]string{
		{"init", "-q", "-b", "main"}, {"config", "user.email", "t@e.com"}, {"config", "user.name", "t"},
		{"add", "-A"}, {"commit", "-q", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, a...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", a, err, out)
		}
	}
	if _, stderr, code := c.run("add", repo); code != 0 {
		t.Fatalf("add: exit %d: %s", code, stderr)
	}

	marker := filepath.Join(c.home, "fake-claude-was-called")
	fake := filepath.Join(c.home, "fake-claude")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\ntouch '"+marker+"'\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_CLAUDE_BIN=" + fake}

	planOut, planErr, code := c.runEnv(env, "op", "plan", "--stage", "--json")
	if code != 0 {
		t.Fatalf("op plan --stage: exit %d: %s %s", code, planOut, planErr)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op plan invoked the fake claude binary -- it must dispatch NOTHING")
	}
	var planEnv struct {
		Plan struct {
			Operation struct {
				ID     string `json:"id"`
				Status string `json:"status"`
				Stages []struct {
					Lanes []struct {
						Project string `json:"project"`
						Title   string `json:"title"`
					} `json:"lanes"`
				} `json:"stages"`
			} `json:"operation"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(planOut), &planEnv); err != nil {
		t.Fatalf("decode op plan --json: %v\n%s", err, planOut)
	}
	op := planEnv.Plan.Operation
	if op.Status != "draft" {
		t.Fatalf("staged operation status = %q, want draft", op.Status)
	}
	if len(op.Stages) != 1 || len(op.Stages[0].Lanes) != 1 || op.Stages[0].Lanes[0].Project != "op-e2e" || op.Stages[0].Lanes[0].Title != "Ship the e2e thing" {
		t.Fatalf("staged operation did not pick up the real eligible Mission: %+v", op)
	}

	startOut, startErr, code := c.runEnv(env, "op", "start", op.ID, "--yes")
	if code != 0 {
		t.Fatalf("op start: exit %d: %s %s", code, startOut, startErr)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("op start invoked the fake claude binary -- P2 validates and persists only, it must never dispatch")
	}
	if !strings.Contains(startOut, "authorized") {
		t.Fatalf("op start output = %q, want it to confirm authorization", startOut)
	}

	statusOut, statusErr, code := c.runEnv(env, "op", "status", op.ID, "--json")
	if code != 0 {
		t.Fatalf("op status: exit %d: %s %s", code, statusOut, statusErr)
	}
	var statusEnv struct {
		Status struct {
			Status string `json:"status"`
		} `json:"status"`
	}
	if err := json.Unmarshal([]byte(statusOut), &statusEnv); err != nil {
		t.Fatalf("decode op status --json: %v\n%s", err, statusOut)
	}
	if statusEnv.Status.Status != "scheduled" {
		t.Fatalf("op status after start = %q, want scheduled", statusEnv.Status.Status)
	}

	// Final structural confirmation: nothing in this whole flow ever touched
	// the fleet's EXECUTION queue -- `queue --json` (the agents.Store) stays
	// empty, because op plan/start only ever write the operation's own
	// draft/scheduled store, never an AgentRun.
	queueOut, queueErr, code := c.run("queue", "--json")
	if code != 0 {
		t.Fatalf("queue --json: exit %d: %s %s", code, queueOut, queueErr)
	}
	var queueEnv struct {
		Runs []any `json:"runs"`
	}
	if err := json.Unmarshal([]byte(queueOut), &queueEnv); err != nil {
		t.Fatalf("decode queue --json: %v\n%s", err, queueOut)
	}
	if len(queueEnv.Runs) != 0 {
		t.Fatalf("queue --json after op plan+start has %d run(s), want 0 (nothing dispatched): %s", len(queueEnv.Runs), queueOut)
	}
}
