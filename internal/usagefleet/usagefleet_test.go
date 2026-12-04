package usagefleet

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestLimitStateThresholds(t *testing.T) {
	pct := func(v float64) *float64 { return &v }
	for _, tc := range []struct {
		pct  *float64
		want string
	}{{nil, LimitUnknown}, {pct(0), LimitOK}, {pct(89.9), LimitOK}, {pct(90), LimitNear}, {pct(94.9), LimitNear}, {pct(95), LimitAt}, {pct(100), LimitAt}} {
		if got := LimitState(Row{UsedPct: tc.pct}); got != tc.want {
			t.Errorf("LimitState(%v) = %s, want %s", tc.pct, got, tc.want)
		}
	}
}

func TestClaudeCreditAccountShowsSpendNotSubscriptionRows(t *testing.T) {
	now := time.Now()
	pct := ClaudeWindow{UsedPercentage: 22}
	rows := Fold(Inputs{Now: now, ClaudeAccounts: []ClaudeAccount{
		{Name: "default", Billing: "subscription", Usage: &ClaudeUsage{SevenDay: &pct}},
		{Name: "console", Billing: "api_credits", Usage: &ClaudeUsage{SevenDay: &pct}},
	}, Receipts: []agents.Receipt{{Account: "console", Agent: "claude", CostUSD: 1.5, FinishedAt: now.Add(-time.Hour)}}})
	var credit []Row
	for _, r := range rows {
		if r.Account == "console" {
			credit = append(credit, r)
		}
	}
	if len(credit) != 1 || credit[0].Kind != "api" || credit[0].UsedPct != nil || credit[0].AmountUSD == nil || *credit[0].AmountUSD != 1.5 || credit[0].BillingKind != "api_credits" {
		t.Fatalf("console must have exactly one api spend row, got %+v", credit)
	}
}
