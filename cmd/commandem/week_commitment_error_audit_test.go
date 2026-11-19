package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestAuditWeekUnreadableManifestDoesNotDropCommitments(t *testing.T) {
	dir := roleFixture(t, "[[mission]]\nid=\"m-11111111\"\ntitle=\"fixture\"\nstatus=\"now\"\n")
	now := time.Now()
	item := weekCommitment{Ref: "role-fixture@m-11111111", Project: "role-fixture", Mission: 1, Title: "fixture", Status: "now"}
	currentWeek := isoWeekID(now)
	previousWeek := isoWeekID(now.AddDate(0, 0, -7))
	for _, week := range []string{currentWeek, previousWeek} {
		if err := saveWeekState(weekState{SchemaVersion: weekSchemaVersion, Week: week, Committed: []weekCommitment{item}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte("[broken"), 0600); err != nil {
		t.Fatal(err)
	}
	items, err := defaultWeekCollectors(now).committed()
	if err == nil {
		t.Error("unreadable commitment manifest cause discarded")
	}
	if len(items) != 1 || items[0].Missing {
		t.Error("unreadable manifest declared captured commitment missing")
	}
	if len(items) == 1 {
		review := buildWeekReview(items, []weekReceipt{{RunID: "prior-receipt", RoadmapRefs: []string{item.Ref}}})
		if len(review) != 1 || review[0].Status != "not_checked" {
			t.Error("unavailable Mission source produces a completion verdict")
		}
	}
	if planItems, planErr := defaultPlanCollectors(now).committed(); planErr == nil || len(planItems) != 1 || planItems[0].Missing {
		t.Error("Plan loses the same commitment read failure")
	}
	if err := os.Remove(weekStatePath(currentWeek)); err != nil {
		t.Fatal(err)
	}
	count, err := rollWeekCommitments(now)
	if err == nil || count != 0 {
		t.Error("rollover silently accepted unreadable commitment scope")
	}
	if _, err := os.Stat(weekStatePath(currentWeek)); !os.IsNotExist(err) {
		t.Error("rollover wrote incomplete current-week state")
	}
	previous, err := loadWeekState(previousWeek)
	if err != nil || len(previous.Committed) != 1 || previous.Committed[0].Ref != item.Ref {
		t.Error("captured source commitment changed")
	}
}

func TestAuditWeekGenuinelyAbsentManifestRemainsMissing(t *testing.T) {
	dir := roleFixture(t, "")
	now := time.Now()
	item := weekCommitment{Ref: "role-fixture@m-11111111", Project: "role-fixture", Title: "fixture", Status: "now"}
	for _, week := range []string{isoWeekID(now), isoWeekID(now.AddDate(0, 0, -7))} {
		if err := saveWeekState(weekState{SchemaVersion: weekSchemaVersion, Week: week, Committed: []weekCommitment{item}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(filepath.Join(dir, registry.ManifestName)); err != nil {
		t.Fatal(err)
	}
	items, err := defaultWeekCollectors(now).committed()
	if err != nil || len(items) != 1 || !items[0].Missing || items[0].SourceError != "" {
		t.Errorf("genuine absence became unavailable: err=%v rows=%+v", err, items)
	}
	if count, err := rollWeekCommitments(now); err != nil || count != 0 {
		t.Errorf("known missing rollover behavior changed: count=%d err=%v", count, err)
	}
}
