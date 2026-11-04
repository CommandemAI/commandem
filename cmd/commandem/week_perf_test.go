package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

func weekPerfCollectors(inbox func(context.Context, time.Time) []inboxItem, digest func() json.RawMessage) weekCollectors {
	return weekCollectors{
		inbox:     inbox,
		roadmap:   func() []roadmap.MissionCard { return []roadmap.MissionCard{{Project: "a", Index: 1, Status: "now"}} },
		reminders: func(time.Time) []Reminder { return nil },
		usage:     func(time.Time) fleetUsageReport { return fleetUsageReport{SchemaVersion: 1} },
		digest:    digest,
		receipts:  func() []weekReceipt { return nil },
		committed: func() ([]weekCommitment, error) { return nil, nil },
		carryover: func() ([]weekCommitment, error) { return nil, nil },
	}
}

// Trigger: week --json took 23-46 s under load against the app's 35 s limit
// because one slow collector held the whole call. A slow collector must now
// cost only its own section, named as unavailable, never the others.
func TestGatherWeekDeadlineMarksSlowSectionUnavailable(t *testing.T) {
	old := weekCollectorDeadline
	weekCollectorDeadline = 80 * time.Millisecond
	defer func() { weekCollectorDeadline = old }()

	release := make(chan struct{})
	c := weekPerfCollectors(
		func(context.Context, time.Time) []inboxItem { <-release; return []inboxItem{{Project: "late"}} },
		func() json.RawMessage { return json.RawMessage(`{"period":"7d"}`) },
	)
	started := time.Now()
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC), c)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("gatherWeek waited %v for a section past its deadline", elapsed)
	}
	if msg := got.SourceErrors["inbox"]; !strings.Contains(msg, "timed out") || !strings.Contains(msg, "unavailable") {
		t.Fatalf("slow section not named unavailable: %q", got.SourceErrors)
	}
	if len(got.NeedsYou) != 0 {
		t.Fatalf("an overdue section must be empty, not stale: %#v", got.NeedsYou)
	}
	if len(got.Candidates) != 1 || string(got.Digest) != `{"period":"7d"}` {
		t.Fatalf("a slow section cost the others: %#v", got)
	}
	if got.SourceMS["inbox"] < 70 {
		t.Fatalf("source_ms should record the wait: %v", got.SourceMS)
	}
	// The late collector finishing afterwards must not mutate the returned
	// snapshot (checked under -race).
	close(release)
	time.Sleep(50 * time.Millisecond)
	if len(got.NeedsYou) != 0 {
		t.Fatalf("late result leaked into a returned snapshot: %#v", got.NeedsYou)
	}
}

func TestGatherWeekReportsInboxLegTimingsAndPartialDigest(t *testing.T) {
	c := weekPerfCollectors(
		func(ctx context.Context, _ time.Time) []inboxItem {
			recordInboxElapsed(ctx, "prs", time.Now().Add(-1500*time.Millisecond))
			return nil
		},
		func() json.RawMessage { return json.RawMessage(`{"partial_projects":["Big","Huge"]}`) },
	)
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC), c)
	if got.SourceMS["inbox.prs"] < 1400 {
		t.Fatalf("slow inbox leg not named: %v", got.SourceMS)
	}
	if msg := got.SourceErrors["digest"]; !strings.Contains(msg, "Big, Huge") || !strings.Contains(msg, "lower bound") {
		t.Fatalf("partial digest presented as complete: %q", got.SourceErrors)
	}
}

// Trigger: the inbox PR leg (one or two network gh calls per project) was
// 21 s of a 21-40 s week call. With a budget it must stop, keep what it has,
// and say the review list is incomplete.
func TestGatherInboxPRBudgetReportsIncomplete(t *testing.T) {
	ctx := context.WithValue(context.Background(), inboxPRBudgetKey{}, time.Nanosecond)
	var note string
	ctx = context.WithValue(ctx, inboxPartialKey{}, func(s string) { note = s })
	time.Sleep(time.Millisecond)
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	_ = gatherInbox(ctx, time.Now().Add(-time.Hour), "", false)
	if !strings.Contains(note, "incomplete") {
		t.Fatalf("an exhausted PR budget was not reported: %q", note)
	}
}

// Trigger (review): a timed-out usage/digest serialized rows:null and a
// digest without projects, which the app's required-field decode rejected
// (whole pane "Week unavailable"). Keys must survive; the section must be
// marked unavailable; receipts down must not derive "unverified".
func TestTimedOutSnapshotKeepsRequiredKeysAndNeverDerivesUnverified(t *testing.T) {
	old := weekCollectorDeadline
	weekCollectorDeadline = 60 * time.Millisecond
	defer func() { weekCollectorDeadline = old }()
	block := make(chan struct{})
	defer close(block)
	c := weekPerfCollectors(
		func(context.Context, time.Time) []inboxItem { return nil },
		func() json.RawMessage { <-block; return nil },
	)
	c.usage = func(time.Time) fleetUsageReport { <-block; return fleetUsageReport{} }
	c.receipts = func() []weekReceipt { <-block; return nil }
	c.committed = func() ([]weekCommitment, error) {
		return []weekCommitment{{Ref: "P@m-11111111", Project: "P", Mission: 1, Title: "T", Status: "done"}}, nil
	}
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC), c)
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var generic map[string]json.RawMessage
	_ = json.Unmarshal(raw, &generic)
	var usage struct {
		Rows *[]json.RawMessage `json:"rows"`
	}
	var digest struct {
		Projects *[]json.RawMessage `json:"projects"`
	}
	_ = json.Unmarshal(generic["usage"], &usage)
	_ = json.Unmarshal(generic["digest"], &digest)
	if usage.Rows == nil || digest.Projects == nil {
		t.Fatalf("timed-out sections lost required keys: usage=%s digest=%s", generic["usage"], generic["digest"])
	}
	for _, key := range []string{"usage", "digest", "receipts"} {
		if !strings.Contains(got.SourceErrors[key], weekUnavailableMarker) {
			t.Fatalf("%s not marked unavailable: %v", key, got.SourceErrors)
		}
	}
	if len(got.Review) != 1 || got.Review[0].Status != "not_checked" {
		t.Fatalf("receipts unavailable must yield not_checked, got %#v", got.Review)
	}
}
