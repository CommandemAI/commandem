package rules

import (
	"crypto/sha256"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// TriggerIdleLaneReadyWork fires when a live lane sat idle past the threshold
// while its project has ready work. It is not tied to a squadron: an idle lane
// with a drained board is the owner's recurring complaint (Mission m-a7a462a7,
// 2026-12-03), so the Lookout must say it without being reminded.
const TriggerIdleLaneReadyWork = "idle_lane_ready_work"

// AdmIdleLaneMinutes is the default idle threshold.
const AdmIdleLaneMinutes = 10

// ResolveIdleLaneMinutes picks the idle threshold in minutes. A valid positive
// whole-number env value (COMMANDEM_IDLE_LANE_MINUTES) wins, then a positive
// preference (idle_lane_minutes), then AdmIdleLaneMinutes. An unusable env value
// falls through to the preference rather than silently changing the threshold.
func ResolveIdleLaneMinutes(env string, pref int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(env)); err == nil && n > 0 {
		return n
	}
	if pref > 0 {
		return pref
	}
	return AdmIdleLaneMinutes
}

// idleLaneExcluded are lane names that never count: the Admiral's own chat
// and the live-test-only Antigravity lane.
var idleLaneExcluded = map[string]bool{"admiral": true, "antigravity-1": true}

// AdmIdleLane is one live chat lane in state idle.
type AdmIdleLane struct {
	Key     string // stable lane identity (address or session id)
	Name    string // current lane name, "" when unnamed
	Project string // base project the lane works in
	Agent   string
	// IdleSince is the last turn end; zero means unknown, which never fires.
	IdleSince time.Time
}

// AdmReadyWork is a project's open work: pending tasks on now or next
// Missions, owner steps excluded. Top is the first by Mission status
// (now before next) then roadmap order.
type AdmReadyWork struct {
	Project   string
	Count     int
	Mission   string // title of the Mission holding Top
	Top       string // title of the top ready task
	TopTaskID string // durable ID of Top, when present and unambiguous
}

// IdleLaneTriggers returns at most one escalation naming every idle lane whose
// project has ready work, plus the top ready task per project. Its ID is a hash
// of the idle lane set, so the watch's open-set debounces it: the same set
// wakes once, a changed set is a new wake.
func IdleLaneTriggers(now time.Time, minutes int, lanes []AdmIdleLane, work []AdmReadyWork) []AdmiralEscalation {
	if minutes <= 0 {
		minutes = AdmIdleLaneMinutes
	}
	threshold := time.Duration(minutes) * time.Minute
	ready := map[string]AdmReadyWork{}
	for _, w := range work {
		if w.Count > 0 && w.Top != "" {
			ready[w.Project] = w
		}
	}
	var hit []AdmIdleLane
	for _, l := range lanes {
		if idleLaneExcluded[strings.ToLower(l.Name)] || l.IdleSince.IsZero() || l.Key == "" {
			continue
		}
		if age := now.Sub(l.IdleSince); age <= threshold {
			continue
		}
		if _, ok := ready[l.Project]; ok {
			hit = append(hit, l)
		}
	}
	if len(hit) == 0 {
		return nil
	}
	sort.Slice(hit, func(i, j int) bool { return hit[i].Key < hit[j].Key })
	h := sha256.New()
	var since time.Time
	byProject := map[string][]string{}
	for _, l := range hit {
		fmt.Fprintln(h, l.Key)
		if since.IsZero() || l.IdleSince.Before(since) {
			since = l.IdleSince
		}
		label := l.Name
		if label == "" {
			label = l.Agent + " in " + l.Project
		}
		byProject[l.Project] = append(byProject[l.Project], fmt.Sprintf("%s (idle %s)", label, dur(now.Sub(l.IdleSince))))
	}
	projects := make([]string, 0, len(byProject))
	for p := range byProject {
		projects = append(projects, p)
	}
	sort.Strings(projects)
	var parts []string
	for _, p := range projects {
		w := ready[p]
		top := fmt.Sprintf("%q", w.Top)
		if w.TopTaskID != "" {
			top += " (" + w.TopTaskID + ")"
		}
		parts = append(parts, fmt.Sprintf("%s: %s; ready %d, top %s (Mission %q)", p, strings.Join(byProject[p], ", "), w.Count, top, w.Mission))
	}
	ref := fmt.Sprintf("idle:%x", h.Sum(nil)[:6])
	return []AdmiralEscalation{{
		ID: TriggerIdleLaneReadyWork + ":" + ref, Trigger: TriggerIdleLaneReadyWork, Level: 0,
		Subject:  fmt.Sprintf("%d idle lane(s) with ready work", len(hit)),
		Evidence: "Idle past " + dur(threshold) + " while ready tasks wait. Hand each lane its next task. " + strings.Join(parts, " | "),
		Since:    since.UTC(), SourceRef: ref,
	}}
}

// ReadyWorkFor reads one project's roadmap: pending tasks on now or next
// Missions once their planned start day has arrived. Done, ask (owner step),
// and skipped tasks never count. Top is the first pending task on a now
// Mission, else on a next one, in roadmap order.
func ReadyWorkFor(project string, missions []registry.Mission, now time.Time) AdmReadyWork {
	w := AdmReadyWork{Project: project}
	today := now.Format(time.DateOnly)
	rank := 3
	for _, status := range []string{"now", "next"} {
		r := 1
		if status == "next" {
			r = 2
		}
		for _, m := range missions {
			if m.Status != status {
				continue
			}
			// The roadmap stores calendar dates without a time zone. Compare
			// them with the watch's local day, including the start day itself.
			if _, err := time.Parse(time.DateOnly, m.PlannedStart); err == nil && m.PlannedStart > today {
				continue
			}
			for _, t := range m.Tasks {
				if t.TaskState() != registry.TaskStatePending || strings.TrimSpace(t.Title) == "" {
					continue
				}
				w.Count++
				if r < rank {
					rank, w.Mission, w.Top, w.TopTaskID = r, m.Title, t.Title, t.Id
				}
			}
		}
	}
	if w.TopTaskID != "" && registry.ValidateTaskIDs(missions) != nil {
		w.TopTaskID = ""
	}
	return w
}
