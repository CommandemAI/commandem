package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// fakeEngineBin puts a recording stand-in for an engine CLI first on PATH.
// It never emits a real stream; the tests that use it assert it is NEVER run.
func fakeEngineBin(t *testing.T, names ...string) (invoked func() bool) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(t.TempDir(), "invoked")
	for _, n := range names {
		script := "#!/bin/sh\necho \"" + n + " $*\" >> '" + log + "'\nexit 1\n"
		if err := os.WriteFile(filepath.Join(dir, n), []byte(script), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() bool { _, err := os.Stat(log); return err == nil }
}

func gitInitFixture(t *testing.T, dir string) {
	t.Helper()
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"},
		{"add", "."}, {"commit", "-qm", "init"},
	} {
		c := exec.Command("git", args...)
		c.Dir = dir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
}

func TestAdmitEngineRefusesToollessLocalOnEveryExecuteSurface(t *testing.T) {
	for _, surface := range []engineSurface{engineSurfaceRunner, engineSurfaceApprove, engineSurfaceFanout} {
		_, err := admitEngine(engineAdmission{Agent: "local", Surface: surface, Phase: engineExecute, Verify: "true"})
		if err == nil || !strings.Contains(err.Error(), "offer the model no tools") {
			t.Fatalf("%s: local execute admitted or wrong refusal: %v", surface, err)
		}
	}
	// A prose plan from a tool-less engine is a legitimate output.
	if _, err := admitEngine(engineAdmission{Agent: "local", Surface: engineSurfaceRunner, Phase: enginePlan}); err != nil {
		t.Fatalf("local plan refused: %v", err)
	}
	// Claude is never gated by the non-Claude verify floor.
	if _, err := admitEngine(engineAdmission{Agent: "claude", Surface: engineSurfaceFanout, Phase: engineExecute}); err != nil {
		t.Fatalf("claude refused: %v", err)
	}
}

func TestRunnerRefusesLocalExecuteBeforeAnyTurn(t *testing.T) {
	roleFixture(t, "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "local-runner", Project: "role-fixture", Task: "t", Agent: "local", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "p", 0, nil
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		return "o", "s", 0, nil
	}
	if runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "true", plan, execute) {
		t.Fatal("tool-less local execute was accounted as a success")
	}
	if run.Phase != agents.Failed || !strings.Contains(run.Err, "offer the model no tools") {
		t.Fatalf("phase %q err %q, want failed with the tool-less refusal", run.Phase, run.Err)
	}
}

func TestApproveRefusesLocalBeforeCreatingAWorktree(t *testing.T) {
	projectDir, _, _ := approveFixture(t)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "local-approve", Project: "role-fixture", Task: "t", Agent: "local",
		Plan: "plan", Phase: agents.AwaitingApproval, Mode: "acceptEdits", VerifyCmd: "true"}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	err = executeRun(context.Background(), store, run, true)
	if err == nil || !strings.Contains(run.Err, "offer the model no tools") {
		t.Fatalf("err %v run.Err %q, want the tool-less refusal", err, run.Err)
	}
	out, _ := exec.Command("git", "-C", projectDir, "worktree", "list").Output()
	if n := strings.Count(strings.TrimSpace(string(out)), "\n"); n != 0 {
		t.Fatalf("refused approve left a worktree:\n%s", out)
	}
}

// The seam must not change what claude is asked to do: for each surface the
// fake claude's argv through newEngineTurn equals the argv of the direct
// agents.* call the surface used before the seam existed.
func TestEngineTurnClaudeArgvIsByteIdenticalToTheDirectCalls(t *testing.T) {
	projectDir, _, argsLog := approveFixture(t)
	ctx := context.Background()
	row := roleRow{Role: "worker", Agent: "claude", Model: "sonnet", Effort: "low"}
	readArgs := func() string {
		b, err := os.ReadFile(argsLog)
		if err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(argsLog)
		return string(b)
	}
	mk := func(surface engineSurface, phase enginePhase) *engineTurn {
		et, err := newEngineTurn(engineTurnSpec{Row: row, Project: "role-fixture", Surface: surface, Phase: phase}, "acceptEdits")
		if err != nil {
			t.Fatal(err)
		}
		return et
	}
	const task = "do the thing"
	type pair struct {
		name        string
		direct, via func()
	}
	for _, p := range []pair{
		{"plan",
			func() { _, _, _ = agents.PlanWithAccount(ctx, projectDir, task, "sonnet", "low", 0, "", "") },
			func() { _, _, _ = mk(engineSurfaceRunner, enginePlan).Plan(ctx, projectDir, task, "sonnet", "low", 0) }},
		{"execute",
			func() {
				_, _, _, _ = agents.ExecuteTurnWithAccount(ctx, projectDir, task, "acceptEdits", "sonnet", "low", 0, "", "")
			},
			func() {
				_, _, _, _ = mk(engineSurfaceRunner, engineExecute).Execute(ctx, projectDir, task, "acceptEdits", "sonnet", "low", "", 0)
			}},
		{"execute-resume",
			func() {
				_, _, _, _ = agents.RunTurnWithAccount(ctx, projectDir, task, "acceptEdits", "sonnet", "low", "sess-1", 0, false, nil, "", "")
			},
			func() {
				_, _, _, _ = mk(engineSurfaceRunner, engineExecute).Execute(ctx, projectDir, task, "acceptEdits", "sonnet", "low", "sess-1", 0)
			}},
		{"approved",
			func() {
				_, _, _, _ = agents.ExecuteTurnWithAccount(ctx, projectDir, task, agents.ApprovedExecuteMode("default"), "sonnet", "low", 0, "", "")
			},
			func() {
				_, _, _, _ = mk(engineSurfaceApprove, engineExecute).Approved(projectDir, "default", "low", 0)(ctx, task, "")
			}},
		{"fan-out",
			func() {
				_, _, _, _ = agents.RunTurnWithAccount(ctx, projectDir, task, "bypassPermissions", "sonnet", "low", "", 0, false, nil, "", "")
			},
			func() { _, _, _, _ = roleWorkerTurn(row, "role-fixture", projectDir, "", 0, false, nil)(ctx, task, "") }},
	} {
		p.direct()
		want := readArgs()
		p.via()
		got := readArgs()
		if want == "" || got != want {
			t.Errorf("%s: argv differs through the seam\nwant:\n%s\ngot:\n%s", p.name, want, got)
		}
	}
}

