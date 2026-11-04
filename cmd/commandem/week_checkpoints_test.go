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

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestBuildWeekCheckpointsStatesAndOrder(t *testing.T) {
	now := time.Date(2026, 11, 4, 9, 30, 0, 0, time.Local)
	items := []weekCommitment{
		{Ref: "P@m-00000001", Project: "P", Mission: 1, Title: "Past", Status: "now"},
		{Ref: "P@m-00000002", Project: "P", Mission: 2, Title: "Today", Status: "now"},
		{Ref: "P@m-00000003", Project: "P", Mission: 3, Title: "Later", Status: "next"},
		{Ref: "P@m-00000004", Project: "P", Mission: 4, Title: "Finished early", Status: "done"},
		{Ref: "P@m-00000005", Project: "P", Mission: 5, Title: "Undated", Status: "now"},
		{Ref: "P@m-00000006", Project: "P", Mission: 6, Title: "Gone", Missing: true},
		{Ref: "P@m-00000007", Project: "P", Mission: 7, Title: "Typo", Status: "now"},
		{Ref: "P@m-00000008", Project: "P", Mission: 8, Title: "Late but done", Status: "done"},
	}
	due := map[string]string{
		"P@m-00000001": "2026-11-03", "P@m-00000002": "2026-11-04", "P@m-00000003": "2026-11-05",
		"P@m-00000004": "2026-11-05", "P@m-00000006": "2026-11-04", "P@m-00000007": "11/05",
		"P@m-00000008": "2026-11-03",
	}
	got, bad := buildWeekCheckpoints(items, func(i weekCommitment) string { return due[i.Ref] }, now)
	if len(bad) != 1 || !strings.Contains(bad[0], "P@m-00000007") || !strings.Contains(bad[0], "11/05") {
		t.Fatalf("unreadable = %#v", bad)
	}
	type row struct {
		ref, state string
		days       int
	}
	var rows []row
	for _, c := range got {
		rows = append(rows, row{c.Ref, c.State, c.Days})
	}
	want := []row{
		{"P@m-00000001", "overdue", -1},
		{"P@m-00000002", "due_today", 0},
		{"P@m-00000003", "upcoming", 1},
		{"P@m-00000008", "done", -1},
		{"P@m-00000004", "done", 1},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %#v", rows)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("row %d = %#v, want %#v", i, rows[i], want[i])
		}
	}
	if got[0].Due != "2026-11-03" || got[0].Title != "Past" || got[0].Project != "P" || got[0].Mission != 1 {
		t.Fatalf("fields = %#v", got[0])
	}
}

func TestBuildWeekCheckpointsEmptyIsNonNil(t *testing.T) {
	if got, bad := buildWeekCheckpoints(nil, nil, time.Now()); got == nil || len(got) != 0 || len(bad) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestGatherWeekEmitsCheckpointsFromCommittedAndCarryover(t *testing.T) {
	now := time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local)
	c := legacyWeekCollectorsNoTheater()
	c.committed = func() ([]weekCommitment, error) {
		return []weekCommitment{{Ref: "P@m-00000001", Project: "P", Mission: 1, Title: "A", Status: "now"}}, nil
	}
	c.carryover = func() ([]weekCommitment, error) {
		return []weekCommitment{{Ref: "P@m-00000002", Project: "P", Mission: 2, Title: "B", Status: "next"}}, nil
	}
	c.missionDue = func(i weekCommitment) string {
		return map[string]string{"P@m-00000001": "2026-11-03", "P@m-00000002": "2026-11-02"}[i.Ref]
	}
	got := gatherWeek(context.Background(), now, c)
	if len(got.Checkpoints) != 2 || got.Checkpoints[0].State != "overdue" || got.Checkpoints[1].State != "due_today" {
		t.Fatalf("checkpoints = %#v", got.Checkpoints)
	}
	raw, _ := json.Marshal(got)
	if !strings.Contains(string(raw), `"checkpoints":[{"ref":"P@m-00000002"`) {
		t.Fatalf("json = %s", raw)
	}
}

func TestGatherWeekWithoutDueCollectorKeepsLegacyShape(t *testing.T) {
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.UTC), legacyWeekCollectorsNoTheater())
	if got.Checkpoints == nil || len(got.Checkpoints) != 0 || len(got.SourceMS) != 8 {
		t.Fatalf("checkpoints=%#v source_ms=%v", got.Checkpoints, got.SourceMS)
	}
	raw, _ := json.Marshal(got)
	if !strings.Contains(string(raw), `"checkpoints":[]`) {
		t.Fatalf("json = %s", raw)
	}
}

func TestWeekMissionDueReadsCommittedMissionDueOnly(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	dir := t.TempDir()
	manifest := `name = "DueFixture"

[[mission]]
id = "m-11111111"
title = "Demo"
status = "now"
due = "2026-11-05"

[[mission]]
id = "m-22222222"
title = "Undated"
status = "now"
`
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "DueFixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	lookup := weekMissionDueLookup()
	if got := lookup(weekCommitment{Ref: "DueFixture@m-11111111", Project: "DueFixture", Title: "Demo"}); got != "2026-11-05" {
		t.Fatalf("due = %q", got)
	}
	if got := lookup(weekCommitment{Ref: "DueFixture@m-22222222", Project: "DueFixture", Title: "Undated"}); got != "" {
		t.Fatalf("undated due = %q", got)
	}
	if got := lookup(weekCommitment{Ref: "DueFixture@m-11111111", Project: "DueFixture", Title: "Renamed since"}); got != "" {
		t.Fatalf("drifted title must not borrow a date, got %q", got)
	}
	if got := lookup(weekCommitment{Ref: "Nope@m-11111111", Project: "Nope", Title: "Demo"}); got != "" {
		t.Fatalf("unknown project due = %q", got)
	}
}

