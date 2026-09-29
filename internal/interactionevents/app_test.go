package interactionevents

import (
	"testing"
	"time"
)

func appEvent(id, stage, source, surface, outcome string, elapsed int64) Event {
	return Event{
		SchemaVersion: SchemaVersion, ID: id, Family: "app", Stage: stage,
		Source: source, Surface: surface, Outcome: outcome, ElapsedMS: elapsed,
		ObservedAt: time.Unix(10, 0).UTC(), Producer: "macos_app",
		AppVersion: "1.2.3", AppBuild: "45", AppRevision: "abcdef01",
		Redaction: "content-free",
	}
}

func TestAppContractRequiresReleaseAndFixedCategories(t *testing.T) {
	valid := appEvent("launch-1", "first_usable", "process", "chat", "ready", 250)
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid app event: %v", err)
	}
	for name, mutate := range map[string]func(*Event){
		"release": func(e *Event) { e.AppRevision = "" },
		"stage":   func(e *Event) { e.Stage = "arbitrary" },
		"source":  func(e *Event) { e.Source = "private-path" },
		"surface": func(e *Event) { e.Surface = "custom-pane" },
		"outcome": func(e *Event) { e.Outcome = "free form" },
	} {
		t.Run(name, func(t *testing.T) {
			event := valid
			mutate(&event)
			if err := event.Validate(); err == nil {
				t.Fatalf("invalid %s accepted: %+v", name, event)
			}
		})
	}
}

func TestAppMetricsRequireJoinedLifecycleStartsAndGroupByRelease(t *testing.T) {
	events := []Event{
		appEvent("launch-1", "launched", "process", "app", "started", 0),
		appEvent("launch-1", "launch_ready", "process", "app", "ready", 80),
		appEvent("launch-1", "first_usable", "process", "chat", "ready", 240),
		appEvent("switch-1", "project_switch_started", "project_switch", "app", "started", 0),
		appEvent("switch-1", "pane_ready", "project_switch", "diff", "ready", 35),
		appEvent("orphan-switch", "pane_ready", "project_switch", "chat", "ready", 1),
		appEvent("pane-1", "pane_load_started", "pane_load", "roadmap", "started", 0),
		appEvent("pane-1", "pane_ready", "pane_load", "roadmap", "ready", 55),
		appEvent("pressure-1", "pressure_started", "memory_pressure", "app", "warning", 0),
		appEvent("pressure-1", "pressure_recovered", "memory_pressure", "app", "recovered", 500),
		appEvent("orphan-pressure", "pressure_recovered", "thermal_pressure", "app", "nominal", 4),
		appEvent("launch-1", "terminated", "process", "app", "graceful", 1_000),
		appEvent("launch-2", "recovered", "launch_marker", "app", "abnormal_previous", 0),
	}
	events[len(events)-1].ParentID = "crashed-launch"
	// Replayed rows do not inflate exact-ID completions.
	events = append(events,
		appEvent("launch-1", "launch_ready", "process", "app", "ready", 80),
		appEvent("switch-1", "pane_ready", "project_switch", "diff", "ready", 35),
		appEvent("pane-1", "pane_ready", "pane_load", "roadmap", "ready", 55),
		appEvent("pressure-1", "pressure_recovered", "memory_pressure", "app", "recovered", 500),
	)

	metrics := buildAppMetrics(events)
	if metrics == nil || len(metrics.Releases) != 1 {
		t.Fatalf("metrics=%+v", metrics)
	}
	r := metrics.Releases[0]
	if r.Launches != 1 || r.LaunchReady != 1 || r.FirstUsable != 1 || r.FirstUsableP50MS != 240 {
		t.Fatalf("launch metrics=%+v", r)
	}
	if r.ProjectSwitchStarts != 1 || r.ProjectSwitchReady != 1 || r.ProjectSwitchP50MS != 35 ||
		r.PaneLoadStarts != 1 || r.PaneReady != 1 || r.PaneLoadP50MS != 55 {
		t.Fatalf("pane metrics=%+v", r)
	}
	if r.PressureEpisodes != 1 || r.PressureRecoveries != 1 || r.GracefulTerminations != 1 || r.AbnormalRecoveries != 1 {
		t.Fatalf("outcome metrics=%+v", r)
	}

	other := appEvent("other", "launched", "process", "app", "started", 0)
	other.AppBuild = "46"
	grouped := buildAppMetrics(append(events, other))
	if grouped == nil || len(grouped.Releases) != 2 {
		t.Fatalf("release cohorts=%+v", grouped)
	}
}
