package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/conductor"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestConductOutcomesIncludeAddedWorkers(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	plans := []conductor.SubPlan{{Project: "original", Task: "planned task"}}
	results := []orchestrate.SubResult{
		{Project: "ignored", Task: "ignored", Reason: "verified", Branch: "original-branch", DiffStat: "1 file", Note: "kept"},
		{Project: "added", Task: "added task", Reason: "error", Branch: "added-branch", DiffStat: "2 files", Err: "gate failed", Note: "review needed"},
	}
	want := []conductor.Outcome{
		{Project: "original", Task: "planned task", Reason: "verified; kept", Branch: "original-branch", DiffStat: "1 file"},
		{Project: "added", Task: "added task", Reason: "error; review needed", Branch: "added-branch", DiffStat: "2 files", Err: "gate failed"},
	}
	if got := conductOutcomes(plans, results); !reflect.DeepEqual(got, want) {
		t.Fatalf("outcomes = %+v, want %+v", got, want)
	}
	if got := conductOutcomes(plans, results[:1]); !reflect.DeepEqual(got, want[:1]) {
		t.Fatalf("original outcomes changed: %+v", got)
	}
	if got := conductOutcomes(plans, nil); !reflect.DeepEqual(got, []conductor.Outcome{{Project: "original", Task: "planned task", Reason: "skipped"}}) {
		t.Fatalf("missing result changed: %+v", got)
	}
	if got := conductOutcomes(nil, results[1:]); !reflect.DeepEqual(got, want[1:]) {
		t.Fatalf("added-only outcomes = %+v", got)
	}
}

func TestRunAcrossProjectsPullsAddedWorker(t *testing.T) {
	for _, reject := range []bool{false, true} {
		t.Run(map[bool]string{false: "verify passes", true: "verify rejects"}[reject], func(t *testing.T) {
			results, record, runs := runAddedWorkerFixture(t, false, reject)
			if len(results) != 2 || len(record.Workers) != 2 || len(runs) != 2 {
				t.Fatalf("results=%+v swarm=%+v runs=%+v", results, record, runs)
			}
			added := results[1]
			worker := record.Workers[1]
			if added.Project != "added" || added.Task != "added task" || added.WorkingDir == "" || added.RunID == "" {
				t.Fatalf("added result lost assignment: %+v", added)
			}
			wantReason := "verified"
			if reject {
				wantReason = "max-turns"
			}
			if added.Reason != wantReason || worker.State != swarm.WorkerLaunched || worker.RunID != added.RunID {
				t.Fatalf("added gate/launch: result=%+v worker=%+v", added, worker)
			}
			found := false
			for _, run := range runs {
				if run.RunID == added.RunID {
					found = true
					if run.Project != "added" || run.SwarmID != record.ID || run.SwarmWorker != worker.ID || run.Agent != "claude" || run.Model != "opus" || run.Effort != "high" {
						t.Fatalf("added run routing/stamps: %+v", run)
					}
				}
			}
			if !found {
				t.Fatal("added worker has no registered run")
			}
		})
	}
}

// The fake Claude process re-enters only this test. It uses the real store
// update API while the first turn is in flight, without a socket or CLI verb.
func TestSwarmAddedWorkerAgentProcess(t *testing.T) {
	if os.Getenv("COMMANDEM_TEST_ADDED_AGENT") != "1" {
		return
	}
	fail := func(err error) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	// TestMain resets both values. Restore only the exact private parent pair;
	// replacing HOME alone would neutralize its inherited support override.
	parentHome := os.Getenv("COMMANDEM_TEST_ADDED_PARENT_HOME")
	parentSupport := os.Getenv("COMMANDEM_TEST_ADDED_HOME")
	root := filepath.Dir(parentHome)
	rel, relErr := filepath.Rel(filepath.Clean(os.Getenv("TMPDIR")), root)
	if !filepath.IsAbs(parentHome) || !filepath.IsAbs(parentSupport) || !filepath.IsAbs(os.Getenv("TMPDIR")) || filepath.Dir(parentSupport) != root || relErr != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		fail(fmt.Errorf("INVALID_ADDED_CHILD_PRIVATE_PAIR"))
	}
	t.Setenv("HOME", parentHome)
	t.Setenv("COMMANDEM_HOME", parentSupport)
	if support.Dir() != parentSupport || os.Getenv("HOME") != parentHome {
		fail(fmt.Errorf("INVALID_ADDED_CHILD_SUPPORT_BINDING"))
	}
	project, err := os.ReadFile("fixture-project")
	if err != nil {
		fail(err)
	}
	name := string(project)
	if err := os.WriteFile(filepath.Join(os.Getenv("COMMANDEM_TEST_AGENT_LOG"), name), []byte(strings.Join(os.Args, "\n")), 0600); err != nil {
		fail(err)
	}
	if name == "original" {
		st := swarm.Open()
		records, err := st.List()
		if err != nil || len(records) != 1 {
			fail(fmt.Errorf("expected one live swarm: %v (%d records)", err, len(records)))
		}
		if err := st.Update(records[0].ID, func(s *swarm.Swarm) error {
			_, err := s.AddWorker(swarm.Worker{Project: "added", Task: "added task", Agent: "claude", Model: "opus", Effort: "high", Verify: os.Getenv("COMMANDEM_TEST_ADDED_VERIFY")}, "fixture", time.Now())
			if err != nil {
				return err
			}
			if os.Getenv("COMMANDEM_TEST_ADDED_STOP") == "1" {
				s.RequestStop("fixture", time.Now())
			}
			return nil
		}); err != nil {
			fail(err)
		}
	}
	if err := json.NewEncoder(os.Stdout).Encode(map[string]any{"type": "result", "subtype": "success", "result": "AUTOPILOT_DONE", "session_id": "fixture-" + name, "total_cost_usd": 0.125}); err != nil {
		fail(err)
	}
}

