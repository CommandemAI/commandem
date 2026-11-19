package main

// Theater synergy #2 ("Theater progress on Home and Week",
// orchestration/evidence/theater-synergies-20261029/DESIGN.md section 2):
// `commandem week --json` carries the new, additive `theater_progress`
// field. These tests pin the wire contract directly against gatherWeek
// (no registry I/O), the same level the other weekCollectors tests in
// this package already exercise.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/roadmap"
)

func legacyWeekCollectorsNoTheater() weekCollectors {
	return weekCollectors{
		inbox:     func(context.Context, time.Time) []inboxItem { return nil },
		roadmap:   func() []roadmap.MissionCard { return nil },
		reminders: func(time.Time) []Reminder { return nil },
		usage:     func(time.Time) fleetUsageReport { return fleetUsageReport{} },
		digest:    func() json.RawMessage { return nil },
		receipts:  func() []weekReceipt { return nil },
		committed: func() ([]weekCommitment, error) { return nil, nil },
		carryover: func() ([]weekCommitment, error) { return nil, nil },
	}
}

// TestWeekTheaterProgressOmittedWithoutCollector proves the field is
// additive both ways: an older/legacy weekCollectors literal (no
// theaterProgress set, same shape every pre-existing test in this package
// already builds) must round-trip unaffected -- no new SourceMS entry, and
// the JSON key must be ABSENT (not an empty array), since the design calls
// for `omitempty` specifically so a fleet with no theaters never emits a
// hollow `"theater_progress":[]`.
func TestWeekTheaterProgressOmittedWithoutCollector(t *testing.T) {
	got := gatherWeek(context.Background(), time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC), legacyWeekCollectorsNoTheater())
	if len(got.SourceMS) != 8 {
		t.Fatalf("legacy collectors changed source count: %#v", got.SourceMS)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out["theater_progress"]; ok {
		t.Fatalf("theater_progress must be omitted (omitempty) when no collector ran, got %s", out["theater_progress"])
	}
}

// TestWeekTheaterProgressSurfacesRows proves the opt-in path: when the
// collector is wired (as defaultWeekCollectors does via
// roadmap.TheaterRollup), its rows land in the snapshot and survive the
// JSON round-trip under the new key.
func TestWeekTheaterProgressSurfacesRows(t *testing.T) {
	c := legacyWeekCollectorsNoTheater()
	c.theaterProgress = func() ([]roadmap.TheaterRollupRow, error) {
		return []roadmap.TheaterRollupRow{
			{Theater: "web", Projects: []string{"Alpha", "Beta"}, MissionsDone: 2, MissionsTotal: 5, CampaignsDone: 1, CampaignsTotal: 3},
		}, nil
	}
	got := gatherWeek(context.Background(), time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC), c)
	if len(got.SourceMS) != 9 {
		t.Fatalf("theaterProgress collector did not register its own SourceMS entry: %#v", got.SourceMS)
	}
	if len(got.TheaterProgress) != 1 || got.TheaterProgress[0].Theater != "web" {
		t.Fatalf("TheaterProgress = %+v, want one web row", got.TheaterProgress)
	}
	if got.TheaterProgress[0].MissionsDone != 2 || got.TheaterProgress[0].MissionsTotal != 5 {
		t.Fatalf("TheaterProgress row = %+v, want missions 2/5", got.TheaterProgress[0])
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if _, ok := out["theater_progress"]; !ok {
		t.Fatal("theater_progress key missing from JSON despite non-empty rows")
	}
}

// TestWeekTheaterProgressSourceErrorSurfaces proves a collector error (e.g.
// a corrupt registry read) is disclosed in SourceErrors rather than
// silently dropped -- the same discipline every other optional source
// (experiments, committed, carryover) already holds.
func TestWeekTheaterProgressSourceErrorSurfaces(t *testing.T) {
	c := legacyWeekCollectorsNoTheater()
	c.theaterProgress = func() ([]roadmap.TheaterRollupRow, error) {
		return nil, errors.New("registry load failed")
	}
	got := gatherWeek(context.Background(), time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC), c)
	if got.SourceErrors["theater_progress"] != "registry load failed" {
		t.Fatalf("SourceErrors = %#v, want theater_progress populated", got.SourceErrors)
	}
	if got.TheaterProgress != nil {
		t.Fatalf("TheaterProgress = %+v, want nil on error", got.TheaterProgress)
	}
}
