// Package planningoutcomes projects read-only Plan and Week outcomes from
// already-durable roadmap snapshots. It writes no analytics or mutation event.
package planningoutcomes

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
)

const SchemaVersion = 1

type Mission struct {
	ID       string `toml:"id"`
	Status   string `toml:"status"`
	Priority *int   `toml:"priority"`
}

type Snapshot struct {
	Revision   string
	Observed   time.Time
	Missions   map[string]Mission
	MissingIDs int
}

type Commitment struct {
	Ref        string
	RolledFrom string
}

type Availability struct {
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

type MissionOutcome struct {
	MissionID         string     `json:"mission_id"`
	Committed         bool       `json:"committed"`
	Carryover         bool       `json:"carryover"`
	StartedAt         *time.Time `json:"started_at,omitempty"`
	DoneAt            *time.Time `json:"done_at,omitempty"`
	Reprioritizations int        `json:"reprioritizations"`
}

type Counts struct {
	CommittedCurrent int `json:"committed_current"`
	Started          int `json:"started"`
	Done             int `json:"done"`
	Carryover        int `json:"carryover"`
	Reprioritized    int `json:"reprioritized"`
}

type Report struct {
	SchemaVersion int                     `json:"schema_version"`
	Project       string                  `json:"project"`
	Week          string                  `json:"week"`
	PeriodStart   time.Time               `json:"period_start"`
	PeriodEnd     time.Time               `json:"period_end"`
	Source        string                  `json:"source"`
	Snapshots     int                     `json:"snapshots"`
	Counts        Counts                  `json:"counts"`
	Missions      []MissionOutcome        `json:"missions"`
	Availability  map[string]Availability `json:"availability"`
}

func WeekBounds(week string) (time.Time, time.Time, error) {
	return WeekBoundsIn(week, time.UTC)
}

// WeekBoundsIn resolves an ISO week in the operator's calendar location. The
// caller chooses the location explicitly so tests and reports do not silently
// inherit a process-wide timezone.
func WeekBoundsIn(week string, location *time.Location) (time.Time, time.Time, error) {
	if len(week) != 8 || week[4] != '-' || week[5] != 'W' {
		return time.Time{}, time.Time{}, errors.New("week must use YYYY-Www")
	}
	if location == nil {
		return time.Time{}, time.Time{}, errors.New("week location is required")
	}
	year, err1 := strconv.Atoi(week[:4])
	number, err2 := strconv.Atoi(week[6:])
	if err1 != nil || err2 != nil || number < 1 || number > 53 {
		return time.Time{}, time.Time{}, errors.New("week must use YYYY-Www")
	}
	// ISO week 1 contains January 4. Move to its Monday, then add weeks.
	jan4 := time.Date(year, 1, 4, 0, 0, 0, 0, location)
	weekday := (int(jan4.Weekday()) + 6) % 7
	start := jan4.AddDate(0, 0, -weekday+7*(number-1))
	y, w := start.ISOWeek()
	if y != year || w != number {
		return time.Time{}, time.Time{}, errors.New("week does not exist in the ISO year")
	}
	return start, start.AddDate(0, 0, 7), nil
}

// Project is pure: it consumes ordered snapshots plus the durable Week state.
func Project(project, week string, start, end time.Time, snapshots []Snapshot, commitments []Commitment) Report {
	report := Report{SchemaVersion: SchemaVersion, Project: project, Week: week, PeriodStart: start.UTC(), PeriodEnd: end.UTC(), Source: "git:commandem.toml + local Week state", Snapshots: len(snapshots), Availability: map[string]Availability{}, Missions: []MissionOutcome{}}
	byID := map[string]*MissionOutcome{}
	ensure := func(id string) *MissionOutcome {
		if byID[id] == nil {
			byID[id] = &MissionOutcome{MissionID: id}
		}
		return byID[id]
	}
	for _, commitment := range commitments {
		id := missionIDFromRef(commitment.Ref)
		if id == "" {
			continue
		}
		item := ensure(id)
		item.Committed = true
		report.Counts.CommittedCurrent++
		if commitment.RolledFrom != "" {
			item.Carryover = true
			report.Counts.Carryover++
		}
	}
	missingIDs := 0
	for _, snapshot := range snapshots {
		missingIDs += snapshot.MissingIDs
	}
	for i := 1; i < len(snapshots); i++ {
		previous, current := snapshots[i-1], snapshots[i]
		for id, mission := range current.Missions {
			prior, existed := previous.Missions[id]
			if !existed {
				continue
			}
			if prior.Status != "now" && mission.Status == "now" {
				item := ensure(id)
				if item.StartedAt == nil {
					observed := current.Observed.UTC()
					item.StartedAt = &observed
					report.Counts.Started++
				}
			}
			if prior.Status != "done" && mission.Status == "done" {
				item := ensure(id)
				if item.DoneAt == nil {
					observed := current.Observed.UTC()
					item.DoneAt = &observed
					report.Counts.Done++
				}
			}
			if !equalPriority(prior.Priority, mission.Priority) {
				item := ensure(id)
				item.Reprioritizations++
			}
		}
	}
	for _, item := range byID {
		if item.Reprioritizations > 0 {
			report.Counts.Reprioritized++
		}
		report.Missions = append(report.Missions, *item)
	}
	sort.Slice(report.Missions, func(i, j int) bool { return report.Missions[i].MissionID < report.Missions[j].MissionID })
	report.Availability["committed"] = Availability{Status: "partial", Reason: "Week state preserves current commitments and explicit rollover, but removed commitments are overwritten rather than journaled"}
	report.Availability["carryover"] = Availability{Status: "available", Reason: "derived from explicit rolled_from in the durable Week state"}
	report.Availability["started"] = historyAvailability(snapshots, missingIDs, "derived from committed transition into now")
	report.Availability["done"] = historyAvailability(snapshots, missingIDs, "derived from committed transition into done")
	report.Availability["reprioritization"] = historyAvailability(snapshots, missingIDs, "derived from committed priority-field changes")
	report.Availability["blocked"] = Availability{Status: "unavailable", Reason: "roadmap history has dependencies and ask states but no durable blocked transition or duration"}
	report.Availability["elapsed"] = Availability{Status: "unavailable", Reason: "roadmap history has no durable work-start/work-stop elapsed clock"}
	return report
}

func historyAvailability(snapshots []Snapshot, missing int, reason string) Availability {
	if len(snapshots) < 2 {
		return Availability{Status: "unavailable", Reason: "no baseline plus in-period committed roadmap snapshot is available"}
	}
	if missing > 0 {
		return Availability{Status: "partial", Reason: reason + "; historical Missions without durable ids were excluded"}
	}
	return Availability{Status: "available", Reason: reason}
}

func equalPriority(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func missionIDFromRef(ref string) string {
	if at := strings.LastIndex(ref, "@"); at >= 0 && strings.HasPrefix(ref[at+1:], "m-") {
		return ref[at+1:]
	}
	return ""
}

type manifest struct {
	Missions []Mission `toml:"mission"`
}

func ParseSnapshot(revision string, observed time.Time, data []byte) (Snapshot, error) {
	var decoded manifest
	if _, err := toml.NewDecoder(bytes.NewReader(data)).Decode(&decoded); err != nil {
		return Snapshot{}, errors.New("cannot decode historical roadmap snapshot")
	}
	snapshot := Snapshot{Revision: revision, Observed: observed.UTC(), Missions: map[string]Mission{}}
	for _, mission := range decoded.Missions {
		id := strings.TrimSpace(mission.ID)
		if id == "" {
			snapshot.MissingIDs++
			continue
		}
		if _, exists := snapshot.Missions[id]; exists {
			return Snapshot{}, fmt.Errorf("historical snapshot contains duplicate Mission id %q", id)
		}
		snapshot.Missions[id] = mission
	}
	return snapshot, nil
}

// LoadGitHistory reads only committed commandem.toml bytes. It includes the
// last pre-period baseline when one exists, then each in-period version.
func LoadGitHistory(repo string, start, end time.Time) ([]Snapshot, error) {
	if !start.Before(end) {
		return nil, errors.New("roadmap history period must have a positive duration")
	}
	type revision struct {
		hash     string
		observed time.Time
	}
	revisions := []revision{}
	baseline, err := git(repo, "rev-list", "-1", "--before="+start.Format(time.RFC3339), "HEAD", "--", "commandem.toml")
	if err != nil {
		return nil, err
	}
	if hash := strings.TrimSpace(baseline); hash != "" {
		observedText, err := git(repo, "show", "-s", "--format=%cI", hash)
		if err != nil {
			return nil, err
		}
		observed, err := time.Parse(time.RFC3339, strings.TrimSpace(observedText))
		if err != nil {
			return nil, errors.New("cannot parse baseline commit time")
		}
		revisions = append(revisions, revision{hash, observed})
	}
	logText, err := git(repo, "log", "--reverse", "--format=%H%x09%cI", "--since="+start.Format(time.RFC3339), "--until="+end.Format(time.RFC3339), "--", "commandem.toml")
	if err != nil {
		return nil, err
	}
	for _, line := range strings.Split(strings.TrimSpace(logText), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			return nil, errors.New("cannot parse roadmap git history")
		}
		observed, err := time.Parse(time.RFC3339, parts[1])
		if err != nil {
			return nil, errors.New("cannot parse roadmap commit time")
		}
		// Git's date arguments are useful query bounds, but enforce the
		// half-open reporting interval here as the authoritative contract.
		if observed.Before(start) || !observed.Before(end) {
			continue
		}
		revisions = append(revisions, revision{parts[0], observed})
	}
	snapshots := make([]Snapshot, 0, len(revisions))
	for _, revision := range revisions {
		data, err := gitBytes(repo, "show", revision.hash+":commandem.toml")
		if err != nil {
			return nil, err
		}
		snapshot, err := ParseSnapshot(revision.hash, revision.observed, data)
		if err != nil {
			return nil, err
		}
		snapshots = append(snapshots, snapshot)
	}
	return snapshots, nil
}

func git(repo string, args ...string) (string, error) {
	b, err := gitBytes(repo, args...)
	return string(b), err
}

func gitBytes(repo string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	b, err := cmd.Output()
	if err != nil {
		return nil, errors.New("cannot read committed roadmap history")
	}
	return b, nil
}
