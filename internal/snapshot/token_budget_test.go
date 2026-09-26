package snapshot

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
)

func TestTokenBudgetObservationsAvoidClaudeDoubleCountAndExposeUnknown(t *testing.T) {
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	report := tokens.Report{ByProject: []tokens.Row{{
		Project: "alpha", Usage: tokens.Usage{Input: 100, Output: 20, CacheRead: 300},
	}}}
	receipts := []agents.Receipt{
		{Project: "alpha", Agent: "claude", InTokens: 100, OutTokens: 20, FinishedAt: now},
		{Project: "alpha", Agent: "codex", InTokens: 40, OutTokens: 10, FinishedAt: now},
		{Project: "alpha", Agent: "gemini", FinishedAt: now},
		{Project: "alpha", Agent: "codex", InTokens: 999, FinishedAt: now.Add(-8 * 24 * time.Hour)},
	}
	got := tokenBudgetObservations(report, receipts, now.Add(-7*24*time.Hour))["alpha"]
	if got.Used != 470 { // 420 transcript tokens + 50 reported Codex tokens
		t.Fatalf("used = %d, want 470", got.Used)
	}
	if got.UnreportedRuns != 1 {
		t.Fatalf("unreported = %d, want 1", got.UnreportedRuns)
	}
}

func TestTokenBudgetFingerprintIsOrderStableAndIncludesLimit(t *testing.T) {
	a := []registry.ProjectConfig{{Name: "b", WorkingDir: "/b", BudgetTokensWeek: 20}, {Name: "a", WorkingDir: "/a", BudgetTokensWeek: 10}}
	b := []registry.ProjectConfig{a[1], a[0]}
	if tokenBudgetFingerprint(a) != tokenBudgetFingerprint(b) {
		t.Fatal("fingerprint depends on registry order")
	}
	b[0].BudgetTokensWeek++
	if tokenBudgetFingerprint(a) == tokenBudgetFingerprint(b) {
		t.Fatal("fingerprint ignored a changed budget")
	}
}

func TestMergeTokenBudgetsReusesFreshPersistentMeasurement(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 26, 12, 0, 0, 0, time.UTC)
	configs := []registry.ProjectConfig{{
		Name: "alpha", WorkingDir: "/does/not/exist", BudgetTokensWeek: 1_000,
	}}
	wantCache := tokenBudgetCache{
		Fingerprint: tokenBudgetFingerprint(configs), MeasuredAt: now.Add(-time.Minute),
		Projects: map[string]tokenBudgetObservation{
			"alpha": {Used: 850, UnreportedRuns: 2},
		},
	}
	raw, err := json.Marshal(wantCache)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.WriteAtomic(support.Path("token_budget_week.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	projects := []project.Project{{Name: "alpha", WorkingDir: "/does/not/exist"}}
	mergeTokenBudgets(projects, configs, now)
	got := projects[0].TokenBudget
	if got == nil || got.Used != 850 || got.Percent != 85 || got.UnreportedRuns != 2 {
		t.Fatalf("cached budget = %#v, want 850/1000 (85%%) with 2 unreported", got)
	}
	if !got.MeasuredAt.Equal(wantCache.MeasuredAt) {
		t.Fatalf("measured_at = %s, want cached %s", got.MeasuredAt, wantCache.MeasuredAt)
	}
}
