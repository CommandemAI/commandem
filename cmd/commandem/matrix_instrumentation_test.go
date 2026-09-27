package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

func TestRecordSessionIdentityMeasuresWithoutMutatingInput(t *testing.T) {
	data := []sessiongraph.SessionData{
		{Source: "codex", Account: "a", ID: "same", Title: "first"},
		{Source: "codex", Account: "a", ID: "same", Title: "duplicate"},
		{Source: "codex", Account: "b", ID: "same", Title: "other account"},
		{Source: "claude", Account: "a", ID: "same", Title: "other provider"},
	}
	before := append([]sessiongraph.SessionData(nil), data...)
	stats := &sessiongraph.BuildStats{}
	recordSessionIdentity(stats, data)
	if stats.SessionsFound != 4 || stats.UniqueSessions != 3 || stats.DuplicateDiscoveries != 1 {
		t.Fatalf("stats=%+v", stats)
	}
	if len(data) != len(before) {
		t.Fatalf("instrumentation changed input length: %d -> %d", len(before), len(data))
	}
	for i := range data {
		if !reflect.DeepEqual(data[i], before[i]) {
			t.Fatalf("input[%d] changed: before=%+v after=%+v", i, before[i], data[i])
		}
	}
}

func TestRecordProfileStatsAggregatesAndSeparatesFeatureTime(t *testing.T) {
	stats := &sessiongraph.BuildStats{}
	recordProfileStats(stats, "codex", "profile-a", 10*time.Millisecond, sessiongraph.InventoryMetrics{RootsScanned: 1, FilesScanned: 5, FeatureUS: 4000}, 2)
	recordProfileStats(stats, "codex", "profile-a", 8*time.Millisecond, sessiongraph.InventoryMetrics{RootsScanned: 1, FilesScanned: 3, FeatureUS: 3000}, 1)
	if len(stats.Profiles) != 1 {
		t.Fatalf("profiles=%+v", stats.Profiles)
	}
	p := stats.Profiles[0]
	if p.InventoryUS != 11000 || p.FeaturesUS != 7000 || p.RootsScanned != 2 || p.FilesScanned != 8 || p.SessionsFound != 3 {
		t.Fatalf("profile=%+v", p)
	}
	if stats.InventoryUS != p.InventoryUS || stats.FeaturesUS != p.FeaturesUS || stats.RootsScanned != 2 || stats.FilesScanned != 8 {
		t.Fatalf("totals=%+v", stats)
	}

	// Independently rounded subspans may be longer than a tiny wall duration;
	// attribution clamps inventory to zero instead of reporting negative time.
	recordProfileStats(stats, "gemini", "default", time.Microsecond, sessiongraph.InventoryMetrics{FeatureUS: 2}, 0)
	if got := stats.Profiles[1].InventoryUS; got != 0 {
		t.Fatalf("clamped inventory_us=%d", got)
	}
}
