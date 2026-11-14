package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestGatherWeekRunsSourcesConcurrentlyAndSortsStable(t *testing.T) {
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	pause := func() { time.Sleep(40 * time.Millisecond) }
	c := weekCollectors{
		inbox: func(context.Context, time.Time) []inboxItem { pause(); return []inboxItem{{Project: "z"}} },
		roadmap: func() []roadmap.MissionCard {
			pause()
			return []roadmap.MissionCard{
				{Project: "z", Index: 3, Status: "next"},
				{Project: "b", Index: 2, Status: "now"},
				{Project: "a", Index: 4, Status: "now"},
			}
		},
		reminders: func(time.Time) []Reminder { pause(); return nil },
		usage:     func(time.Time) fleetUsageReport { pause(); return fleetUsageReport{SchemaVersion: 1} },
		digest:    func() json.RawMessage { pause(); return json.RawMessage(`{"period":"7d"}`) },
		receipts: func() []weekReceipt {
			pause()
			return []weekReceipt{
				{Project: "old", FinishedAt: now.Add(-time.Hour)},
				{Project: "new", FinishedAt: now},
			}
		},
		committed: func() ([]weekCommitment, error) { pause(); return nil, nil },
		carryover: func() ([]weekCommitment, error) { pause(); return nil, nil },
	}
	started := time.Now()
	got := gatherWeek(context.Background(), now, c)
	if elapsed := time.Since(started); elapsed >= 180*time.Millisecond {
		t.Fatalf("collectors appear sequential: %s", elapsed)
	}
	if got.Week != "2026-W38" || got.SchemaVersion != 1 {
		t.Fatalf("identity = %s schema %d", got.Week, got.SchemaVersion)
	}
	if len(got.SourceMS) != 8 {
		t.Fatalf("source timings = %#v", got.SourceMS)
	}
	if got.Candidates[0].Project != "a" || got.Candidates[1].Project != "b" || got.Candidates[2].Status != "next" {
		t.Fatalf("candidate order = %#v", got.Candidates)
	}
	if got.Finished[0].Project != "new" {
		t.Fatalf("finished order = %#v", got.Finished)
	}
	if got.Reminders == nil {
		t.Fatal("empty reminders must encode as []")
	}
}

func TestGatherWeekSurfacesCommitmentLoadError(t *testing.T) {
	c := weekCollectors{
		inbox:     func(context.Context, time.Time) []inboxItem { return nil },
		roadmap:   func() []roadmap.MissionCard { return nil },
		reminders: func(time.Time) []Reminder { return nil },
		usage:     func(time.Time) fleetUsageReport { return fleetUsageReport{} },
		digest:    func() json.RawMessage { return nil },
		receipts:  func() []weekReceipt { return nil },
		committed: func() ([]weekCommitment, error) { return nil, errors.New("corrupt Week state") },
		carryover: func() ([]weekCommitment, error) { return nil, nil },
	}
	got := gatherWeek(context.Background(), time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC), c)
	if got.SourceErrors["committed"] != "corrupt Week state" || got.Committed == nil {
		t.Fatalf("snapshot did not expose source failure: %#v", got)
	}
}

func TestBuildWeekReviewSeparatesVerifiedUnverifiedAndUnfinished(t *testing.T) {
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	committed := []weekCommitment{
		{Ref: "Commandem@m-11111111", Project: "Commandem", Mission: 1, Title: "Verified", Status: "done"},
		{Ref: "Commandem@m-22222222", Project: "Commandem", Mission: 2, Title: "No receipt", Status: "done"},
		{Ref: "Commandem@m-33333333", Project: "Commandem", Mission: 3, Title: "Still open", Status: "now"},
		{Ref: "Commandem@m-44444444", Project: "Commandem", Mission: 4, Title: "Missing", Missing: true},
	}
	finished := []weekReceipt{
		{RunID: "older", RoadmapRefs: []string{"Commandem@m-11111111"}, FinishedAt: now.Add(-time.Hour)},
		{RunID: "latest", RoadmapRefs: []string{"Commandem@m-11111111"}, FinishedAt: now},
	}
	got := buildWeekReview(committed, finished)
	if len(got) != 4 || got[0].Status != "verified" || got[0].Receipt == nil || got[0].Receipt.RunID != "latest" ||
		got[1].Status != "unverified" || got[1].Receipt != nil || got[2].Status != "unfinished" || got[3].Status != "missing" {
		t.Fatalf("review = %#v", got)
	}
}

