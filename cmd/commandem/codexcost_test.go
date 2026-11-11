package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestReceiptRunCarriesCodexEstimate(t *testing.T) {
	r := receiptRunFrom(agents.Receipt{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000, OutTokens: 100_000})
	if r.CostUSD != nil {
		t.Fatal("reported cost must stay null")
	}
	if r.USD == nil || *r.USD < 2.99 || *r.USD > 3.01 {
		t.Fatalf("est: %+v", r.Result)
	}
	u := receiptRunFrom(agents.Receipt{Agent: "codex", Model: "gpt-zzz", InTokens: 10})
	if u.USD != nil || u.State != "unknown_model" {
		t.Fatalf("%+v", u.Result)
	}
}

func TestReceiptRowsAndEconomicsCarryEstimate(t *testing.T) {
	rs := []agents.Receipt{{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000}}
	rows := receiptRows(rs, nowUTC())
	if rows[0].USD == nil {
		t.Fatalf("row est missing: %+v", rows[0].Result)
	}
	e := receiptEconomics(rs)
	if e.CostReportedRuns != 0 || e.CostUnknownRuns != 1 || e.CostUSD != 0 {
		t.Fatalf("estimate must not count as reported: %+v", e)
	}
	if e.EstCostUSD == nil || e.EstRuns != 1 {
		t.Fatalf("econ est: %+v", e)
	}
}

func TestProviderAccountingCarriesCodexEstimate(t *testing.T) {
	// Pure helper: estimate over receipts that reported no dollar cost.
	usd, runs, unknown := estimateReceipts([]agents.Receipt{
		{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000},
		{Agent: "codex", Model: "gpt-zzz", InTokens: 5},
		{Agent: "codex", Model: "gpt-6-sol", CostUSD: 9, InTokens: 1_000_000},
	})
	if usd == nil || *usd != 2 || runs != 1 || unknown != 1 {
		t.Fatalf("%v %d %d", usd, runs, unknown)
	}
}

// Budget enforcement must never use the estimate: a capped Codex run is
// still refused even when its tokens and model make it perfectly priceable.
func TestCodexCapStillRefusedDespiteEstimate(t *testing.T) {
	run := &agents.AgentRun{MaxBudgetUSD: 1}
	err := validateRunBudgetRoute(run, "codex", nil)
	if err == nil || !strings.Contains(err.Error(), "not enforceable") {
		t.Fatalf("codex cap must be refused, got %v", err)
	}
	if got := strings.ToLower(err.Error()); !strings.Contains(got, "not tracked") {
		t.Fatalf("refusal should say cost is not tracked: %v", err)
	}
}
