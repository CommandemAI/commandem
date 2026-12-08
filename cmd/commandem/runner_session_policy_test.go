package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/policy"
)

type runnerSessionPolicyFixture struct{ launched bool }

func (*runnerSessionPolicyFixture) Name() string { return "session-policy-fixture" }

func (f *runnerSessionPolicyFixture) Command(ctx context.Context, _, _, _, _, _, _ string) *exec.Cmd {
	f.launched = true
	return exec.CommandContext(ctx, "/usr/bin/true")
}

func (*runnerSessionPolicyFixture) MapEvent([]byte, time.Time) ([]agents.ChatEvent, string) {
	return nil, ""
}

func TestRunnerKeepsRunEntryPolicyAcrossPlanAndExecute(t *testing.T) {
	roleFixture(t, "")
	if err := os.WriteFile(policy.GlobalPath(), []byte("deny = ["), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "runner-session-policy", Project: "role-fixture", Task: "fixture",
		Phase: agents.Planning, Mode: "default", Unattended: true}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	fixture := &runnerSessionPolicyFixture{}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "fixture plan", 0, os.WriteFile(policy.GlobalPath(), nil, 0600)
	}
	var executed bool
	var executeErr error
	execute := func(ctx context.Context, dir, task, _, model, effort string, _ int) (string, string, float64, error) {
		executed = true
		out, session, cost, err := agents.UnattendedTurn(ctx, fixture, run.Project, dir, model, effort, task, "")
		executeErr = err
		return out, session, cost, err
	}
	runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "", plan, execute)
	if !executed {
		t.Fatal("runner did not reach the execute callback")
	}
	if fixture.launched {
		t.Fatal("runner launched a fixture after repairing policy that was invalid at run entry")
	}
	if executeErr == nil || !strings.Contains(executeErr.Error(), "global policy was unreadable when this chat started") {
		t.Fatalf("expected the pinned invalid policy refusal, got %v", executeErr)
	}
}
