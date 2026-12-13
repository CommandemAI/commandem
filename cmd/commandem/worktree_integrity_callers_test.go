package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// A run that tampers with its worktree's git plumbing must be recorded FAILED
// with a plain reason by every caller family, never as done (audit C1 follow-up).
const tamperScript = "#!/bin/sh\n" +
	"gd=$(sed 's/^gitdir: //' .git)\n" +
	"echo 'ref: refs/heads/somewhere-else' > \"$gd/HEAD\"\n" +
	"echo changed > agent-output.txt\n" +
	"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"done AUTOPILOT_DONE\",\"session_id\":\"s1\",\"total_cost_usd\":0.01}'\n"

func tamperingClaude(t *testing.T) {
	t.Helper()
	bin := os.Getenv("COMMANDEM_CLAUDE_BIN")
	if err := os.WriteFile(bin, []byte(tamperScript), 0o700); err != nil {
		t.Fatal(err)
	}
}

func requireIntegrityFailure(t *testing.T, run *agents.AgentRun) {
	t.Helper()
	if run.Phase != agents.Failed || run.Reason != "worktree-integrity" ||
		!strings.Contains(run.Err, "kept in") || !strings.Contains(run.Err, "nothing was merged") {
		t.Fatalf("a tampered run must be failed with a plain reason: phase=%q reason=%q err=%q", run.Phase, run.Reason, run.Err)
	}
}

func TestApproveRunTamperedWorktreeIsFailedNotDone(t *testing.T) {
	approveFixture(t)
	tamperingClaude(t)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "integrity-approve", Project: "role-fixture", Task: "t", Plan: "p",
		Phase: agents.AwaitingApproval, Mode: "acceptEdits"}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := executeRun(context.Background(), store, run, true); err == nil {
		t.Fatal("a tampered approved run must return an error")
	}
	requireIntegrityFailure(t, run)
}

