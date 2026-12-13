package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/worktree"
)

// approveFixture registers a git-backed project and a fake claude that
// records its working directory and prompt, then edits a file there.
func approveFixture(t *testing.T) (projectDir, cwdLog, argsLog string) {
	t.Helper()
	projectDir = roleFixture(t, "")
	for _, args := range [][]string{
		{"init", "-q"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"},
		{"add", "."}, {"commit", "-qm", "init"},
	} {
		c := exec.Command("git", args...)
		c.Dir = projectDir
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	binDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(binDir, "ps"), []byte("#!/bin/sh\nprintf 'fixture-process-start\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
	t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
	t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
	cwdLog = filepath.Join(t.TempDir(), "cwd")
	argsLog = filepath.Join(t.TempDir(), "args")
	script := "#!/bin/sh\npwd -P > '" + cwdLog + "'\nprintf '%s\\n' \"$@\" > '" + argsLog + "'\n" +
		"echo changed > agent-output.txt\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"done\",\"session_id\":\"s1\",\"total_cost_usd\":0.01}'\n"
	bin := filepath.Join(binDir, "claude-fixture")
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	return projectDir, cwdLog, argsLog
}

// 2026-09-24: Approve & Execute from the app failed with "an agent (chat) is
// already running" because the owner's open chat on the project held its
// lock, and approval executed in that same directory. It also ran the bare
// task, so the reviewed plan never reached the executing agent. An approved
// run must execute in an isolated worktree, WITH the plan, even while a
// chat holds the project.
func TestApproveExecutesThePlanInAWorktreeWhileAChatHoldsTheProject(t *testing.T) {
	projectDir, cwdLog, argsLog := approveFixture(t)
	realProject, _ := filepath.EvalSymlinks(projectDir)
	release, err := agents.Acquire(projectDir, "role-fixture", "chat")
	if err != nil {
		t.Fatal(err)
	}
	defer release()

	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	exit := 0
	contract, err := (gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: 1, ID: "approve-gate", Title: "Approval gate",
		Project: "role-fixture", Goal: "Prove approved execution", Aggregation: gatecontract.AggregateAll,
		FailurePolicy: gatecontract.FailureStop, MutationPolicy: gatecontract.MutationPolicy{Change: []string{"**"}},
		Provenance: gatecontract.Provenance{Source: gatecontract.ProvenanceUserAuthored, Reviewed: true},
		Claims: []gatecontract.CompletionClaim{{ID: "output", Statement: "The approved worker produced output.",
			Evidence: []gatecontract.EvidenceRequirement{{ID: "file", Kind: gatecontract.EvidenceTest, Description: "Agent output exists"}},
			Checks: []gatecontract.GateCheck{{ID: "exists", Kind: gatecontract.CheckCommand, EvidenceIDs: []string{"file"},
				Command: "test -f agent-output.txt", WorkingDirectory: ".", TimeoutSeconds: 5,
				Expected: gatecontract.CheckExpectation{ExitCode: &exit}}}}},
	}).WithRevision()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "approve-wt-1", Project: "role-fixture", Task: "do the thing",
		Plan: "STEP ONE: the reviewed plan marker", Phase: agents.AwaitingApproval, Mode: "acceptEdits",
		GateContractID: contract.ID, GateContractRevision: contract.Revision, GateContract: &contract}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := executeRun(context.Background(), store, run, true); err != nil {
		t.Fatalf("execute: %v (run err %q)", err, run.Err)
	}
	cwd, _ := os.ReadFile(cwdLog)
	if got := strings.TrimSpace(string(cwd)); got == "" || got == realProject {
		t.Fatalf("agent ran in %q, want an isolated worktree (project %q)", got, realProject)
	}
	args, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(args), "STEP ONE: the reviewed plan marker") ||
		!strings.Contains(string(args), "APPROVED PLAN") {
		t.Fatalf("approved plan never reached the agent; args:\n%s", args)
	}
	if run.Phase != agents.Done || run.WorktreeBranch == "" {
		t.Fatalf("phase %q branch %q, want done with a review branch", run.Phase, run.WorktreeBranch)
	}
	receipts, err := agents.RecentReceipts(5)
	if err != nil || len(receipts) == 0 || receipts[0].Gate == nil || receipts[0].Gate.Status != gatecontract.ResultPassed {
		t.Fatalf("approved Gate receipt = %#v, err=%v", receipts, err)
	}
	if _, err := os.Stat(filepath.Join(projectDir, "agent-output.txt")); !os.IsNotExist(err) {
		t.Fatal("agent edited the project checkout instead of its worktree")
	}
}

// --in-place keeps the old behavior (and so still hits the lock).
func TestApproveInPlaceStillRespectsTheProjectLock(t *testing.T) {
	projectDir, _, _ := approveFixture(t)
	release, err := agents.Acquire(projectDir, "role-fixture", "chat")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "approve-inplace-1", Project: "role-fixture", Task: "t",
		Plan: "p", Phase: agents.AwaitingApproval, Mode: "acceptEdits"}
	_ = store.PutRun(run)
	if err := executeRun(context.Background(), store, run, false); err == nil ||
		!strings.Contains(err.Error(), "already running") {
		t.Fatalf("in-place execute beside a held lock: err = %v", err)
	}
}