func TestRollWeekCommitmentsIsExplicitIdempotentAndSkipsDone(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	projectDir := t.TempDir()
	manifest := `name = "WeekFixture"

[[mission]]
id = "m-11111111"
title = "Carry me"
status = "now"

[[mission]]
id = "m-22222222"
title = "Already done"
status = "done"
`
	if err := os.WriteFile(filepath.Join(projectDir, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "WeekFixture", WorkingDir: projectDir}); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 9, 25, 12, 0, 0, 0, time.UTC)
	previousWeek := isoWeekID(now.AddDate(0, 0, -7))
	previous := weekState{SchemaVersion: weekSchemaVersion, Week: previousWeek, Committed: []weekCommitment{
		{Ref: "WeekFixture@m-11111111", Project: "WeekFixture", Mission: 1, Title: "Carry me", CommittedAt: now.AddDate(0, 0, -7)},
		{Ref: "WeekFixture@m-22222222", Project: "WeekFixture", Mission: 2, Title: "Already done", CommittedAt: now.AddDate(0, 0, -7)},
	}}
	if err := saveWeekState(previous); err != nil {
		t.Fatal(err)
	}
	if count, err := rollWeekCommitments(now); err != nil || count != 1 {
		t.Fatalf("first rollover count=%d err=%v", count, err)
	}
	if count, err := rollWeekCommitments(now); err != nil || count != 0 {
		t.Fatalf("second rollover count=%d err=%v", count, err)
	}
	current, err := loadWeekState(isoWeekID(now))
	if err != nil || len(current.Committed) != 1 || current.Committed[0].Ref != "WeekFixture@m-11111111" || current.Committed[0].RolledFrom != previousWeek {
		t.Fatalf("current = %#v, err=%v", current, err)
	}
}

func TestWeekCommitmentStateRoundTripAndRemove(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	week := "2026-W38"
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	item := weekCommitment{Ref: "Commandem#505", Project: "Commandem", Mission: 505, Title: "Power worker", CommittedAt: now}
	if err := mutateWeekCommitment(week, item, false); err != nil {
		t.Fatal(err)
	}
	// Re-committing is an idempotent replacement rather than a duplicate.
	if err := mutateWeekCommitment(week, item, false); err != nil {
		t.Fatal(err)
	}
	state, err := loadWeekState(week)
	if err != nil || len(state.Committed) != 1 || state.Committed[0].Ref != item.Ref {
		t.Fatalf("state = %#v, err = %v", state, err)
	}
	if info, err := os.Stat(weekStatePath(week)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("state mode = %v, err = %v", info, err)
	}
	if err := mutateWeekCommitment(week, item, true); err != nil {
		t.Fatal(err)
	}
	state, _ = loadWeekState(week)
	if len(state.Committed) != 0 {
		t.Fatalf("commitments after remove = %#v", state.Committed)
	}
	if err := mutateWeekCommitment(week, item, true); err == nil {
		t.Fatal("removing an absent commitment should explain the stale action")
	}
}

func TestWeekReceiptCompletedRequiresCompletionAndNoFailedGrade(t *testing.T) {
	for _, tc := range []struct {
		receipt agents.Receipt
		want    bool
	}{
		{agents.Receipt{Reason: "completed"}, true},
		{agents.Receipt{Reason: "verified", Graded: "pass"}, true},
		{agents.Receipt{Reason: "sentinel", Graded: "fail"}, false},
		{agents.Receipt{Reason: "blocked"}, false},
		{agents.Receipt{Reason: "error"}, false},
	} {
		if got := weekReceiptCompleted(tc.receipt); got != tc.want {
			t.Fatalf("weekReceiptCompleted(%#v) = %v, want %v", tc.receipt, got, tc.want)
		}
	}
}

func TestJoinWeekReceiptRefsUsesSessionIdentityAndKeepsUnlinkedEvidence(t *testing.T) {
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	receipts := []agents.Receipt{
		{Project: "Commandem", Task: "linked", Reason: "verified", RunID: "run-1", SessionID: "session-1", Agent: "codex", Account: "work", Branch: "agent/codex", FinishedAt: now},
		{Project: "Commandem", Task: "unlinked", Reason: "completed", RunID: "run-2", FinishedAt: now},
		{Project: "Other", Task: "same session, wrong project", Reason: "completed", SessionID: "session-1", FinishedAt: now},
		{Project: "Commandem", Task: "too old", Reason: "verified", SessionID: "session-1", FinishedAt: now.AddDate(0, 0, -8)},
	}
	anchors := []sessiongraph.Anchor{
		{Project: "Commandem", Session: "session-1", MissionRef: "Commandem#505"},
		{Project: "Commandem", Session: "session-1", MissionRef: "Commandem#505"},
		{Project: "Commandem", Session: "session-1", MissionRef: "Other#12"},
	}
	got := joinWeekReceiptRefs(receipts, anchors, now.AddDate(0, 0, -7))
	if len(got) != 3 {
		t.Fatalf("joined receipts = %#v", got)
	}
	if len(got[0].RoadmapRefs) != 1 || got[0].RoadmapRefs[0] != "Commandem#505" || got[0].Branch != "agent/codex" ||
		got[0].SessionID != "session-1" || got[0].Agent != "codex" || got[0].Account != "work" {
		t.Fatalf("linked receipt = %#v", got[0])
	}
	if got[1].RoadmapRefs != nil || got[2].RoadmapRefs != nil {
		t.Fatalf("unlinked receipts gained refs: %#v", got)
	}
}