func runAddedWorkerFixture(t *testing.T, stop, reject bool) ([]orchestrate.SubResult, *swarm.Swarm, []*agents.AgentRun) {
	t.Helper()
	root := ownedChildFixtureRoot(t)
	for _, name := range []string{"home", "support"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_TEST_ADDED_HOME", os.Getenv("COMMANDEM_HOME"))
	t.Setenv("COMMANDEM_TEST_ADDED_PARENT_HOME", os.Getenv("HOME"))
	for _, key := range []string{"COMMANDEM_WORKSPACE", "COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "COMMANDEM_EGRESS_SANDBOX", "COMMANDEM_SANDBOX_WRITABLE"} {
		t.Setenv(key, "")
	}
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	logDir := t.TempDir()
	t.Setenv("COMMANDEM_TEST_AGENT_LOG", logDir)
	t.Setenv("COMMANDEM_TEST_ADDED_AGENT", "1")
	t.Setenv("COMMANDEM_TEST_ADDED_STOP", map[bool]string{false: "0", true: "1"}[stop])
	gate := `test "$(cat fixture-project)" = added && printf applied > "$COMMANDEM_TEST_AGENT_LOG/gate"`
	if reject {
		gate += "; exit 1"
	}
	t.Setenv("COMMANDEM_TEST_ADDED_VERIFY", gate)
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	fake := filepath.Join(t.TempDir(), "claude-fixture")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\nexec "+quote(bin)+" -test.run='^TestSwarmAddedWorkerAgentProcess$' -- \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	project := func(name string) registry.ProjectConfig {
		dir := t.TempDir()
		git := func(args ...string) {
			t.Helper()
			c := exec.Command("git", append([]string{"-C", dir}, args...)...)
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		git("init", "-q")
		if err := os.WriteFile(filepath.Join(dir, "fixture-project"), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
		git("add", "fixture-project")
		git("-c", "user.name=fixture", "-c", "user.email=fixture@users.noreply.github.com", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture")
		p := registry.ProjectConfig{Name: name, WorkingDir: dir}
		if _, err := registry.Register(p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	original, added := project("original"), project("added")
	assignments := []projectAssignment{{proj: original, task: "original task"}}
	if stop {
		assignments = append(assignments, projectAssignment{proj: original, task: "queued task"})
	}
	spec := newSwarmSpec(swarm.OriginConduct, "fixture", "", "fixture goal")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	results, err := runAcrossProjects(ctx, assignments, acrossRunOpts{swarm: spec, agent: "claude", model: "sonnet", effort: "low", fanout: 1, maxTurns: 1, maxBudget: 1, kind: "conduct", branchTag: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || results[0].Reason != "sentinel" {
		t.Fatalf("first fake turn did not complete: %+v", results)
	}
	record, err := swarm.Open().Load(spec.swarmIDOf())
	if err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	argv, agentErr := os.ReadFile(filepath.Join(logDir, "added"))
	gateLog, gateErr := os.ReadFile(filepath.Join(logDir, "gate"))
	if stop {
		if !os.IsNotExist(agentErr) || !os.IsNotExist(gateErr) {
			t.Fatalf("stopped worker ran: agent=%v gate=%v", agentErr, gateErr)
		}
	} else {
		if agentErr != nil || !strings.Contains(string(argv), "--model\nopus\n") || !strings.Contains(string(argv), "--effort\nhigh\n") {
			t.Fatalf("added binding not delivered: %s (%v)", argv, agentErr)
		}
		if gateErr != nil || string(gateLog) != "applied" {
			t.Fatalf("added verify not executed in added project: %s (%v)", gateLog, gateErr)
		}
		if len(results) < 2 || results[1].WorkingDir != added.WorkingDir {
			t.Fatalf("registry project directory not resolved: %+v", results)
		}
	}
	return results, record, store.ListRuns()
}

func TestRunAcrossProjectsStopPreventsAddedWorker(t *testing.T) {
	results, record, runs := runAddedWorkerFixture(t, true, false)
	if record.StopRequested == nil || len(record.Workers) != 3 || len(runs) != 1 {
		t.Fatalf("stop fixture: swarm=%+v runs=%+v", record, runs)
	}
	// The queued original worker proves ShouldStop is wired as well as Next's
	// own stop check: neither queued nor newly added work may launch.
	if len(results) != 2 || !results[1].Skipped || results[1].RunID != "" {
		t.Fatalf("stop did not prevent queued launch: %+v", results)
	}
	for _, worker := range record.Workers[1:] {
		if worker.State != swarm.WorkerPending || worker.RunID != "" {
			t.Fatalf("worker launched after stop: %+v", worker)
		}
	}
}
