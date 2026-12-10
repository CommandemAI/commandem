package rules

import (
	"crypto/sha256"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
)

// TriggerIdleLaneReadyWork fires when a live lane sat idle past the threshold
// while its project has ready work. It is not tied to a squadron: an idle lane
// with a drained board is the owner's recurring complaint (Mission m-a7a462a7,
// 2026-12-03), so the Lookout must say it without being reminded.
const TriggerIdleLaneReadyWork = "idle_lane_ready_work"

// AdmIdleLaneMinutes is the default idle threshold.
const AdmIdleLaneMinutes = 10

// ResolveIdleLaneMinutes picks the idle threshold in minutes. An in-range
// environment override wins, followed by an in-range preference and the default.
func ResolveIdleLaneMinutes(env string, pref int) int {
	if n, err := strconv.Atoi(strings.TrimSpace(env)); err == nil && n > 0 && n <= support.IdleLaneMinutesLimit {
		return n
	}
	if pref > 0 && pref <= support.IdleLaneMinutesLimit {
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
	// ParkedUntil, ParkCondition and ParkReason are additive. A future
	// ParkedUntil or a non-empty ParkCondition means the lane is parked.
	// An expired time with an empty condition is not parked. Zero values
	// leave older callers unchanged.
	ParkedUntil   time.Time
	ParkCondition string
	ParkReason    string
}

// Parked reports whether the lane is still parked at now. A condition stays
// parked until a coordinator clears it, because the watch does not judge the
// condition. A time parks only while now is still before it.
func (l AdmIdleLane) Parked(now time.Time) bool {
	if strings.TrimSpace(l.ParkCondition) != "" {
		return true
	}
	return !l.ParkedUntil.IsZero() && now.Before(l.ParkedUntil)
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

// readyByProject indexes the projects that have a countable top ready task.
func readyByProject(work []AdmReadyWork) map[string]AdmReadyWork {
	ready := map[string]AdmReadyWork{}
	for _, w := range work {
		if w.Count > 0 && w.Top != "" {
			ready[w.Project] = w
		}
	}
	return ready
}

// IdleLanesWithReadyWork returns the lanes idle for more than the threshold
// whose project has ready work, skipping excluded names and parked lanes. Both
// the idle-lane trigger and the Lookout's auto-nudge select lanes through it.
func IdleLanesWithReadyWork(now time.Time, minutes int, lanes []AdmIdleLane, work []AdmReadyWork) []AdmIdleLane {
	if minutes <= 0 {
		minutes = AdmIdleLaneMinutes
	}
	threshold := time.Duration(minutes) * time.Minute
	ready := readyByProject(work)
	var hit []AdmIdleLane
	for _, l := range lanes {
		if idleLaneExcluded[strings.ToLower(l.Name)] || l.IdleSince.IsZero() || l.Key == "" || l.Parked(now) {
			continue
		}
		if age := now.Sub(l.IdleSince); age <= threshold {
			continue
		}
		if _, ok := ready[l.Project]; ok {
			hit = append(hit, l)
		}
	}
	return hit
}

// IdleLaneTriggers returns one escalation per idle lane whose project has
// ready work, each naming the top ready task of its project. Each ID is a
// hash of that lane's key alone, so the watch's open set debounces per lane:
// a lane that stays idle wakes once however the other lanes come and go, and
// a lane that newly idles is a new wake. (One escalation for the whole set,
// keyed on the set, re-woke a single continuously idle lane every time a
// sibling crossed the threshold: 5 wakes in 50 minutes, 2026-12-07.)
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
		if idleLaneExcluded[strings.ToLower(l.Name)] || l.IdleSince.IsZero() || l.Key == "" || l.Parked(now) {
			continue
		}
		if age := now.Sub(l.IdleSince); age <= threshold {
			continue
		}
		if _, ok := ready[l.Project]; ok {
			hit = append(hit, l)
		}
	}
	sort.Slice(hit, func(i, j int) bool { return hit[i].Key < hit[j].Key })
	var out []AdmiralEscalation
	for _, l := range hit {
		w := ready[l.Project]
		top := fmt.Sprintf("%q", w.Top)
		if w.TopTaskID != "" {
			top += " (" + w.TopTaskID + ")"
		}
		label := l.Name
		if label == "" {
			label = l.Agent + " in " + l.Project
		}
		h := sha256.New()
		fmt.Fprintln(h, l.Key)
		ref := fmt.Sprintf("idle:%x", h.Sum(nil)[:6])
		out = append(out, AdmiralEscalation{
			ID: TriggerIdleLaneReadyWork + ":" + ref, Trigger: TriggerIdleLaneReadyWork, Level: 0,
			Subject: "1 idle lane(s) with ready work",
			Evidence: "Idle past " + dur(threshold) + " while ready tasks wait. Lanes with a matched running or queued slot job are excluded. Hand the lane its next task. " +
				fmt.Sprintf("%s: %s (idle %s); ready %d, top %s (Mission %q)", l.Project, label, dur(now.Sub(l.IdleSince)), w.Count, top, w.Mission),
			Since: l.IdleSince.UTC(), SourceRef: ref,
		})
	}
	return out
}

// Some roadmap titles spell out a release or owner prerequisite. Match
// complete gate clauses so ordinary mentions of approval or owners stay ready.
// A "(trigger: ...)" clause names an event the task waits on; an idle wake
// ranked "AFTER THE BETA SHIPS (trigger: ...)" as ready because "(" did not
// end a gate clause (2026-12-09). A clause-leading "before going public"
// waits on the owner's go-public approval (Lookout wake #446).
const idleGateEnd = `[ \t]*(?:$|[,;:().!?—–])`

