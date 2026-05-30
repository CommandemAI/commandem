package main

import (
	"testing"
	"time"
)

func TestClusterSessionsEmpty(t *testing.T) {
	sessions := clusterSessions(nil)
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions for nil input, got %d", len(sessions))
	}
	sessions = clusterSessions([]time.Time{})
	if len(sessions) != 0 {
		t.Errorf("expected 0 sessions for empty input, got %d", len(sessions))
	}
}

func TestClusterSessionsSingleCommit(t *testing.T) {
	now := time.Now()
	sessions := clusterSessions([]time.Time{now})
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session, got %d", len(sessions))
	}
	if sessions[0].Commits != 1 {
		t.Errorf("expected 1 commit, got %d", sessions[0].Commits)
	}
	// Single-commit session should have 15-min floor duration.
	if sessions[0].Duration() != 15*time.Minute {
		t.Errorf("expected 15m floor, got %v", sessions[0].Duration())
	}
}

func TestClusterSessionsWithinGap(t *testing.T) {
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	stamps := []time.Time{
		base,
		base.Add(10 * time.Minute),
		base.Add(20 * time.Minute),
		base.Add(25 * time.Minute),
	}
	sessions := clusterSessions(stamps)
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (all within gap), got %d", len(sessions))
	}
	if sessions[0].Commits != 4 {
		t.Errorf("expected 4 commits, got %d", sessions[0].Commits)
	}
	// Duration is 25 min, above the 15-min floor.
	want := 25 * time.Minute
	if sessions[0].Duration() != want {
		t.Errorf("expected %v duration, got %v", want, sessions[0].Duration())
	}
}

func TestClusterSessionsMultipleSessions(t *testing.T) {
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	stamps := []time.Time{
		base,
		base.Add(10 * time.Minute),
		// 2-hour gap creates a new session.
		base.Add(2*time.Hour + 10*time.Minute),
		base.Add(2*time.Hour + 30*time.Minute),
		base.Add(2*time.Hour + 50*time.Minute),
	}
	sessions := clusterSessions(stamps)
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(sessions))
	}
	if sessions[0].Commits != 2 {
		t.Errorf("session 0: expected 2 commits, got %d", sessions[0].Commits)
	}
	if sessions[1].Commits != 3 {
		t.Errorf("session 1: expected 3 commits, got %d", sessions[1].Commits)
	}
}

func TestClusterSessionsExactGapBoundary(t *testing.T) {
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	stamps := []time.Time{
		base,
		base.Add(30 * time.Minute), // exactly at the gap boundary
	}
	sessions := clusterSessions(stamps)
	// 30-min gap equals sessionGap, so they should be in the same session.
	if len(sessions) != 1 {
		t.Fatalf("expected 1 session (gap == threshold means same session), got %d", len(sessions))
	}
}

func TestClusterSessionsJustOverGap(t *testing.T) {
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	stamps := []time.Time{
		base,
		base.Add(30*time.Minute + 1*time.Second), // just over the gap
	}
	sessions := clusterSessions(stamps)
	if len(sessions) != 2 {
		t.Fatalf("expected 2 sessions (gap > threshold), got %d", len(sessions))
	}
}

func TestTotalDuration(t *testing.T) {
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	sessions := []workSession{
		{Start: base, End: base.Add(45 * time.Minute), Commits: 3}, // 45 min
		{Start: base, End: base, Commits: 1},                       // floor: 15 min
	}
	total := totalDuration(sessions)
	want := 60 * time.Minute
	if total != want {
		t.Errorf("expected %v, got %v", want, total)
	}
}

func TestSessionDurationFloor(t *testing.T) {
	base := time.Date(2026, 5, 20, 10, 0, 0, 0, time.UTC)
	s := workSession{Start: base, End: base.Add(5 * time.Minute), Commits: 2}
	// 5 min is below the 15-min floor.
	if s.Duration() != 15*time.Minute {
		t.Errorf("expected 15m floor, got %v", s.Duration())
	}
}

func TestParsePeriodDays(t *testing.T) {
	before := time.Now()
	since, err := parsePeriod("7d")
	after := time.Now()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// Should be roughly 7 days ago.
	diff := before.Sub(since)
	if diff < 6*24*time.Hour || diff > 8*24*time.Hour {
		t.Errorf("7d should be ~7 days ago; got diff %v", diff)
	}
	_ = after
}

func TestParsePeriodGoDuration(t *testing.T) {
	_, err := parsePeriod("168h")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestParsePeriodInvalid(t *testing.T) {
	_, err := parsePeriod("bogus")
	if err == nil {
		t.Error("expected error for invalid period")
	}
}

func TestFormatDuration(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{15 * time.Minute, "15m"},
		{90 * time.Minute, "1h 30m"},
		{2*time.Hour + 5*time.Minute, "2h 5m"},
	}
	for _, tt := range tests {
		got := formatDuration(tt.d)
		if got != tt.want {
			t.Errorf("formatDuration(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}
