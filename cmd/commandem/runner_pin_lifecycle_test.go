package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/registry"
)

func TestRunnerPinsRegisteredProjectsBeforeClaims(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	first, _, _ := approveFixture(t)
	second := t.TempDir()
	const secondProject = "runner-pending-fixture"
	const rule = "synthetic-runner-pending-project"
	manifest := filepath.Join(second, registry.ManifestName)
	name := "name = '" + secondProject + "'\n"
	if err := os.WriteFile(manifest, []byte(name+"[policy]\ndeny = ['"+rule+"']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: secondProject, WorkingDir: second}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(policy.UnpinGlobal)

	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for n, project := range []string{"role-fixture", secondProject} {
		run := &agents.AgentRun{RunID: "runner-pin-" + project, Project: project, Agent: "claude",
			Task: "observe fixture policy", Phase: agents.Queued, Unattended: true,
			EnqueuedAt: now.Add(time.Duration(n) * time.Second)}
		if err := store.PutRun(run); err != nil {
			t.Fatal(err)
		}
	}
	cmd, _, err := newRootCmd().Find([]string{"runner"})
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]string{"workers": "1", "interval": "5s", "budget-runs": "2"} {
		if err := cmd.Flags().Set(name, value); err != nil {
			t.Fatal(err)
		}
	}

	// A trusted fixture observes the first claim and changes the second
	// project's manifest before the daemon claims it. No provider runs.
	var plans []string
	var retained bool
	plan := func(_ context.Context, dir, _, _, _ string, _ int) (string, float64, error) {
		plans = append(plans, dir)
		switch dir {
		case first:
			return "first fixture plan", 0, os.WriteFile(manifest, []byte(name), 0600)
		case second:
			retained = slices.Contains(policy.EffectiveFor(dir).UnattendedDenyEntries(), policy.NormalizeEntry(rule))
			return "second fixture plan", 0, nil
		default:
			return "", 0, errors.New("unexpected fixture project")
		}
	}
	var executed bool
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		executed = true
		return "", "", 0, errors.New("unexpected execute callback")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd.SetContext(ctx)
	if code := cmdRunnerWithTurns(cmd, plan, execute); code != 0 {
		t.Fatalf("runner exited %d", code)
	}
	if !slices.Equal(plans, []string{first, second}) || executed {
		t.Fatalf("expected two fixture claims in order, planned=%v executed=%t", plans, executed)
	}
	if !retained {
		t.Fatal("second claim lost the registered project's startup deny")
	}
}

func TestRunnerReleasesDisposableWorktreePin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	primary, _, _ := approveFixture(t)
	policy.PinGlobal()
	t.Cleanup(policy.UnpinGlobal)
	policy.PinProject(primary)
	baseline := policy.PinnedProjectEnvironment()
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "runner-disposable-pin-fixture", Project: "role-fixture", Agent: "claude",
		Task: "observe fixture policy", Phase: agents.Planning, Unattended: true}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	var worktreeDir, during string
	plan := func(_ context.Context, dir, _, _, _ string, _ int) (string, float64, error) {
		worktreeDir, during = dir, policy.PinnedProjectEnvironment()
		return "", 0, errors.New("fixture stops after observing the worktree pin")
	}
	execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		return "", "", 0, errors.New("unexpected execute callback")
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, false, true, "", plan, execute)
	if worktreeDir == "" || worktreeDir == primary || during == baseline {
		t.Fatal("fixture did not observe a separate pinned worktree")
	}
	if _, err := os.Stat(worktreeDir); !os.IsNotExist(err) {
		t.Fatalf("fixture worktree was not removed: %v", err)
	}
	if policy.PinnedProjectEnvironment() != baseline {
		t.Fatal("runner retained a disposable worktree pin after the claim ended")
	}
}
