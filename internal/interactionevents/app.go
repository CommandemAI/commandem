package interactionevents

import (
	"errors"
	"fmt"
	"sort"
)

var appStages = stringSet([]string{
	"launched", "launch_ready", "first_usable",
	"project_switch_started", "pane_load_started", "pane_ready",
	"pressure_started", "pressure_recovered",
	"termination_requested", "terminated", "recovered",
})

var appSources = stringSet([]string{
	"process", "project_switch", "pane_load", "memory_pressure",
	"thermal_pressure", "launch_marker",
})

var appSurfaces = stringSet([]string{
	"app", "chat", "files", "search", "log", "activity", "history", "graph",
	"diff", "shell", "config", "stats", "actions", "roadmap", "board", "notes", "links",
})

var appOutcomes = stringSet([]string{
	"started", "ready", "graceful", "abnormal_previous", "warning", "critical",
	"serious", "nominal", "recovered",
})

func validateAppEvent(event Event) error {
	if !appStages[event.Stage] {
		return fmt.Errorf("unknown app stage %q", event.Stage)
	}
	if !appSources[event.Source] {
		return fmt.Errorf("unknown app source %q", event.Source)
	}
	if !appSurfaces[event.Surface] {
		return fmt.Errorf("unknown app surface %q", event.Surface)
	}
	if !appOutcomes[event.Outcome] {
		return fmt.Errorf("unknown app outcome %q", event.Outcome)
	}
	if event.AppVersion == "" || event.AppBuild == "" || event.AppRevision == "" {
		return errors.New("app_version, app_build, and app_revision are required for app events")
	}
	return nil
}

type AppReleaseMetrics struct {
	Version              string `json:"version"`
	Build                string `json:"build"`
	Revision             string `json:"revision"`
	Launches             int    `json:"launches"`
	LaunchReady          int    `json:"launch_ready"`
	FirstUsable          int    `json:"first_usable"`
	LaunchReadyP50MS     int64  `json:"launch_ready_p50_ms"`
	LaunchReadyP95MS     int64  `json:"launch_ready_p95_ms"`
	FirstUsableP50MS     int64  `json:"first_usable_p50_ms"`
	FirstUsableP95MS     int64  `json:"first_usable_p95_ms"`
	ProjectSwitchStarts  int    `json:"project_switch_starts"`
	ProjectSwitchReady   int    `json:"project_switch_ready"`
	ProjectSwitchP50MS   int64  `json:"project_switch_p50_ms"`
	ProjectSwitchP95MS   int64  `json:"project_switch_p95_ms"`
	PaneLoadStarts       int    `json:"pane_load_starts"`
	PaneReady            int    `json:"pane_ready"`
	PaneLoadP50MS        int64  `json:"pane_load_p50_ms"`
	PaneLoadP95MS        int64  `json:"pane_load_p95_ms"`
	PressureEpisodes     int    `json:"pressure_episodes"`
	PressureRecoveries   int    `json:"pressure_recoveries"`
	GracefulTerminations int    `json:"graceful_terminations"`
	AbnormalRecoveries   int    `json:"abnormal_recoveries"`
}

type AppMetrics struct {
	Releases []AppReleaseMetrics `json:"releases"`
}

type appReleaseAccumulator struct {
	metrics         AppReleaseMetrics
	launchReady     []int64
	firstUsable     []int64
	projectSwitch   []int64
	paneLoad        []int64
	launched        map[string]bool
	projectStarted  map[string]bool
	paneStarted     map[string]bool
	pressureStarted map[string]bool
	launchReadied   map[string]bool
	firstUsableSeen map[string]bool
	projectReadied  map[string]bool
	paneReadied     map[string]bool
	pressureEnded   map[string]bool
	terminated      map[string]bool
	recovered       map[string]bool
}

