package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestRunnerRetainsPrimaryPolicyAcrossSessionRecoveryAndWorktreeBinding(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	primary, _, _ := approveFixture(t)
	manifest := filepath.Join(primary, registry.ManifestName)
	original, err := os.ReadFile(manifest)
	if err != nil {
		t.Fatal(err)
	}
	const rule = "synthetic-runner-primary-policy"
	withDeny := append(slices.Clone(original), []byte("\n[policy]\ndeny = ['"+rule+"']\n")...)
	if err := os.WriteFile(manifest, withDeny, 0600); err != nil {
		t.Fatal(err)
	}
	policy.PinGlobal()
	t.Cleanup(policy.UnpinGlobal)

	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{
		RunID:      "runner-primary-policy-fixture",
		Project:    "role-fixture",
		Agent:      "claude",
		Task:       "observe fixture policy",
		Phase:      agents.Planning,
		Mode:       "default",
		Unattended: true,
		SessionID:  "96595e66-738f-4c5d-a85c-15ab2d59f6ee",
	}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}

	// This log comes after project resolution but before worktree creation.
	// Only the test harness changes the policy. No provider receives the task.
	var rewrites int
	var rewriteErr error
	logf := func(format string, args ...any) {
		if format == "run %s: queued %s session %s is unavailable for the selected Profile and project path; restarting from the durable task" {
			rewrites++
			rewriteErr = os.WriteFile(manifest, original, 0600)
		}
		t.Logf(format, args...)
	}

	var observedDir string
	var liveDeny, effectiveDeny bool
	var policyErr error
	plan := func(_ context.Context, dir, _, _, _ string, _ int) (string, float64, error) {
		observedDir = dir
		liveDeny = slices.Contains(policy.LoadProject(dir).Deny, rule)
		effective := policy.EffectiveFor(dir)
		policyErr = effective.ReadError()
		effectiveDeny = slices.Contains(effective.UnattendedDenyEntries(), policy.NormalizeEntry(rule))
		return "", 0, errors.New("fixture stops after observing the plan boundary")
	}
	var executed bool
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		executed = true
		return "", "", 0, errors.New("unexpected execute callback")
	}

	runnerExecuteClaimedWithTurns(context.Background(), store, run, logf, true, true, "", plan, execute)
	if rewrites != 1 || rewriteErr != nil {
		t.Fatalf("expected one policy rewrite at session recovery, got %d: %v", rewrites, rewriteErr)
	}
	if observedDir == "" || observedDir == primary || run.StartCommit == "" {
		t.Fatalf("plan did not observe a separate worktree, directory=%q start_commit=%q", observedDir, run.StartCommit)
	}
	if policyErr != nil || liveDeny || executed {
		t.Fatalf("invalid fixture observations: policy_error=%v worktree_rule_present=%t execute_called=%t", policyErr, liveDeny, executed)
	}
	if !effectiveDeny {
		t.Fatal("runner worktree lost the primary deny from before session recovery")
	}
}
