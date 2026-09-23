package main

import (
	"context"
	"errors"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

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
			run := &agents.AgentRun{RunID: "receipt-run", Project: "receipt-test", Task: "test", Phase: agents.Planning}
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
		})
	}
}
