package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func TestGatherObserveRunsAllSourcesConcurrentlyAndSortsSignals(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	collectors := observeCollectors{}
	for i, source := range observeSourceOrder {
		i, source := i, source
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) {
			time.Sleep(40 * time.Millisecond)
			severity := "info"
			if i == 3 {
				severity = "critical"
			}
			return []observeSignal{{
				ID: source + ":one", Source: source, Kind: "fixture", State: "observed", Severity: severity,
				Summary: source, Evidence: "fixture", ObservedAt: now.Add(time.Duration(i) * time.Minute),
				FreshUntil: now.Add(time.Hour), References: signalRefs(), Actions: signalActions(),
			}}, nil
		}
	}
	started := time.Now()
	got := gatherObserve(context.Background(), now, collectors)
	if elapsed := time.Since(started); elapsed >= 180*time.Millisecond {
		t.Fatalf("collectors appear sequential: %s", elapsed)
	}
	if got.SchemaVersion != observeSchemaVersion || !got.GeneratedAt.Equal(now) {
		t.Fatalf("snapshot identity = schema %d at %s", got.SchemaVersion, got.GeneratedAt)
	}
	if len(got.Sources) != len(observeSourceOrder) || len(got.Signals) != len(observeSourceOrder) {
		t.Fatalf("sources/signals = %d/%d", len(got.Sources), len(got.Signals))
	}
	if got.Signals[0].Source != "capacity" || got.Signals[0].Severity != "critical" {
		t.Fatalf("critical signal must sort first: %#v", got.Signals[0])
	}
	if got.Signals[1].Source != "receipts" { // newest info signal first
		t.Fatalf("info signals must sort newest first: %#v", got.Signals)
	}
}

func TestGatherObservePreservesPartialSignalsAndNamesSourceError(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	boom := errors.New("fleet registry unreadable")
	collectors := observeCollectors{}
	for _, source := range observeSourceOrder {
		source := source
		collectors[source] = func(context.Context, time.Time) ([]observeSignal, error) {
			if source == "fleet" {
				return []observeSignal{{
					ID: "node:last-known", Source: source, Kind: "node", State: "unknown", Severity: "warning",
					Summary: "last known node", Evidence: "cached", ObservedAt: now, FreshUntil: now,
					References: signalRefs(), Actions: signalActions(),
				}}, boom
			}
			return nil, nil
		}
	}
	got := gatherObserve(context.Background(), now, collectors)
	if len(got.Signals) != 1 || got.Sources["fleet"].Error != boom.Error() || got.Sources["fleet"].Count != 1 {
		t.Fatalf("partial snapshot = %#v", got)
	}
	for _, source := range observeSourceOrder {
		if _, ok := got.Sources[source]; !ok {
			t.Fatalf("missing source status for %q", source)
		}
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["signals"] == nil || wire["sources"] == nil {
		t.Fatalf("empty collections must remain present: %s", b)
	}
}

func TestGatherObserveReportsMissingCollectorWithoutDroppingOtherSources(t *testing.T) {
	now := time.Date(2026, 9, 22, 12, 0, 0, 0, time.UTC)
	got := gatherObserve(context.Background(), now, observeCollectors{
		"runs": func(context.Context, time.Time) ([]observeSignal, error) {
			return []observeSignal{{ID: "run:one", Source: "runs", Severity: "info", ObservedAt: now}}, nil
		},
	})
	if len(got.Signals) != 1 {
		t.Fatalf("signals = %#v", got.Signals)
	}
	if got.Sources["approvals"].Error != "collector unavailable" {
		t.Fatalf("missing collector status = %#v", got.Sources["approvals"])
	}
	if got.Signals[0].References == nil || got.Signals[0].Actions == nil || got.Signals[0].FreshUntil.IsZero() {
		t.Fatalf("signal collections/freshness were not normalized: %#v", got.Signals[0])
	}
}

func TestObserveRunActionsAdvertiseOnlyExecutableRetries(t *testing.T) {
	local := &agents.AgentRun{Phase: agents.Failed}
	if got := observeRunActions(local); len(got) != 2 || got[1] != "retry" {
		t.Fatalf("local failed actions = %#v", got)
	}
	orchestrated := &agents.AgentRun{Phase: agents.Failed, Kind: "conduct"}
	if got := observeRunActions(orchestrated); len(got) != 1 || got[0] != "open" {
		t.Fatalf("orchestrated failed actions = %#v", got)
	}
	fleetRun := &agents.AgentRun{Phase: agents.Killed, Node: "lab"}
	if got := observeRunActions(fleetRun); len(got) != 1 || got[0] != "open" {
		t.Fatalf("fleet killed actions = %#v", got)
	}
}