var idleTaskDeferral = regexp.MustCompile(
	`(?i)\b(?:(?:after|when)[ \t]+[^,;:().!?—–\r\n]{1,80}?[ \t]+ships|when[ \t]+approved|after[ \t]+(?:authorization|(?:co-author[ \t]+)?sign-off))` + idleGateEnd +
		`|\([ \t]*trigger[ \t]*:` +
		`|(?:^|[.!?;:(—–])[ \t]*before[ \t]+going[ \t]+public` + idleGateEnd +
		`|(?:^|[.!?;:(—–])[ \t]*needs[ \t]+owner(?:[ \t]+(?:approval|decision|sign[ -]?off))?` + idleGateEnd,
)

const idleGateMonth = `(?:Jan(?:uary)?|Feb(?:ruary)?|Mar(?:ch)?|Apr(?:il)?|May|Jun(?:e)?|Jul(?:y)?|Aug(?:ust)?|Sep(?:tember)?|Oct(?:ober)?|Nov(?:ember)?|Dec(?:ember)?)`

var idleTitleDateGate = regexp.MustCompile(`(?i)\buntil[ \t]+(\d{4}-\d{2}-\d{2}|` +
	idleGateMonth + `\.?[ \t]+\d{1,2}(?:,?[ \t]+\d{4})?)` + idleGateEnd)

var idleTitleDurationDateGate = regexp.MustCompile(
	`(?i)\bafter[ \t]+[0-9]+[ \t]+days?[ \t]+\((\d{4}-\d{2}-\d{2})\)` + idleGateEnd)

func idleTitleDatePending(title string, now time.Time) bool {
	if now.IsZero() {
		return false
	}
	today := now.Format(time.DateOnly)
	matches := idleTitleDateGate.FindAllStringSubmatch(title, -1)
	matches = append(matches, idleTitleDurationDateGate.FindAllStringSubmatch(title, -1)...)
	for _, match := range matches {
		date := strings.Fields(strings.NewReplacer(".", "", ",", "").Replace(match[1]))
		// A date without a year is in the watch's current local year.
		if len(date) == 2 {
			date = append(date, strconv.Itoa(now.Year()))
		}
		calendarDate := strings.Join(date, " ")
		for _, layout := range []string{time.DateOnly, "Jan 2 2006", "January 2 2006"} {
			if start, err := time.Parse(layout, calendarDate); err == nil {
				if start.Format(time.DateOnly) > today {
					return true
				}
				break
			}
		}
	}
	return false
}

// ReadyWorkFor reads one project's roadmap: pending tasks on now or next
// Missions whose prerequisites are complete and planned start day has arrived.
// A zero clock leaves dates ungated. Done, ask (owner step), skipped,
// watching, blocked, and explicitly deferred tasks never count. Owner-step
// metadata and Owner-prefixed titles also exclude pending records. Watching and
// blocked stay outside TaskState: that helper collapses every other State to
// pending, which made an idle wake name a watching task. Top is the first pending task on a
// now Mission, else on a next one, in roadmap order.
func ReadyWorkFor(project string, projects map[string][]registry.Mission, now time.Time) AdmReadyWork {
	return ReadyWorkExcluding(project, projects, now, nil)
}

// ReadyWorkExcluding is ReadyWorkFor without the tasks in claimed (durable
// task IDs a lane already holds on a squadron board). A claimed task is not
// free work for an idle lane, so it is neither counted nor named as Top: an
// idle wake told the Admiral to hand a lane a task another lane owned.
func ReadyWorkExcluding(project string, projects map[string][]registry.Mission, now time.Time, claimed map[string]bool) AdmReadyWork {
	w := AdmReadyWork{Project: project}
	missions := projects[project]
	today := ""
	if !now.IsZero() {
		today = now.Format(time.DateOnly)
	}
	rank := 3
	for _, status := range []string{"now", "next"} {
		r := 1
		if status == "next" {
			r = 2
		}
		for _, m := range missions {
			if m.Status != status || !missionDependenciesDone(m.DependsOn, projects) {
				continue
			}
			// The roadmap stores calendar dates without a time zone. Compare
			// them with the watch's local day, including the start day itself.
			if today != "" && m.PlannedStart > today {
				if _, err := time.Parse(time.DateOnly, m.PlannedStart); err == nil {
					continue
				}
			}
			for _, t := range m.Tasks {
				title := strings.TrimSpace(t.Title)
				if t.TaskState() != registry.TaskStatePending || idleTaskHeld(t) || title == "" ||
					strings.TrimSpace(t.StepKind) != "" || strings.HasPrefix(strings.ToLower(title), "owner") ||
					idleTaskDeferral.MatchString(title) || idleTitleDatePending(title, now) {
					continue
				}
				if t.Id != "" && claimed[t.Id] {
					continue // another lane holds it; not free work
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

// idleTaskHeld is a roadmap state TaskState still reports as pending.
// Watching and blocked tasks are not ready work.
func idleTaskHeld(t registry.MissionTask) bool {
	switch strings.ToLower(strings.TrimSpace(t.State)) {
	case "watching", "blocked":
		return true
	default:
		return false
	}
}

func missionDependenciesDone(dependencies []string, projects map[string][]registry.Mission) bool {
	for _, raw := range dependencies {
		ref, ok := roadmap.ParseRef(strings.TrimSpace(raw))
		if !ok {
			return false
		}
		missions := projects[ref.Project]
		index, found := ref.Resolve(missions)
		if !found || missions[index].Status != "done" {
			return false
		}
		if id := missions[index].Id; id != "" {
			for i, mission := range missions {
				if i != index && mission.Id == id {
					return false
				}
			}
		}
	}
	return true
}
