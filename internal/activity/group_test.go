package activity

import (
	"testing"
	"time"
)

// These cases mirror menubar's ActivityFeedGroupingTests.swift
// (ActivityFeedView.groupedForDisplay) one-for-one, for the maintenance-
// commit collapse rule GroupEvents ports verbatim. ev's defaults match the
// Swift helper's (kind/title/ts), and Significance is pre-stamped via
// ClassifySignificance the same way Gather/GatherProject always do before
// grouping runs.
func ev(kind, id, title, ts string, ok *bool) Event {
	tsParsed, err := time.Parse(time.RFC3339, ts)
	if err != nil {
		panic(err)
	}
	e := Event{ID: id, Kind: kind, Project: "p", TS: tsParsed, Title: title, OK: ok}
	e.Significance = ClassifySignificance(e.Kind, e.Title, e.OK)
	return e
}

// TestGroupEventsConsecutiveMaintenanceCommitsOfSameKindAndDayCollapse ports
// Swift's testConsecutiveMaintenanceCommitsOfTheSameKindAndDayCollapse.
func TestGroupEventsConsecutiveMaintenanceCommitsOfSameKindAndDayCollapse(t *testing.T) {
	events := []Event{
		ev(KindCommit, "1", "docs: a", "2026-08-19T12:00:00Z", nil),
		ev(KindCommit, "2", "test: b", "2026-08-19T11:00:00Z", nil),
		ev(KindCommit, "3", "chore: c", "2026-08-19T10:00:00Z", nil),
	}
	rows := GroupEvents(events)
	if len(rows) != 1 {
		t.Fatalf("expected 1 collapsed row, got %d: %+v", len(rows), rows)
	}
	if rows[0].GroupCount != 3 {
		t.Errorf("GroupCount = %d, want 3", rows[0].GroupCount)
	}
	if rows[0].ID != "1" {
		t.Errorf("surviving row should be the newest member (id=1), got %q", rows[0].ID)
	}
	wantOldest, _ := time.Parse(time.RFC3339, "2026-08-19T10:00:00Z")
	if !rows[0].GroupOldestTS.Equal(wantOldest) {
		t.Errorf("GroupOldestTS = %v, want %v", rows[0].GroupOldestTS, wantOldest)
	}
}

// TestGroupEventsLoneMaintenanceEventNeverCollapsesByItself ports Swift's
// testALoneMaintenanceEventNeverCollapsesByItself.
func TestGroupEventsLoneMaintenanceEventNeverCollapsesByItself(t *testing.T) {
	rows := GroupEvents([]Event{ev(KindCommit, "1", "docs: a", "2026-08-19T12:00:00Z", nil)})
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	if rows[0].GroupCount != 0 {
		t.Errorf("a lone event must not report a group: GroupCount = %d", rows[0].GroupCount)
	}
}

// TestGroupEventsFeatureEventBreaksMaintenanceRun ports Swift's
// testAFeatureEventBreaksAMaintenanceRunAndStaysUngrouped.
func TestGroupEventsFeatureEventBreaksMaintenanceRun(t *testing.T) {
	events := []Event{
		ev(KindCommit, "1", "docs: a", "2026-08-19T12:00:00Z", nil),
		ev(KindCommit, "2", "feat: real work", "2026-08-19T11:00:00Z", nil),
		ev(KindCommit, "3", "docs: b", "2026-08-19T10:00:00Z", nil),
	}
	rows := GroupEvents(events)
	if len(rows) != 3 {
		t.Fatalf("feature event must split the run into three rows, got %d: %+v", len(rows), rows)
	}
	if rows[1].ID != "2" || rows[1].GroupCount != 0 {
		t.Errorf("middle row must be the ungrouped feature event: %+v", rows[1])
	}
}

// TestGroupEventsDifferentKindBreaksTheRun ports Swift's
// testADifferentKindBreaksTheRunEvenIfBothAreMaintenance.
func TestGroupEventsDifferentKindBreaksTheRun(t *testing.T) {
	events := []Event{
		ev(KindCommit, "1", "docs: a", "2026-08-19T12:00:00Z", nil),
		ev(KindCheck, "2", "still passing", "2026-08-19T11:00:00Z", boolPtr(true)),
		ev(KindCommit, "3", "docs: b", "2026-08-19T10:00:00Z", nil),
	}
	rows := GroupEvents(events)
	if len(rows) != 3 {
		t.Fatalf("a kind change must never be folded into one group, got %d: %+v", len(rows), rows)
	}
}

// TestGroupEventsDayBoundaryBreaksTheRun ports Swift's
// testADayBoundaryBreaksTheRunEvenWithinTheSameKind.
func TestGroupEventsDayBoundaryBreaksTheRun(t *testing.T) {
	events := []Event{
		ev(KindCommit, "1", "docs: a", "2026-08-19T23:50:00Z", nil),
		ev(KindCommit, "2", "docs: b", "2026-08-18T10:00:00Z", nil),
	}
	rows := GroupEvents(events)
	if len(rows) != 2 {
		t.Fatalf("a maintenance group must never swallow a day separator, got %d: %+v", len(rows), rows)
	}
	for _, r := range rows {
		if r.GroupCount != 0 {
			t.Errorf("each lone-day item must stay ungrouped: %+v", r)
		}
	}
}

