package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/registry"
	claudesource "github.com/CommandemAI/commandem/internal/sources/claude"
)

func TestQueuedClaudeSessionAvailableIsProjectAndProfileScoped(t *testing.T) {
	configDir := t.TempDir()
	workingDir := t.TempDir()
	sessionDir := filepath.Join(configDir, "projects", claudesource.EncodePath(workingDir))
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessionDir, "resume-me.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !queuedClaudeSessionAvailable("claude", configDir, workingDir, "resume-me") {
		t.Fatal("expected the selected Profile's project-scoped session to be resumable")
	}
	if queuedClaudeSessionAvailable("codex", configDir, workingDir, "resume-me") ||
		queuedClaudeSessionAvailable("claude", configDir, t.TempDir(), "resume-me") ||
		queuedClaudeSessionAvailable("claude", t.TempDir(), workingDir, "resume-me") {
		t.Fatal("session availability escaped its provider, project, or Profile scope")
	}
}

func TestRunnerReceiptSessionID(t *testing.T) {
	for _, tc := range []struct {
		reason, verify string
		execErr        error
	}{
		{reason: "done"},
		{reason: "error", execErr: errors.New("turn failed after session init")},
		{reason: "verify-failed", verify: "exit 1"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			dir := t.TempDir()
			if _, err := registry.Register(registry.ProjectConfig{Name: "receipt-test", WorkingDir: dir}); err != nil {
				t.Fatal(err)
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := &agents.AgentRun{RunID: "receipt-run", Project: "receipt-test", Task: "test", Phase: agents.Planning, Effort: "high"}
			plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
				return "plan", 0, nil
			}
			execute := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
				return "output", "turn-session", 0.25, tc.execErr
			}
			if !runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, tc.verify, plan, execute) {
				t.Fatal("run not accounted")
			}
			receipts, err := agents.RecentReceipts(10)
			if err != nil {
				t.Fatal(err)
			}
			if len(receipts) != 1 {
				t.Fatalf("receipts = %d, want 1", len(receipts))
			}
			r := receipts[0]
			if r.SessionID != "turn-session" || r.RunID != run.RunID || r.Reason != tc.reason || r.CostUSD != 0.25 || r.Account != "default" {
				t.Fatalf("receipt lost turn metadata: %+v", r)
			}
			if r.Agent != run.Agent || r.Effort != "high" {
				t.Fatalf("receipt lost agent/effort metadata: %+v (run agent=%q effort=%q)", r, run.Agent, run.Effort)
			}
		})
	}
}

func TestRunnerReceiptCarriesEvaluatedGate(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	git := exec.Command("git", "init", "--quiet")
	git.Dir = dir
	if out, err := git.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v: %s", err, out)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "gate-receipt-test", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	contract := &gatecontract.GateContract{
		Format: gatecontract.ContractFormat, SchemaVersion: gatecontract.SchemaVersion,
		ID: "release", Revision: "rev-1", Project: "gate-receipt-test",
		Aggregation: gatecontract.AggregateAll,
		Claims: []gatecontract.CompletionClaim{{
			ID: "changed", Statement: "the worker produced a reviewable change",
			Checks: []gatecontract.GateCheck{{
				ID: "diff", Kind: gatecontract.CheckDiff,
				Expected: gatecontract.CheckExpectation{DiffState: gatecontract.DiffChanged},
			}},
		}},
	}
	run := &agents.AgentRun{RunID: "gate-receipt-run", Project: "gate-receipt-test", Task: "test", Phase: agents.Planning,
		GateContractID: contract.ID, GateContractRevision: contract.Revision, GateContract: contract}
	plan := func(context.Context, string, string, string, string, int) (string, float64, error) {
		return "plan", 0, nil
	}
	executeTurn := func(context.Context, string, string, string, string, string, int) (string, string, float64, error) {
		if err := os.WriteFile(dir+"/deliverable.txt", []byte("evidence\n"), 0o644); err != nil {
			return "", "", 0, err
		}
		return "output", "gate-session", 0.25, nil
	}
	if !runnerExecuteClaimedWithTurns(context.Background(), store, run, t.Logf, true, false, "", plan, executeTurn) {
		t.Fatal("run not accounted")
	}
	receipts, err := agents.RecentReceipts(10)
	if err != nil {
		t.Fatal(err)
	}
	if len(receipts) != 1 || receipts[0].Gate == nil {
		t.Fatalf("gate result missing from receipt: %+v", receipts)
	}
	if receipts[0].Gate.Status != gatecontract.ResultPassed || receipts[0].Gate.ContractRevision != "rev-1" {
		t.Fatalf("unexpected gate result: %+v", receipts[0].Gate)
	}
}
