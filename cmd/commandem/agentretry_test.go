package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestRetryCommandStagesNewRunAndPreservesTerminalSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	source := &agents.AgentRun{
		RunID: "old", Project: "Commandem", Task: "Fix Monitor", Phase: agents.Failed,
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
		got.VerifyCmd != source.VerifyCmd || got.Task != source.Task {
		t.Fatalf("queued retry = %#v", got)
	}
}

func TestRetryRunFromPreservesDispatchContractWithoutReopeningSource(t *testing.T) {
	now := time.Date(2026, 9, 22, 17, 0, 0, 0, time.UTC)
	source := &agents.AgentRun{
		Agent: "codex", Role: "worker", RunID: "old", Project: "Commandem",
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
		retry.Model != source.Model || retry.Effort != source.Effort || retry.VerifyCmd != source.VerifyCmd {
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