func TestWeekCheckpointLineIsOneShortLine(t *testing.T) {
	cases := map[string]string{
		"overdue":   "Nov 3 overdue 1d  Demo (P)",
		"due_today": "Nov 3 due today  Demo (P)",
		"upcoming":  "Nov 3 in 2d  Demo (P)",
		"done":      "Nov 3 done  Demo (P)",
	}
	days := map[string]int{"overdue": -1, "due_today": 0, "upcoming": 2, "done": 0}
	for state, want := range cases {
		got := weekCheckpointLine(weekCheckpoint{Project: "P", Title: "Demo", Due: "2026-11-03", State: state, Days: days[state]})
		if got != want {
			t.Fatalf("%s: %q want %q", state, got, want)
		}
	}
}

func TestBuildWeekCheckpointsDedupesByRefFirstWins(t *testing.T) {
	now := time.Date(2026, 11, 4, 9, 0, 0, 0, time.Local)
	items := []weekCommitment{
		{Ref: "P@m-00000001", Project: "P", Mission: 1, Title: "Same", Status: "now"},
		{Ref: "P@m-00000001", Project: "P", Mission: 1, Title: "Same", Status: "done"},
	}
	got, _ := buildWeekCheckpoints(items, func(weekCommitment) string { return "2026-11-04" }, now)
	if len(got) != 1 || got[0].State != checkpointToday {
		t.Fatalf("got %#v", got)
	}
}

func TestBuildWeekCheckpointsReportsMalformedDates(t *testing.T) {
	now := time.Date(2026, 11, 4, 9, 0, 0, 0, time.Local)
	items := []weekCommitment{
		{Ref: "P@m-00000001", Project: "P", Title: "Short", Status: "now"},
		{Ref: "P@m-00000002", Project: "P", Title: "Impossible", Status: "now"},
		{Ref: "P@m-00000003", Project: "P", Title: "Fine", Status: "now"},
	}
	due := map[string]string{"P@m-00000001": "2026-11-3", "P@m-00000002": "2026-11-31", "P@m-00000003": "2026-11-05"}
	got, bad := buildWeekCheckpoints(items, func(i weekCommitment) string { return due[i.Ref] }, now)
	if len(got) != 1 || len(bad) != 2 {
		t.Fatalf("got %#v bad %#v", got, bad)
	}
}

func checkpointCollectors(due func(weekCommitment) string) weekCollectors {
	c := legacyWeekCollectorsNoTheater()
	c.committed = func() ([]weekCommitment, error) {
		return []weekCommitment{{Ref: "P@m-00000001", Project: "P", Mission: 1, Title: "A", Status: "now"}}, nil
	}
	c.missionDue = due
	return c
}

func TestGatherWeekReportsUnreadableDueInSourceErrors(t *testing.T) {
	c := checkpointCollectors(func(weekCommitment) string { return "2026-11-31" })
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local), c)
	msg := got.SourceErrors["checkpoints"]
	if !strings.Contains(msg, "unreadable") || !strings.Contains(msg, "P@m-00000001") || strings.Contains(msg, weekUnavailableMarker) {
		t.Fatalf("source_errors = %#v", got.SourceErrors)
	}
	if len(got.Checkpoints) != 0 {
		t.Fatalf("checkpoints = %#v", got.Checkpoints)
	}
}

func TestGatherWeekMarksCheckpointsUnavailableWhenCommittedDidNotLoad(t *testing.T) {
	c := checkpointCollectors(func(weekCommitment) string { return "2026-11-05" })
	c.committed = func() ([]weekCommitment, error) { return nil, errors.New("corrupt Week state") }
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local), c)
	if !strings.Contains(got.SourceErrors["checkpoints"], weekUnavailableMarker) {
		t.Fatalf("source_errors = %#v", got.SourceErrors)
	}
}

func TestGatherWeekBoundsSlowDueLookup(t *testing.T) {
	old := weekCheckpointBudget
	weekCheckpointBudget = 50 * time.Millisecond
	defer func() { weekCheckpointBudget = old }()
	release := make(chan struct{})
	defer close(release)
	c := checkpointCollectors(func(weekCommitment) string { <-release; return "2026-11-05" })
	started := time.Now()
	got := gatherWeek(context.Background(), time.Date(2026, 11, 3, 12, 0, 0, 0, time.Local), c)
	if time.Since(started) > 2*time.Second {
		t.Fatalf("lookup was not bounded: %s", time.Since(started))
	}
	if !strings.Contains(got.SourceErrors["checkpoints"], weekUnavailableMarker) || got.Checkpoints == nil || len(got.Checkpoints) != 0 {
		t.Fatalf("source_errors = %#v checkpoints = %#v", got.SourceErrors, got.Checkpoints)
	}
}