func buildAppMetrics(events []Event) *AppMetrics {
	if len(events) == 0 {
		return nil
	}
	byRelease := map[string]*appReleaseAccumulator{}
	for _, event := range events {
		key := event.AppVersion + "\x00" + event.AppBuild + "\x00" + event.AppRevision
		a := byRelease[key]
		if a == nil {
			a = &appReleaseAccumulator{
				metrics:  AppReleaseMetrics{Version: event.AppVersion, Build: event.AppBuild, Revision: event.AppRevision},
				launched: map[string]bool{}, projectStarted: map[string]bool{}, paneStarted: map[string]bool{},
				pressureStarted: map[string]bool{}, launchReadied: map[string]bool{},
				firstUsableSeen: map[string]bool{}, projectReadied: map[string]bool{},
				paneReadied: map[string]bool{}, pressureEnded: map[string]bool{},
				terminated: map[string]bool{}, recovered: map[string]bool{},
			}
			byRelease[key] = a
		}
		switch event.Stage {
		case "launched":
			if !a.launched[event.ID] {
				a.launched[event.ID] = true
				a.metrics.Launches++
			}
		case "launch_ready":
			if a.launched[event.ID] && !a.launchReadied[event.ID] {
				a.launchReadied[event.ID] = true
				a.metrics.LaunchReady++
				a.launchReady = append(a.launchReady, event.ElapsedMS)
			}
		case "first_usable":
			if a.launched[event.ID] && !a.firstUsableSeen[event.ID] {
				a.firstUsableSeen[event.ID] = true
				a.metrics.FirstUsable++
				a.firstUsable = append(a.firstUsable, event.ElapsedMS)
			}
		case "project_switch_started":
			if !a.projectStarted[event.ID] {
				a.projectStarted[event.ID] = true
				a.metrics.ProjectSwitchStarts++
			}
		case "pane_load_started":
			if !a.paneStarted[event.ID] {
				a.paneStarted[event.ID] = true
				a.metrics.PaneLoadStarts++
			}
		case "pane_ready":
			if event.Source == "project_switch" && a.projectStarted[event.ID] && !a.projectReadied[event.ID] {
				a.projectReadied[event.ID] = true
				a.metrics.ProjectSwitchReady++
				a.projectSwitch = append(a.projectSwitch, event.ElapsedMS)
			}
			if event.Source == "pane_load" && a.paneStarted[event.ID] && !a.paneReadied[event.ID] {
				a.paneReadied[event.ID] = true
				a.metrics.PaneReady++
				a.paneLoad = append(a.paneLoad, event.ElapsedMS)
			}
		case "pressure_started":
			if !a.pressureStarted[event.ID] {
				a.pressureStarted[event.ID] = true
				a.metrics.PressureEpisodes++
			}
		case "pressure_recovered":
			if a.pressureStarted[event.ID] && !a.pressureEnded[event.ID] {
				a.pressureEnded[event.ID] = true
				a.metrics.PressureRecoveries++
			}
		case "terminated":
			if event.Outcome == "graceful" && a.launched[event.ID] && !a.terminated[event.ID] {
				a.terminated[event.ID] = true
				a.metrics.GracefulTerminations++
			}
		case "recovered":
			if event.Outcome == "abnormal_previous" && event.ParentID != "" && !a.recovered[event.ParentID] {
				a.recovered[event.ParentID] = true
				a.metrics.AbnormalRecoveries++
			}
		}
	}

	keys := make([]string, 0, len(byRelease))
	for key := range byRelease {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	out := &AppMetrics{}
	for _, key := range keys {
		a := byRelease[key]
		sort.Slice(a.launchReady, func(i, j int) bool { return a.launchReady[i] < a.launchReady[j] })
		sort.Slice(a.firstUsable, func(i, j int) bool { return a.firstUsable[i] < a.firstUsable[j] })
		sort.Slice(a.projectSwitch, func(i, j int) bool { return a.projectSwitch[i] < a.projectSwitch[j] })
		sort.Slice(a.paneLoad, func(i, j int) bool { return a.paneLoad[i] < a.paneLoad[j] })
		a.metrics.LaunchReadyP50MS = percentile(a.launchReady, 50)
		a.metrics.LaunchReadyP95MS = percentile(a.launchReady, 95)
		a.metrics.FirstUsableP50MS = percentile(a.firstUsable, 50)
		a.metrics.FirstUsableP95MS = percentile(a.firstUsable, 95)
		a.metrics.ProjectSwitchP50MS = percentile(a.projectSwitch, 50)
		a.metrics.ProjectSwitchP95MS = percentile(a.projectSwitch, 95)
		a.metrics.PaneLoadP50MS = percentile(a.paneLoad, 50)
		a.metrics.PaneLoadP95MS = percentile(a.paneLoad, 95)
		out.Releases = append(out.Releases, a.metrics)
	}
	return out
}