// TestGroupEventsRowRepresentsNewestMember ports Swift's
// testRowTimestampIsTheGroupsFirstNewestEvent.
func TestGroupEventsRowRepresentsNewestMember(t *testing.T) {
	events := []Event{
		ev(KindCommit, "1", "docs: a", "2026-08-19T12:00:00Z", nil),
		ev(KindCommit, "2", "docs: b", "2026-08-19T10:00:00Z", nil),
	}
	rows := GroupEvents(events)
	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}
	want, _ := time.Parse(time.RFC3339, "2026-08-19T12:00:00Z")
	if !rows[0].TS.Equal(want) {
		t.Errorf("row TS = %v, want the group's newest timestamp %v", rows[0].TS, want)
	}
}

// TestGroupEventsCollapsesRepeatedSameTitleRunEvents is the J1 fix: the
// committee's "10 of 20 recent rows were stale duplicate 'autopilot
// verified/blocked' run rows, 16+ days old, no dedup at all" finding.
//
// DELIBERATE DIVERGENCE from the Swift fixture this otherwise mirrors: the
// Swift-only testAttentionAndFeatureEventsAreNeverGrouped asserted two
// identical-title "run" events NEVER fold (count stays 2), because Swift's
// groupedForDisplay only ever grouped maintenance-significance events. This
// is the whole point of GroupEvents' new rule 1 -- repeated same-title RUN
// events (feature OR attention outcome) are exactly the duplicate-run noise
// the audit named, so Go intentionally folds them where Swift's old rule
// would not.
func TestGroupEventsCollapsesRepeatedSameTitleRunEvents(t *testing.T) {
	events := []Event{
		ev(KindRun, "1", "autopilot blocked", "2026-10-29T12:00:00Z", boolPtr(false)),
		ev(KindRun, "2", "autopilot blocked", "2026-10-13T12:00:00Z", boolPtr(false)),
		ev(KindRun, "3", "autopilot blocked", "2026-09-27T12:00:00Z", boolPtr(false)),
	}
	rows := GroupEvents(events)
	if len(rows) != 1 {
		t.Fatalf("expected repeated same-title run events to collapse into 1 row, got %d: %+v", len(rows), rows)
	}
	if rows[0].GroupCount != 3 {
		t.Errorf("GroupCount = %d, want 3", rows[0].GroupCount)
	}
	if rows[0].ID != "1" {
		t.Errorf("surviving row should be the newest member (id=1), got %q", rows[0].ID)
	}
	wantOldest, _ := time.Parse(time.RFC3339, "2026-09-27T12:00:00Z")
	if !rows[0].GroupOldestTS.Equal(wantOldest) {
		t.Errorf("GroupOldestTS = %v, want %v", rows[0].GroupOldestTS, wantOldest)
	}
}

// TestGroupEventsRunGroupingRespectsTitleAndProjectBoundaries confirms the
// run-title rule does not over-fold: a different title, or the same title
// under a different project (the cross-project Gather feed interleaves
// projects), must each break the run.
func TestGroupEventsRunGroupingRespectsTitleAndProjectBoundaries(t *testing.T) {
	t.Run("different_title_breaks", func(t *testing.T) {
		events := []Event{
			ev(KindRun, "1", "autopilot verified", "2026-10-20T12:00:00Z", boolPtr(true)),
			ev(KindRun, "2", "autopilot blocked", "2026-10-19T12:00:00Z", boolPtr(false)),
		}
		if rows := GroupEvents(events); len(rows) != 2 {
			t.Fatalf("different titles must not fold, got %d: %+v", len(rows), rows)
		}
	})
	t.Run("different_project_breaks", func(t *testing.T) {
		a := ev(KindRun, "1", "autopilot verified", "2026-10-20T12:00:00Z", boolPtr(true))
		a.Project = "proj-a"
		b := ev(KindRun, "2", "autopilot verified", "2026-10-19T12:00:00Z", boolPtr(true))
		b.Project = "proj-b"
		if rows := GroupEvents([]Event{a, b}); len(rows) != 2 {
			t.Fatalf("different projects must not fold, got %d: %+v", len(rows), rows)
		}
	})
	t.Run("intervening_commit_breaks_the_run", func(t *testing.T) {
		events := []Event{
			ev(KindRun, "1", "autopilot verified", "2026-10-20T12:00:00Z", boolPtr(true)),
			ev(KindCommit, "2", "feat: real work", "2026-10-19T12:00:00Z", nil),
			ev(KindRun, "3", "autopilot verified", "2026-10-18T12:00:00Z", boolPtr(true)),
		}
		rows := GroupEvents(events)
		if len(rows) != 3 {
			t.Fatalf("an intervening non-run event must break the run, got %d: %+v", len(rows), rows)
		}
	})
}

// TestGroupEventsEmptyInput confirms the trivial boundary.
func TestGroupEventsEmptyInput(t *testing.T) {
	if rows := GroupEvents(nil); len(rows) != 0 {
		t.Errorf("expected 0 rows for nil input, got %d", len(rows))
	}
	if rows := GroupEvents([]Event{}); len(rows) != 0 {
		t.Errorf("expected 0 rows for empty input, got %d", len(rows))
	}
}
