package main

import (
	"context"
	"fmt"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/debrief"
	"testing"
)

func TestAuditRunnerReceiptIncludesPlanningCost(t *testing.T) {
	requireRunnerPlanSandbox(t)
	for _, capUSD := range []float64{0, 1} {
		t.Run(fmt.Sprint(capUSD), func(t *testing.T) {
			roleFixture(t, "")
			bin, _ := budgetFakeClaude(t, "0.4")
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			s, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			r := budgetRun(t, s, "audit-plan-cost", capUSD, 0, agents.Planning)
			if !runnerExecuteClaimed(context.Background(), s, r, t.Logf, true, false, "") {
				t.Fatal("run not accounted")
			}
			receipts, err := agents.RecentReceipts(0)
			if err != nil {
				t.Fatal(err)
			}
			var total float64
			for _, receipt := range receipts {
				if receipt.RunID == r.RunID {
					total += receipt.CostUSD
				}
			}
			if total < .799 || total > .801 {
				t.Fatalf("receipt costs total=%g, provider plan+execute=.8", total)
			}
			in, err := loadDebriefInputs(r.RunID)
			if err != nil {
				t.Fatal(err)
			}
			d := debrief.Build(*in)
			if d.Cost.USD < .799 || d.Cost.USD > .801 {
				t.Fatalf("debrief total=%g", d.Cost.USD)
			}
			facts := launchReceiptFacts(receipts)
			if len(facts) != 1 || facts[0].CostUSD < .799 || facts[0].CostUSD > .801 {
				t.Fatalf("launch facts=%+v", facts)
			}
		})
	}

}