func TestApproveResumesCheckpointedContextReviewBranch(t *testing.T) {
	projectDir, _, _ := approveFixture(t)
	checkpoint, err := worktree.Create(projectDir, "context-review", "fixture")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkpoint.Dir, "partial.txt"), []byte("source work\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if changed, err := checkpoint.Commit("checkpoint source work"); err != nil || !changed {
		t.Fatalf("checkpoint changed=%v err=%v", changed, err)
	}
	branch := checkpoint.Branch
	if err := checkpoint.Remove(); err != nil {
		t.Fatal(err)
	}

	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "approve-resume-context", Project: "role-fixture", Task: "continue",
		Plan: "preserve partial work", Phase: agents.AwaitingApproval, Mode: "acceptEdits", WorktreeBranch: branch,
		Agent: "claude", Model: "source", LimitFailover: []string{"model:fallback"}}
	binding := executionRole(runnerRole(*projectByName("role-fixture"), run, true))
	binding, err = bindStoredDispatchAccount(binding, run.Account)
	if err != nil {
		t.Fatal(err)
	}
	fallbacks, err := resolveLimitFallbacks(binding, run.LimitFailover)
	if err != nil || len(fallbacks) != 1 {
		t.Fatalf("fallbacks=%+v err=%v", fallbacks, err)
	}
	run.ContextReview = &agents.ContextReview{State: "resolved", Decision: agents.ContextDecisionTaskOnly,
		SourceIdentity: failoverIdentity(binding), DestinationIdentity: failoverIdentity(fallbacks[0]),
		SourceSessionID: "source-native"}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := executeRun(context.Background(), store, run, true); err != nil {
		t.Fatalf("execute resumed context branch: %v", err)
	}
	show := exec.Command("git", "-C", projectDir, "show", run.WorktreeBranch+":partial.txt")
	if output, err := show.CombinedOutput(); err != nil || string(output) != "source work\n" {
		t.Fatalf("resumed branch lost partial work: %q err=%v", output, err)
	}
}

func TestPlanExecutionTaskLabelsHonestly(t *testing.T) {
	if got := approvedPlanTask("task", ""); got != "task" {
		t.Fatalf("empty plan must leave the task unchanged: %q", got)
	}
	human := approvedPlanTask("task", "the plan")
	if !strings.Contains(human, "reviewed and approved by the owner") || !strings.Contains(human, "the plan") {
		t.Fatalf("human-approved: %q", human)
	}
	auto := planExecutionTask("task", "the plan", false)
	if strings.Contains(auto, "approved by the owner") || !strings.Contains(auto, "not human-reviewed") {
		t.Fatalf("auto-executed plan must not claim owner approval: %q", auto)
	}
}

// Seed run 1793828387 (2026-11-04): the owner's default_mode preference is
// "default", enqueue stored it, and approve forwarded it to a headless claude,
// which denied every Edit ("requested permissions ... haven't granted it").
// The run ended "agent made no changes". An approved run must execute with a
// permission mode that can write.
func TestApproveFromDefaultModePreferenceCanEdit(t *testing.T) {
	_, _, argsLog := approveFixture(t)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "approve-default-1", Project: "role-fixture", Task: "edit it",
		Plan: "the plan", Phase: agents.AwaitingApproval, Mode: "default"}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	if err := executeRun(context.Background(), store, run, true); err != nil {
		t.Fatalf("execute: %v", err)
	}
	args, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(args), "--permission-mode\nacceptEdits") {
		t.Fatalf("approved run did not execute in acceptEdits; args:\n%s", args)
	}
	if strings.Contains(string(args), "--permission-mode\ndefault") {
		t.Fatalf("approved run executed in prompt-for-everything default mode:\n%s", args)
	}
}

// The unattended runner (--auto-execute) has no per-run human, so a stored
// "default" keeps its meaning there: it reaches claude as default and cannot
// edit. Only the human-approved path upgrades it.
func TestRunnerAutoExecuteKeepsDefaultMode(t *testing.T) {
	skipUnlessDarwin(t, "the seatbelt sandbox-exec confinement (the product refuses unconfined agent runs and unconfined capture without it)")
	_, _, argsLog := approveFixture(t)
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "runner-default-1", Project: "role-fixture", Task: "edit it",
		Phase: agents.Planning, Mode: "default", Unattended: true}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	runnerExecuteClaimed(context.Background(), store, run, t.Logf, true, false, "")
	args, _ := os.ReadFile(argsLog)
	if !strings.Contains(string(args), "--permission-mode\ndefault") {
		t.Fatalf("runner changed the stored default mode; args:\n%s", args)
	}
	if strings.Contains(string(args), "--permission-mode\nacceptEdits") {
		t.Fatalf("runner silently widened default to acceptEdits:\n%s", args)
	}
}