func TestRunnerTamperedWorktreeIsFailedNotDone(t *testing.T) {
	approveFixture(t)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "integrity-runner", Project: "role-fixture", Task: "t", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "p", 0, nil
	}
	execute := func(_ context.Context, dir, _, _, _, _ string, _ int) (string, string, float64, error) {
		b, _ := os.ReadFile(filepath.Join(dir, ".git"))
		gd := strings.TrimSpace(strings.TrimPrefix(string(b), "gitdir:"))
		_ = os.WriteFile(filepath.Join(gd, "HEAD"), []byte("ref: refs/heads/somewhere-else\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "agent-output.txt"), []byte("x\n"), 0o644)
		return "o", "s", 0, nil
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, true, "true", plan, execute)
	requireIntegrityFailure(t, run)
}

func TestAutopilotTamperedWorktreeIsAnErrorRun(t *testing.T) {
	approveFixture(t)
	tamperingClaude(t)
	code, out := execVerb(t, "autopilot", "--worktree", "--yes", "--max-turns", "1", "role-fixture", "do it")
	if code == 0 || !strings.Contains(out, "nothing was merged") {
		t.Fatalf("a tampered autopilot run must fail loudly, code=%d out=%s", code, out)
	}
	receipts, _ := agents.RecentReceipts(5)
	if len(receipts) == 0 || receipts[0].Reason != "error" {
		t.Fatalf("receipt must record the failure, got %+v", receipts)
	}
}

func TestFanoutWorkerTamperedWorktreeIsFailedNotDone(t *testing.T) {
	approveFixture(t)
	tamperingClaude(t)
	code, oout := execVerb(t, "orchestrate", "role-fixture", "--task", "one", "--task", "two", "--execute", "--yes", "--force", "--json")
	t.Logf("orchestrate exit %d: %s", code, oout)
	ro, err := agents.LoadStoreReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	var failed int
	for _, r := range ro.ListRuns() {
		if r.Project != "role-fixture" {
			continue
		}
		if r.Phase == agents.Done {
			t.Fatalf("a tampered fan-out worker was recorded done: %+v", r)
		}
		if r.Phase == agents.Failed && strings.Contains(r.Err, "nothing was merged") {
			failed++
		}
	}
	if failed == 0 {
		t.Fatalf("no fan-out worker was recorded failed with the integrity reason: %+v", ro.ListRuns())
	}
}

// runAcrossProjects (orchestrate --goal, conduct, swarm, op) is a separate
// worker from the single-project fan-out; it needs its own proof.
func TestAcrossProjectsWorkerTamperedWorktreeIsFailedNotDone(t *testing.T) {
	approveFixture(t)
	tamperingClaude(t)
	code, out := execVerb(t, "orchestrate", "--goal", "do it", "--projects", "role-fixture", "--execute", "--yes", "--force", "--json")
	t.Logf("orchestrate exit %d: %s", code, out)
	ro, err := agents.LoadStoreReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, r := range ro.ListRuns() {
		if r.Project != "role-fixture" {
			continue
		}
		if r.Phase == agents.Done {
			t.Fatalf("a tampered cross-project worker was recorded done: %+v", r)
		}
		if r.Phase == agents.Failed && strings.Contains(r.Err, "nothing was merged") {
			failed++
		}
	}
	if failed == 0 {
		t.Fatalf("no cross-project worker was recorded failed with the integrity reason")
	}
}

// S-b: `ask --worktree` in a write mode is the seventh caller; it printed the
// commit error, set the phase Executed and exited 0.
func TestAskWorktreeWriteModeFailsOnAnIntegrityFailure(t *testing.T) {
	approveFixture(t)
	tamperingClaude(t)
	code, out := execVerb(t, "ask", "--mode", "acceptEdits", "--worktree", "--force", "role-fixture", "do it")
	if code == 0 || !strings.Contains(out, "nothing was merged") {
		t.Fatalf("a tampered ask --worktree run must fail loudly, code=%d out=%s", code, out)
	}
	store, _ := agents.LoadStore()
	if st := store.Get("role-fixture"); st == nil || st.Phase != agents.Failed {
		t.Fatalf("the task must be recorded Failed, got %+v", st)
	}
}

// S-c at the caller: approve resuming a checkpointed branch refuses when the
// branch is not at the tip Commandem recorded on the run.
func TestApproveRefusesToResumeABranchMovedSinceItsRecordedTip(t *testing.T) {
	projectDir, _, _ := approveFixture(t)
	cp, err := worktree.Create(projectDir, "context-review", "sc")
	if err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cp.Dir, "partial.txt"), []byte("work\n"), 0o644)
	if _, err := cp.Commit("checkpoint"); err != nil {
		t.Fatal(err)
	}
	branch, base := cp.Branch, cp.Base()
	_ = cp.Remove()
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "resume-moved", Project: "role-fixture", Task: "continue", Plan: "p",
		Phase: agents.AwaitingApproval, Mode: "acceptEdits", WorktreeBranch: branch, Agent: "claude",
		RunLinks: agents.RunLinks{WorktreeTip: base}} // stale: the branch has moved past its base
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	err = executeRun(context.Background(), store, run, true)
	if err == nil || !strings.Contains(err.Error(), "recorded") {
		t.Fatalf("resuming a moved branch must be refused, got %v", err)
	}
}

// S-e: a capture that fails (an LFS-style required filter that cannot run)
// must fail the run with a plain reason, not leave it Done with no branch.
func failingCaptureFilter(t *testing.T, projectDir string) {
	t.Helper() // kept for callers; the failure is now induced in the run's own output
}

func TestRunnerFailsTheRunWhenTheCaptureFails(t *testing.T) {
	skipUnlessDarwin(t, "seatbelt-confined capture")
	projectDir, _, _ := approveFixture(t)
	failingCaptureFilter(t, projectDir)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "capfail-runner", Project: "role-fixture", Task: "t", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "p", 0, nil
	}
	execute := func(_ context.Context, dir, _, _, _, _ string, _ int) (string, string, float64, error) {
		// The confined capture has a minimal env, so an owner-global filter no
		// longer reaches it; a changed .gitmodules is refused by the validator.
		_ = os.WriteFile(filepath.Join(dir, ".gitmodules"), []byte("[submodule \"x\"]\n\tpath = x\n\turl = https://example.invalid/x\n"), 0o644)
		return "o", "s", 0, nil
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, true, "true", plan, execute)
	if run.Phase != agents.Failed || !strings.Contains(run.Err, "capture failed") {
		t.Fatalf("a failed capture must fail the run, got phase=%q reason=%q err=%q", run.Phase, run.Reason, run.Err)
	}
}

