package main

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestAuditWeekReceiptReadErrorsDoNotClaimUnverified(t *testing.T) {
	for _, path := range []string{"receipts.jsonl", "session_anchors.jsonl"} {
		t.Run(path, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			if err := os.MkdirAll(support.Path(path), 0700); err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			c := defaultWeekCollectors(now)
			c.roadmapChecked = nil
			c.inbox = func(context.Context, time.Time) []inboxItem { return nil }
			c.roadmap = func() []roadmap.MissionCard { return nil }
			c.reminders = func(time.Time) []Reminder { return nil }
			c.usage = func(time.Time) fleetUsageReport { return fleetUsageReport{SchemaVersion: 1} }
			c.digest = func() json.RawMessage { return json.RawMessage(`{"period":"7d","projects":[]}`) }
			c.prReviews = nil
			c.experiments = nil
			c.theaterProgress = nil
			c.missionDue = nil
			c.committed = func() ([]weekCommitment, error) {
				return []weekCommitment{{Ref: "P@m-11111111", Project: "P", Title: "fixture", Status: "done"}}, nil
			}
			c.carryover = func() ([]weekCommitment, error) { return nil, nil }
			got := gatherWeek(context.Background(), now, c)
			if got.SourceErrors["receipts"] == "" {
				t.Error("real receipt/anchor read error omitted")
			}
			if len(got.Review) != 1 || got.Review[0].Status != "not_checked" {
				t.Errorf("failed evidence read has a verdict: %+v", got.Review)
			}
		})
	}
}
