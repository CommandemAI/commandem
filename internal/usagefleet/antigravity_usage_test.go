package usagefleet

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestAntigravityQuotaReplacesUnknownRow(t *testing.T) {
	now := time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC)
	sample := `Antigravity usage:
  Gemini 5h: 42% (resets in 2h30m)
  Gemini weekly: 18.5% (resets in 24h)
  Claude/GPT 5h: 0% (resets in 4h15m)
`
	quota := agents.ParseAntigravityUsage(sample, now)
	rows := Fold(Inputs{
		Now: now,
		AntigravityAccounts: []AntigravityAccount{
			{Name: "example-account", Quota: quota},
		},
	})
	var agyRows []Row
	for _, r := range rows {
		if r.Provider == "antigravity" {
			agyRows = append(agyRows, r)
		}
	}
	if len(agyRows) != 3 {
		t.Fatalf("got %d antigravity rows, want 3: %+v", len(agyRows), agyRows)
	}
	for _, r := range agyRows {
		if r.LimitState == LimitUnknown {
			t.Fatalf("row %s has LimitUnknown, want reported percentage", r.Window)
		}
		if r.Evidence != EvidenceReported {
			t.Fatalf("row %s Evidence = %q, want %q", r.Window, r.Evidence, EvidenceReported)
		}
		if r.Source != agents.AntigravityUsageSource || r.AsOf == "" {
			t.Fatalf("row %s missing provenance: source=%q as_of=%q", r.Window, r.Source, r.AsOf)
		}
	}
	if agyRows[2].UsedPct == nil || *agyRows[2].UsedPct != 0 || agyRows[2].LimitState != LimitOK {
		t.Fatalf("0%% row = %+v, want UsedPct=0 and LimitOK", agyRows[2])
	}
}
