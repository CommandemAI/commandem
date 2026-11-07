package main

import (
	"context"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
	"os"
	"strings"
	"testing"
)

func TestExecuteClaimRefusesNewlyUnreadableCapsBeforeSpawn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	_, _, args := approveFixture(t)
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	run := budgetRun(t, store, "claim-corrupt", 1, 0, agents.AwaitingApproval)
	if store.CapsError() != nil {
		t.Fatal(store.CapsError())
	}
	if err := os.WriteFile(support.Path("run_caps.json"), []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	err = executeRun(context.Background(), store, run, false)
	if err == nil || !strings.Contains(err.Error(), "caps") {
		t.Errorf("fresh caps failure ignored: %v", err)
	}
	if raw, _ := os.ReadFile(args); len(raw) > 0 {
		t.Errorf("provider spawned before fresh guard: %s", raw)
	}
	fresh, _ := agents.LoadStore()
	if got := fresh.GetRun(run.RunID); got == nil || got.Phase != agents.AwaitingApproval {
		t.Errorf("refused claim changed phase: %+v", got)
	}
}

func TestExecuteClaimUsesFreshBudgetGuardsButReviewedPlan(t *testing.T) {
	for _, mode := range []string{"remaining", "unknown", "stricter-reviewed-cap"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			_, _, args := approveFixture(t)
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := budgetRun(t, store, "claim-fresh", 1, .4, agents.AwaitingApproval)
			stale := *run
			stale.MaxBudgetUSD = 0
			stale.SpentUSD = 0
			stale.Plan = "reviewed-plan-marker"
			if mode == "unknown" {
				run.UnreportedTurns = 1
			}
			if mode == "stricter-reviewed-cap" {
				stale.MaxBudgetUSD = .2
			}
			run.Plan = "unreviewed-replacement"
			if err := store.PutRun(run); err != nil {
				t.Fatal(err)
			}
			err = executeRun(context.Background(), store, &stale, false)
			raw, _ := os.ReadFile(args)
			if mode != "remaining" {
				if len(raw) > 0 {
					t.Errorf("fresh/stricter guard lost: %s", raw)
				}
				if err == nil {
					t.Error("guard did not refuse")
				}
				return
			}
			if !strings.Contains(string(raw), "--max-budget-usd\n0.6") {
				t.Errorf("fresh remaining allowance not delivered: %s err=%v", raw, err)
			}
			if !strings.Contains(string(raw), "reviewed-plan-marker") || strings.Contains(string(raw), "unreviewed-replacement") {
				t.Errorf("reviewed plan replaced: %s", raw)
			}
		})
	}
}
