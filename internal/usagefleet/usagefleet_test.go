package usagefleet

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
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

func TestClaudeFleetProfilesUsePhysicalDefaultInManagedLane(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	profile, err := agentaccount.Add("claude", "console")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", profile.Home)

	profiles := Profiles("claude")
	if len(profiles) != 2 || profiles[0].Home != filepath.Join(home, ".claude") || profiles[1].Home != profile.Home {
		t.Fatalf("expected physical default and named Claude homes, got %+v", profiles)
	}
}

func TestAntigravityRowsEveryBucketFromRealTable(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	table := "Gemini Models\tWeekly Limit Remaining\t0%\t2026-12-13T06:55:20Z\n" +
		"Gemini Models\tFive Hour Limit Remaining\tdisabled\t\n" +
		"Claude and GPT models\tWeekly Limit Remaining\t50%\t2026-12-13T12:39:25Z\n" +
		"Claude and GPT models\tFive Hour Limit Remaining\t100%\t1970-01-01T00:00:00Z\n"
	rows := AntigravityRows(AntigravityAccount{Name: "a", Quota: agents.ParseAntigravityUsage(table, now)}, now)
	byWin := map[string]Row{}
	for _, r := range rows {
		byWin[r.Window] = Row{Window: r.Window, Evidence: r.Evidence, UsedPct: r.UsedPct, ResetsAt: r.ResetsAt, Source: r.Source, LimitState: LimitState(r)}
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	if r := byWin["Gemini Models · weekly"]; r.UsedPct == nil || *r.UsedPct != 100 || r.LimitState != LimitAt {
		t.Fatalf("gemini weekly = %+v", r)
	}
	if r := byWin["Gemini Models · 5h"]; r.Evidence != EvidenceNotApplicable || !strings.Contains(r.Source, "disabled") {
		t.Fatalf("gemini 5h = %+v, want disabled", r)
	}
	if r := byWin["Claude and GPT models · weekly"]; r.UsedPct == nil || *r.UsedPct != 50 || r.LimitState != LimitOK || !strings.Contains(r.Source, "50% remaining") {
		t.Fatalf("claude weekly = %+v", r)
	}
	if r := byWin["Claude and GPT models · 5h"]; r.Evidence != EvidenceNotApplicable || r.ResetsAt != "--" || strings.Contains(r.ResetsAt+r.Source, "1969") || strings.Contains(r.Source, "1970") {
		t.Fatalf("claude 5h = %+v, want n/a", r)
	}
}