func TestFleetRunRecordsTheRealPostureNotBlanketBypass(t *testing.T) {
	roleFixture(t, "")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ agent, mode, enforced string }{
		{"claude", "bypassPermissions", "deny_list"},
		{"", "bypassPermissions", "deny_list"},
		{"codex", agents.UnattendedAgentMode, "agent_sandbox"},
		{"goose", agents.UnattendedAgentMode, "none"},
	} {
		r, err := registerFleetRun(store, "role-fixture", "t", acrossRunOpts{kind: "orchestrate", agent: tc.agent})
		if err != nil {
			t.Fatal(err)
		}
		if r.Mode != tc.mode || r.Posture == nil || r.Posture.ModeUsed != tc.mode || r.Posture.Enforcement != tc.enforced {
			t.Errorf("agent %q: mode %q posture %+v, want mode %q enforced %q", tc.agent, r.Mode, r.Posture, tc.mode, tc.enforced)
		}
	}
}

func TestRunnerStampsPostureBeforeTheFirstTurn(t *testing.T) {
	roleFixture(t, "")
	fakeEngineBin(t, "codex")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "posture-runner", Project: "role-fixture", Task: "t", Agent: "codex", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "p", 0, nil
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		return "o", "s", 0, nil
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "true", plan, execute)
	if run.Posture == nil || run.Posture.Engine != "codex" || run.Posture.ModeUsed != agents.UnattendedAgentMode || run.Posture.Enforcement != "agent_sandbox" {
		t.Fatalf("runner did not record the codex posture: %+v", run.Posture)
	}
}

func TestAdmitEngineD1D2(t *testing.T) {
	for _, engine := range []string{"goose", "antigravity"} {
		for _, surface := range []engineSurface{engineSurfaceRunner, engineSurfaceApprove, engineSurfaceFanout} {
			for _, phase := range []enginePhase{enginePlan, engineExecute} {
				_, err := admitEngine(engineAdmission{Agent: engine, Surface: surface, Phase: phase, Verify: "true"})
				if engine == "antigravity" && sandbox.Available() {
					if err != nil {
						t.Errorf("%s on %s phase %d: seatbelt admission refused (%v)", engine, surface, phase, err)
					}
					continue
				}
				if err == nil || !strings.Contains(err.Error(), "is refused in") {
					t.Errorf("%s on %s phase %d: not refused (%v)", engine, surface, phase, err)
				}
			}
		}
		// Squadron workers start an autopilot subprocess. Keep the same
		// seatbelt requirement on that entry point.
		_, err := admitEngine(engineAdmission{Agent: engine, Surface: engineSurfaceAutopilot, Phase: engineExecute, Verify: "true"})
		if engine == "antigravity" && !sandbox.Available() {
			if err == nil || !strings.Contains(err.Error(), "require macOS seatbelt") {
				t.Errorf("antigravity autopilot did not refuse without seatbelt: %v", err)
			}
		} else if err != nil {
			t.Errorf("%s on autopilot refused: %v", engine, err)
		}
	}
	// D1: a typed dollar cap on a cost-less engine is refused; claude is fine;
	// no cap asked for is fine.
	if _, err := admitEngine(engineAdmission{Agent: "codex", Surface: engineSurfaceFanout, Phase: engineExecute, Verify: "true", BudgetCapUSD: 2}); err == nil ||
		!strings.Contains(err.Error(), "--max-turns") {
		t.Errorf("codex dollar cap not refused with the turn-cap advice: %v", err)
	}
	if _, err := admitEngine(engineAdmission{Agent: "claude", Surface: engineSurfaceFanout, Phase: engineExecute, BudgetCapUSD: 2}); err != nil {
		t.Errorf("claude cap refused: %v", err)
	}
	if _, err := admitEngine(engineAdmission{Agent: "codex", Surface: engineSurfaceFanout, Phase: engineExecute, Verify: "true"}); err != nil {
		t.Errorf("codex with no cap refused: %v", err)
	}
}

func TestRunnerRefusesGooseBeforeAnyTurn(t *testing.T) {
	roleFixture(t, "")
	invoked := fakeEngineBin(t, "goose")
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "goose-runner", Project: "role-fixture", Task: "t", Agent: "goose", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "p", 0, nil
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		return "o", "s", 0, nil
	}
	if runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, false, false, "", plan, execute) {
		t.Fatal("goose plan was accounted as a success")
	}
	if run.Phase != agents.Failed || !strings.Contains(run.Err, "is refused in runner runs") || invoked() {
		t.Fatalf("phase %q err %q invoked=%v", run.Phase, run.Err, invoked())
	}
}
