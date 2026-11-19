package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestRetryCommandStagesNewRunAndPreservesTerminalSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	source := &agents.AgentRun{
		RunID: "old", Project: "Commandem", Task: "Fix Monitor", Phase: agents.Failed, OriginSignal: "run:original",
		Mode: "plan", VerifyCmd: "go test ./...", EnqueuedAt: time.Now().Add(-time.Hour),
		EndedAt: time.Now().Add(-time.Minute), Err: "exit 1",
	}
	if err := store.PutRun(source); err != nil {
		t.Fatal(err)
	}

	code, output := execVerb(t, "retry", "--run", "old", "--json")
	if code != 0 {
		t.Fatalf("retry exit %d: %s", code, output)
	}
	var result retryRunResult
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatalf("retry JSON: %v\n%s", err, output)
	}
	if result.SourceRunID != "old" || result.RunID == "" || result.Phase != "queued" {
		t.Fatalf("retry result = %#v", result)
	}

	reloaded, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := reloaded.GetRun("old"); got == nil || got.Phase != agents.Failed || got.Err != "exit 1" {
		t.Fatalf("terminal source changed: %#v", got)
	}
	if got := reloaded.GetRun(result.RunID); got == nil || got.Phase != agents.Queued ||
		got.VerifyCmd != source.VerifyCmd || got.Task != source.Task || got.OriginSignal != source.OriginSignal {
		t.Fatalf("queued retry = %#v", got)
	}
}

func TestRetryRunFromPreservesDispatchContractWithoutReopeningSource(t *testing.T) {
	now := time.Date(2026, 9, 22, 17, 0, 0, 0, time.UTC)
	source := &agents.AgentRun{
		Agent: "codex", Role: "worker", RunID: "old", Project: "Commandem",
		Account: "default", FallbackAccount: "backup", LimitAction: "failover",
		GateContractID: "release", GateContractRevision: "sha256:gate", GateContract: &gatecontract.GateContract{ID: "release"},
		Task: "Fix Monitor", Mode: "acceptEdits", Model: "gpt", Effort: "high",
		Phase: agents.Failed, Plan: "old plan", Err: "exit 1", PID: 42,
		StartedAt: now.Add(-time.Minute), EndedAt: now.Add(-time.Second),
		WorktreeBranch: "agent/old", VerifyCmd: "go test ./...",
	}

	retry, err := retryRunFrom(source, "new", now)
	if err != nil {
		t.Fatal(err)
	}
	if retry.RunID != "new" || retry.Project != source.Project || retry.Task != source.Task {
		t.Fatalf("retry identity = %#v", retry)
	}
	if retry.Agent != source.Agent || retry.Role != source.Role || retry.Mode != source.Mode ||
		retry.Model != source.Model || retry.Effort != source.Effort || retry.VerifyCmd != source.VerifyCmd ||
		retry.Account != source.Account || retry.FallbackAccount != source.FallbackAccount ||
		retry.GateContractRevision != source.GateContractRevision || retry.LimitAction != source.LimitAction {
		t.Fatalf("retry lost dispatch contract: %#v", retry)
	}
	if retry.Phase != agents.Queued || !retry.Unattended || !retry.EnqueuedAt.Equal(now) {
		t.Fatalf("retry lifecycle = %#v", retry)
	}
	if retry.Plan != "" || retry.Err != "" || retry.PID != 0 || !retry.StartedAt.IsZero() ||
		!retry.EndedAt.IsZero() || retry.WorktreeBranch != "" {
		t.Fatalf("retry inherited terminal execution state: %#v", retry)
	}
	if source.Phase != agents.Failed || source.RunID != "old" {
		t.Fatalf("source was mutated: %#v", source)
	}
}

func TestRetryCommandReroutesOnlyToExplicitExistingProfile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	if _, err := agentaccount.Add("codex", "alternate"); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	source := &agents.AgentRun{Agent: "codex", Account: "default", RunID: "quota-old", Project: "Commandem", Task: "Continue", Phase: agents.Failed, Reason: "quota_exhausted", EnqueuedAt: time.Now()}
	if err := store.PutRun(source); err != nil {
		t.Fatal(err)
	}
	code, output := execVerb(t, "retry", "--run", source.RunID, "--account", "alternate", "--json")
	if code != 0 {
		t.Fatalf("reroute exit %d: %s", code, output)
	}
	var result retryRunResult
	if err := json.Unmarshal([]byte(output), &result); err != nil {
		t.Fatal(err)
	}
	got := store.GetRun(result.RunID)
	if got == nil {
		reloaded, _ := agents.LoadStore()
		got = reloaded.GetRun(result.RunID)
	}
	if got == nil || got.Account != "alternate" || got.FailoverFrom != "default" || got.Phase != agents.Queued {
		t.Fatalf("rerouted retry = %+v", got)
	}
	if code, _ := execVerb(t, "retry", "--run", source.RunID, "--account", "default"); code == 0 {
		t.Fatal("source Profile should not be accepted as a reroute destination")
	}
	if code, _ := execVerb(t, "retry", "--run", source.RunID, "--account", "missing"); code == 0 {
		t.Fatal("unknown destination Profile should be refused")
	}
}

func TestRetryRunFromRejectsUnsafeSources(t *testing.T) {
	base := agents.AgentRun{RunID: "old", Project: "P", Task: "T", Phase: agents.Failed}
	tests := []struct {
		name string
		edit func(*agents.AgentRun)
		want string
	}{
		{"active", func(r *agents.AgentRun) { r.Phase = agents.Running }, "not failed or killed"},
		{"fleet", func(r *agents.AgentRun) { r.Node = "lab" }, "source node"},
		{"orchestration", func(r *agents.AgentRun) { r.Kind = "conduct" }, "original orchestration"},
		{"missing task", func(r *agents.AgentRun) { r.Task = "" }, "no project or task"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := base
			tc.edit(&r)
			_, err := retryRunFrom(&r, "new", time.Now())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want containing %q", err, tc.want)
			}
		})
	}
}
