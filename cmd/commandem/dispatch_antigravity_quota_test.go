package main

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/modelpool"
)

func init() {
	// Tests never run agy; those that need buckets install a fixture.
	antigravityQuotaReader = func(string, time.Time) *agents.AntigravityQuotaReport { return nil }
}

// Mirrors real `agy usage` output: Gemini weekly 0%, Claude/GPT 50%.
const geminiZeroClaudeHalf = "Gemini Models\tWeekly Limit Remaining\t0%\t2026-12-13T06:55:20Z\n" +
	"Gemini Models\tFive Hour Limit Remaining\tdisabled\t\n" +
	"Claude and GPT models\tWeekly Limit Remaining\t50%\t2026-12-13T12:39:25Z\n" +
	"Claude and GPT models\tFive Hour Limit Remaining\t100%\t1970-01-01T00:00:00Z\n"

func withQuotaFixtures(t *testing.T, byHome map[string]string, now time.Time) {
	t.Helper()
	old := antigravityQuotaReader
	t.Cleanup(func() { antigravityQuotaReader = old })
	antigravityQuotaReader = func(home string, _ time.Time) *agents.AntigravityQuotaReport {
		raw, ok := byHome[home]
		if !ok {
			return nil
		}
		return agents.ParseAntigravityUsage(raw, now)
	}
}

// A report that only covers Gemini says nothing about a Claude turn, so the
// recorded limit file must still decide for that family.
func TestAntigravityReportWithoutFamilyFallsThroughToLimitFile(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	geminiOnly := "Gemini Models\tWeekly Limit Remaining\t60%\t2026-12-13T06:55:20Z\n"
	withQuotaFixtures(t, map[string]string{"/h/a": geminiOnly}, now)
	limits := map[string]agents.AntigravityLimit{"a": {ResetsAt: now.Add(time.Hour).Format(time.RFC3339)}}
	claude := roleRow{Agent: "antigravity", Account: "a", accountHome: "/h/a", Model: "claude-sonnet-4"}
	if err := recordedAntigravityQuota(claude, limits, now); err == nil {
		t.Fatal("claude turn must be limited by the recorded limit when the report has no Claude window")
	}
	gemini := roleRow{Agent: "antigravity", Account: "a", accountHome: "/h/a", Model: "gemini-3-pro"}
	if err := recordedAntigravityQuota(gemini, limits, now); err != nil {
		t.Fatalf("a report covering Gemini stays decisive for a Gemini turn: %v", err)
	}
}

func TestAntigravityQuotaIsPerModelGroup(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	withQuotaFixtures(t, map[string]string{"/h/a": geminiZeroClaudeHalf}, now)
	row := roleRow{Agent: "antigravity", Account: "a", accountHome: "/h/a"}

	row.Model = "gemini-4-neon-medium"
	if err := recordedAntigravityQuota(row, nil, now); err == nil {
		t.Fatal("Gemini turn at 0% Gemini must be limited")
	}
	row.Model = "claude-sonnet-5-5"
	if err := recordedAntigravityQuota(row, nil, now); err != nil {
		t.Fatalf("Claude turn with 50%% left must not be limited: %v", err)
	}
	// Fresh buckets outrank a stale limit record for the same account.
	limits := map[string]agents.AntigravityLimit{"a": {ResetsAt: now.Add(time.Hour).Format(time.RFC3339)}}
	if err := recordedAntigravityQuota(row, limits, now); err != nil {
		t.Fatalf("a limit record must not override fresh buckets: %v", err)
	}
	// Unknown model group: some group has headroom, so not limited.
	row.Model = ""
	if err := recordedAntigravityQuota(row, nil, now); err != nil {
		t.Fatalf("default model with one group open must not be limited: %v", err)
	}
}

func TestAntigravityFallbackNeverPicksSameSignInTwin(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("COMMANDEM_HOME", root)
	const model = "gemini-4-neon-medium"
	twin, err := agentaccount.Add("antigravity", "twin")
	if err != nil {
		t.Fatal(err)
	}
	other, err := agentaccount.Add("antigravity", "other")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []agentaccount.Profile{twin, other} {
		modelpool.BeginAntigravityCatalogObservation(p)([]string{model})
	}
	now := time.Now() // after the observations: a catalog stamped later than now is not trusted
	const geminiOpen = "Gemini Models\tWeekly Limit Remaining\t80%\t2026-12-13T06:55:20Z\n"
	const exhausted = "Gemini Models\tWeekly Limit Remaining\t0%\t2026-12-13T06:55:20Z\n"
	withQuotaFixtures(t, map[string]string{
		"/h/from":                        exhausted,
		twin.RuntimeHome("antigravity"):  exhausted, // identical to the lane's own account
		other.RuntimeHome("antigravity"): geminiOpen,
	}, now)
	from := roleRow{Agent: "antigravity", Account: "from", Model: model, accountHome: "/h/from"}
	got, ok := eligibleAntigravityFallback(from, now)
	if !ok || got.Account != "other" {
		t.Fatalf("fallback = %q ok=%v, want other (twin of the exhausted account must be skipped)", got.Account, ok)
	}
}
