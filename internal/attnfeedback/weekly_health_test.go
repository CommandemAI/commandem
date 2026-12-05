package attnfeedback

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSummarizeWeeklyHealthUsesLatestVerdictPerProjectTurn(t *testing.T) {
	now := time.Date(2026, time.December, 5, 16, 0, 0, 0, time.UTC)
	start := WeekStart(now)
	path := filepath.Join(t.TempDir(), FileName)
	// Deliberately interleave the rows so timestamp order matters. A private
	// verdict has no text and must still be counted.
	lines := []Example{
		{At: now, Project: "beta", TurnID: "same", Label: LabelMissedAsk},
		{At: start, Project: "beta", TurnID: "same", Label: LabelFalseFlag},
		{At: start, Project: "other", TurnID: "same", Label: LabelFalseFlag},
		{At: start.Add(-time.Nanosecond), TurnID: "previous", Label: LabelFalseFlag},
		{At: now.Add(time.Nanosecond), TurnID: "future", Label: LabelFalseFlag},
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	enc := json.NewEncoder(f)
	for _, row := range lines {
		if err := enc.Encode(row); err != nil {
			_ = f.Close()
			t.Fatal(err)
		}
	}
	if _, err := f.WriteString("malformed row\n"); err != nil {
		_ = f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	summary := SummarizeWeeklyHealth(path, now)
	if summary.Week != "2026-11-30" || summary.Status != "partial" ||
		summary.FalseFlags != 1 || summary.MissedAsks != 1 ||
		summary.FalseFlagReportedShare == nil || *summary.FalseFlagReportedShare != 0.5 {
		t.Fatalf("unexpected weekly summary: %+v", summary)
	}
	if empty := SummarizeWeeklyHealth(filepath.Join(t.TempDir(), FileName), now); empty.Status != "no_feedback" || empty.FalseFlagReportedShare != nil {
		t.Fatalf("missing corpus was interpreted as a measured rate: %+v", empty)
	}
}