// Mission m-fed79cd3: a receipt that carries its own MissionRef (set at
// dispatch time by `enqueue --mission`/`autopilot --mission`/an op lane)
// must join on THAT directly, winning over a session anchor that would
// otherwise resolve to a different Mission -- and a receipt without one
// must still fall back to the session-anchor join unchanged.
func TestJoinWeekReceiptRefsMissionRefWinsOverSessionFallback(t *testing.T) {
	now := time.Date(2026, 9, 19, 12, 0, 0, 0, time.UTC)
	receipts := []agents.Receipt{
		{Project: "Commandem", Task: "mission-ref wins", Reason: "verified",
			SessionID: "session-1", MissionRef: "Commandem@m-00000001", FinishedAt: now},
		{Project: "Commandem", Task: "session fallback", Reason: "verified",
			SessionID: "session-1", FinishedAt: now},
	}
	anchors := []sessiongraph.Anchor{
		{Project: "Commandem", Session: "session-1", MissionRef: "Commandem#505"},
	}
	got := joinWeekReceiptRefs(receipts, anchors, now.AddDate(0, 0, -7))
	if len(got) != 2 {
		t.Fatalf("joined receipts = %#v", got)
	}
	if len(got[0].RoadmapRefs) != 1 || got[0].RoadmapRefs[0] != "Commandem@m-00000001" {
		t.Fatalf("receipt's own mission_ref should win over the session anchor: %#v", got[0])
	}
	if len(got[1].RoadmapRefs) != 1 || got[1].RoadmapRefs[0] != "Commandem#505" {
		t.Fatalf("receipt without mission_ref should fall back to the session anchor unchanged: %#v", got[1])
	}
}

// The weekly review's status "verified" keeps its older meaning (a done
// commitment has a linked run). The linked receipt carries the strict trust
// state from the one rule, so a reader is not left with only that word.
func TestWeekReviewReceiptCarriesTheStrictTrustState(t *testing.T) {
	now := time.Now().UTC()
	receipts := []agents.Receipt{{
		Project: "Commandem", MissionRef: "Commandem@m-11111111", Task: "ship", Kind: "autopilot",
		Reason: "verified", RunID: "r-week", Graded: "pass", FinishedAt: now,
	}}
	finished := joinWeekReceiptRefs(receipts, nil, now.Add(-time.Hour))
	if len(finished) != 1 {
		t.Fatalf("finished = %#v", finished)
	}
	review := buildWeekReview([]weekCommitment{
		{Ref: "Commandem@m-11111111", Project: "Commandem", Mission: 1, Title: "Ship", Status: "done"},
	}, finished)
	if len(review) != 1 || review[0].Status != "verified" || review[0].Receipt == nil {
		t.Fatalf("frozen status changed: %#v", review)
	}
	rc := review[0].Receipt
	if rc.TrustState != "check_passed_unproven" || rc.Trust != "unverified" ||
		rc.TrustLabel != "Check passed, not shown to discriminate" || !strings.Contains(rc.KnownBy, "run r-week") {
		t.Fatalf("receipt trust = %q/%q/%q/%q", rc.Trust, rc.TrustState, rc.TrustLabel, rc.KnownBy)
	}
}

// The week summary line counts as verified only receipts the rule calls
// verified, and names what the rest are. It used to print every finished
// receipt as "N verified completions".
func TestWeekSummaryCountsOnlyVerified(t *testing.T) {
	finished := []weekReceipt{
		{RunID: "a", TrustState: "check_passed_unproven", TrustLabel: "Check passed, not shown to discriminate"},
		{RunID: "b", TrustState: "check_passed_unproven", TrustLabel: "Check passed, not shown to discriminate"},
		{RunID: "c", TrustState: "claimed", TrustLabel: "Claimed, not checked"},
		{RunID: "d", TrustState: "verified", TrustLabel: "Verified by check"},
	}
	got := weekFinishedSummary(finished)
	want := "4 finished runs (1 verified by check; 2 check passed, not shown to discriminate; 1 claimed, not checked)"
	if got != want {
		t.Fatalf("summary = %q\nwant      %q", got, want)
	}
	if got := weekFinishedSummary(finished[:3]); !strings.HasPrefix(got, "3 finished runs (0 verified by check; ") {
		t.Fatalf("no verified run must say 0 verified: %q", got)
	}
	if got := weekFinishedSummary(nil); got != "0 finished runs" {
		t.Fatalf("empty = %q", got)
	}
	if strings.Contains(weekFinishedSummary(finished[:3]), "verified completions") {
		t.Fatal("the old wording is back")
	}
}

// The review status values are a closed vocabulary shared with the app.
func TestWeekReviewStatusVocabMatchesContract(t *testing.T) {
	var v struct {
		WeekReviewStatuses []string `json:"week_review_statuses"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "week_review_statuses", allWeekReviewStatuses(), v.WeekReviewStatuses)
}