// Audit blocker 3: an agent's nested repository is not captured; that must not
// vanish with the worktree and read Done. The run is failed-for-review with the
// paths on its record and receipt, and the worktree (with the work) is kept.
func TestRunnerKeepsTheWorktreeAndRecordsNestedRepositoriesNotCaptured(t *testing.T) {
	skipUnlessDarwin(t, "seatbelt-confined capture")
	approveFixture(t)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "notcap-runner", Project: "role-fixture", Task: "t", Phase: agents.Planning}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "p", 0, nil
	}
	var treeDir string
	execute := func(_ context.Context, dir, _, _, _, _ string, _ int) (string, string, float64, error) {
		treeDir = dir
		_ = os.MkdirAll(filepath.Join(dir, "pkg"), 0o755)
		for _, a := range [][]string{{"init", "-q"}, {"-c", "user.name=a", "-c", "user.email=a@a", "commit", "-q", "--allow-empty", "-m", "inner"}} {
			c := exec.Command("git", append([]string{"-C", filepath.Join(dir, "pkg")}, a...)...)
			if out, err := c.CombinedOutput(); err != nil {
				t.Errorf("git %v: %v %s", a, err, out)
			}
		}
		_ = os.WriteFile(filepath.Join(dir, "pkg", "work.txt"), []byte("the agent's work\n"), 0o644)
		_ = os.WriteFile(filepath.Join(dir, "ok.txt"), []byte("ok\n"), 0o644)
		return "o", "s", 0, nil
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, true, "true", plan, execute)
	// The temporary no-child capture policy refuses nested Git status before
	// it can produce a NotCaptured projection. This is a failed capture, never
	// Done or an invented list of successfully inspected nested paths.
	if run.Phase == agents.Failed && run.Reason == "worktree-integrity" &&
		strings.Contains(run.Err, `git diff-files while inspecting submodules requires the helper "status"`) {
		if !strings.Contains(run.Err, "worktree kept") || !strings.Contains(run.Err, "by hand") {
			t.Fatalf("capture refusal must explain retention and manual recovery: %q", run.Err)
		}
		for path, want := range map[string]string{"pkg/work.txt": "the agent's work\n", "ok.txt": "ok\n"} {
			got, err := os.ReadFile(filepath.Join(treeDir, path))
			if err != nil || string(got) != want {
				t.Fatalf("refused capture must preserve %s: %q, %v", path, got, err)
			}
		}
		if len(run.NotCaptured) != 0 {
			t.Fatalf("refused capture must not invent inspected paths: %v", run.NotCaptured)
		}
		rs, err := agents.RecentReceipts(3)
		if err != nil || len(rs) == 0 || rs[len(rs)-1].Reason != "worktree-integrity" || len(rs[len(rs)-1].NotCaptured) != 0 {
			t.Fatalf("receipt must retain the actual capture refusal: %+v, %v", rs, err)
		}
		return
	}
	if run.Phase != agents.Failed || !strings.Contains(run.Err, "not captured") {
		t.Fatalf("content not captured must not read Done: phase=%q reason=%q err=%q", run.Phase, run.Reason, run.Err)
	}
	if len(run.NotCaptured) != 1 || run.NotCaptured[0] != "pkg" {
		t.Fatalf("the run record must list the nested repository, got %v", run.NotCaptured)
	}
	if _, err := os.Stat(filepath.Join(treeDir, "pkg", "work.txt")); err != nil {
		t.Fatalf("the agent's nested work must survive in the kept worktree: %v", err)
	}
	if rs, _ := agents.RecentReceipts(3); len(rs) == 0 || len(rs[len(rs)-1].NotCaptured) != 1 {
		t.Fatalf("the receipt must carry what was not captured: %+v", rs)
	}
}
