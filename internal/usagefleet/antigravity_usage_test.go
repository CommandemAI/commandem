package usagefleet

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestAntigravityTwoBucketsEpochZeroAndMissingInFleet(t *testing.T) {
	now := time.Date(2026, 12, 6, 7, 0, 0, 0, time.UTC)
	sample := `Gemini Models
  Weekly: 94% (resets 2026-12-13 01:55 EST)
  5h: 81% (resets 2026-12-06 06:55 EST)

Claude and GPT models
  Weekly: 100% (resets 1969-12-31 19:00 EST)
`
	// Note: Claude and GPT models 5h is intentionally omitted to verify missing -> unknown.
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
	if len(agyRows) != 4 {
		t.Fatalf("got %d antigravity rows, want 4 (both families x weekly/5h): %+v", len(agyRows), agyRows)
	}

	byWin := map[string]Row{}
	for _, r := range agyRows {
		byWin[r.Window] = r
		if strings.Contains(r.ResetsAt, "1969") || strings.Contains(r.Source, "1969") {
			t.Fatalf("row %s leaked epoch-0 1969 date: %+v", r.Window, r)
		}
	}

	// 1. Gemini Models weekly 94% -> LimitNear, reported
	gw, ok := byWin["Gemini Models · weekly"]
	if !ok || gw.UsedPct == nil || *gw.UsedPct != 94 || gw.LimitState != LimitNear || gw.Evidence != EvidenceReported {
		t.Fatalf("Gemini Models · weekly = %+v, want 94%% LimitNear reported", gw)
	}
	// 2. Gemini Models 5h 81% -> LimitOK, reported
	g5, ok := byWin["Gemini Models · 5h"]
	if !ok || g5.UsedPct == nil || *g5.UsedPct != 81 || g5.LimitState != LimitOK || g5.Evidence != EvidenceReported {
		t.Fatalf("Gemini Models · 5h = %+v, want 81%% LimitOK reported", g5)
	}
	// 3. Claude and GPT models weekly (epoch-0 reset) -> EvidenceNotApplicable, "--", UsedPct nil (never 0% or 1969)
	cw, ok := byWin["Claude and GPT models · weekly"]
	if !ok || cw.Evidence != EvidenceNotApplicable || cw.UsedPct != nil || cw.ResetsAt != "--" {
		t.Fatalf("Claude and GPT models · weekly = %+v, want EvidenceNotApplicable, UsedPct=nil, ResetsAt=\"--\"", cw)
	}
	// 4. Claude and GPT models 5h (missing) -> EvidenceUnreported, LimitUnknown, UsedPct nil
	c5, ok := byWin["Claude and GPT models · 5h"]
	if !ok || c5.Evidence != EvidenceUnreported || c5.LimitState != LimitUnknown || c5.UsedPct != nil {
		t.Fatalf("Claude and GPT models · 5h (missing) = %+v, want EvidenceUnreported + LimitUnknown + UsedPct=nil", c5)
	}
}
