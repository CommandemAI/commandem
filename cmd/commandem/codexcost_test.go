package main

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestReceiptRunCarriesCodexEstimate(t *testing.T) {
	r := receiptRunFrom(agents.Receipt{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000, InCachedTokens: i64(0), OutTokens: 100_000})
	if r.CostUSD != nil {
		t.Fatal("reported cost must stay null")
	}
	if r.USD == nil || *r.USD < 2.99 || *r.USD > 3.01 {
		t.Fatalf("est: %+v", r.Result)
	}
	ns := receiptRunFrom(agents.Receipt{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000, OutTokens: 10})
	if ns.USD != nil || ns.State != "cache_split_unknown" || ns.Label() != "no estimate (cache split not recorded)" {
		t.Fatalf("legacy receipt must say the split is not recorded: %+v", ns.Result)
	}
	u := receiptRunFrom(agents.Receipt{Agent: "codex", Model: "gpt-zzz", InTokens: 10, InCachedTokens: i64(0)})
	if u.USD != nil || u.State != "unknown_model" {
		t.Fatalf("%+v", u.Result)
	}
}

func TestReceiptRowsAndEconomicsCarryEstimate(t *testing.T) {
	rs := []agents.Receipt{{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000, InCachedTokens: i64(0)}}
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
		{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000, InCachedTokens: i64(0)},
		{Agent: "codex", Model: "gpt-zzz", InTokens: 5, InCachedTokens: i64(0)},
		{Agent: "codex", Model: "gpt-6-sol", InTokens: 1_000_000}, // no split recorded
		{Agent: "codex", Model: "gpt-6-sol", CostUSD: 9, InTokens: 1_000_000, InCachedTokens: i64(0)},
	})
	if usd == nil || *usd != 2 || runs != 1 || unknown != 2 {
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

func i64(v int64) *int64 { return &v }

// A real run is ~97% cache reads: the recorded split must price it at the
// cached rate instead of overstating it.
func TestReceiptEstimateUsesRecordedCacheSplit(t *testing.T) {
	r := receiptRunFrom(agents.Receipt{Agent: "codex", Model: "gpt-6.1-sol", ActualModel: "gpt-6.1-sol",
		InTokens: 10_000_000, InCachedTokens: i64(9_700_000), OutTokens: 100_000})
	// 0.3M*2.00 + 9.7M*0.10 + 0.1M*10 = 0.6+0.97+1.0
	if r.USD == nil || *r.USD < 2.569 || *r.USD > 2.571 {
		t.Fatalf("%+v", r.Result)
	}
}
