package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

func TestBuildReplayProjectsGateLimitAndReceiptWithoutNewStore(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 23, 12, 0, 0, 0, time.UTC)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "run-1", Project: "P", Task: "ship", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second), EndedAt: now.Add(2 * time.Second), LimitAction: "stop", LimitRuleSource: "project", LimitRuleRevision: "sha256:l", QuotaWindow: "seven_day"}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	gate := &gatecontract.GateResult{ContractID: "default", ContractRevision: "sha256:g", Status: gatecontract.ResultPassed, FinishedAt: now.Add(2 * time.Second), Claims: []gatecontract.ClaimResult{{ClaimID: "tests", Statement: "tests pass", Status: gatecontract.ResultPassed}}}
	if err := agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: "P", Task: "ship", Kind: "runner", Reason: "done", FinishedAt: now.Add(2 * time.Second), Gate: gate}); err != nil {
		t.Fatal(err)
	}
	got, err := buildReplay(nil, run.RunID, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, event := range got.Events {
		seen[event.Kind] = true
		if event.Grade != "observed" && event.Grade != "reconstructed" {
			t.Fatalf("invalid grade %q", event.Grade)
		}
	}
	for _, kind := range []string{"phase", "limit", "gate_claim", "receipt"} {
		if !seen[kind] {
			t.Fatalf("missing %s in %+v", kind, got.Events)
		}
	}
	if got.Gate == nil || got.Receipt == nil {
		t.Fatalf("joins missing: %+v", got)
	}
	foundLegacy := false
	for _, limit := range got.Limits {
		if limit.Code == "legacy_run_no_manifest" {
			foundLegacy = true
		}
	}
	if !foundLegacy {
		t.Fatal("legacy manifest limit missing")
	}
}

func TestBuildReplayBounded(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Now().UTC()
	store, _ := agents.LoadStore()
	run := &agents.AgentRun{RunID: "bounded", Project: "P", Task: "x", Phase: agents.Done, EnqueuedAt: now, StartedAt: now.Add(time.Second)}
	_ = store.PutRun(run)
	_ = agents.AppendReceipt(agents.Receipt{RunID: run.RunID, Project: "P", Task: "x", Kind: "runner", Reason: "done", FinishedAt: now.Add(2 * time.Second)})
	got, err := buildReplay(nil, run.RunID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Truncated || got.Dropped < 1 || len(got.Events) != 1 {
		t.Fatalf("bounds = truncated %t dropped %d events %d", got.Truncated, got.Dropped, len(got.Events))
	}
}
