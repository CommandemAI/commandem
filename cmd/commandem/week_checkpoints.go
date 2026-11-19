package main

// Week checkpoints are DERIVED, never stored: a committed (or carried-over)
// Mission that already has a `due` date in its project's commandem.toml shows
// up as a dated checkpoint with an honest state computed from today's date.
// There is no new data store and no new write path; set the date with the
// existing `commandem roadmap <project> --set N --due YYYY-MM-DD`. Tasks have
// no due field, so only Mission dates are read. Single-user coding work, not
// a calendar: a past date is "overdue" until the Mission is done, and the
// passage of a day never marks anything delivered.

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

const (
	checkpointUpcoming = "upcoming"
	checkpointToday    = "due_today"
	checkpointOverdue  = "overdue"
	checkpointDone     = "done"
)

type weekCheckpoint struct {
	Ref     string `json:"ref"`
	Project string `json:"project"`
	Mission int    `json:"mission"`
	Title   string `json:"title"`
	Due     string `json:"due"`   // YYYY-MM-DD, copied from the Mission
	State   string `json:"state"` // upcoming | due_today | overdue | done
	Days    int    `json:"days"`  // calendar days from today to Due (negative = past)
}

// weekCheckpointBudget bounds the manifest reads behind the due lookup so a
// slow or huge manifest cannot hold the Week call past its own deadline.
var weekCheckpointBudget = 5 * time.Second

// buildWeekCheckpoints turns dated commitments into checkpoints. Missing
// commitments are skipped; a ref repeated in items counts once (first wins,
// so pass Committed before Carryover). A Mission whose due date is not a real
// YYYY-MM-DD is never guessed at: it is returned in unreadable ("ref (due)")
// so the caller can say so. Open checkpoints sort by date, then project and
// Mission; done ones follow.
func buildWeekCheckpoints(items []weekCommitment, dueOf func(weekCommitment) string, now time.Time) (out []weekCheckpoint, unreadable []string) {
	out = []weekCheckpoint{}
	if dueOf == nil {
		return out, nil
	}
	today := civilDay(now.Year(), now.Month(), now.Day())
	seen := map[string]bool{}
	for _, item := range items {
		if item.Missing || seen[item.Ref] {
			continue
		}
		seen[item.Ref] = true
		due := dueOf(item)
		if due == "" {
			continue
		}
		parsed, err := time.Parse("2006-01-02", due)
		if err != nil || parsed.Format("2006-01-02") != due {
			unreadable = append(unreadable, fmt.Sprintf("%s (%q)", item.Ref, due))
			continue
		}
		days := int(parsed.Sub(today) / (24 * time.Hour))
		state := checkpointUpcoming
		switch {
		case item.Status == "done":
			state = checkpointDone
		case days < 0:
			state = checkpointOverdue
		case days == 0:
			state = checkpointToday
		}
		out = append(out, weekCheckpoint{Ref: item.Ref, Project: item.Project, Mission: item.Mission, Title: item.Title, Due: due, State: state, Days: days})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.State == checkpointDone) != (b.State == checkpointDone) {
			return b.State == checkpointDone
		}
		if a.Due != b.Due {
			return a.Due < b.Due
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Mission < b.Mission
	})
	return out, unreadable
}

func civilDay(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// weekMissionDueLookup reads each commitment's Mission due date from its
// project manifest. A renamed Mission (title drift) or an unresolvable ref
// returns "" so a date is never borrowed from a different Mission.
func weekMissionDueLookup() func(weekCommitment) string {
	configs, _ := registry.Load()
	dirs := make(map[string]string, len(configs))
	for _, c := range configs {
		dirs[c.Name] = c.WorkingDir
	}
	manifests := map[string]*registry.ProjectConfig{}
	return func(item weekCommitment) string {
		dir, ok := dirs[item.Project]
		if !ok {
			return ""
		}
		manifest, seen := manifests[item.Project]
		if !seen {
			loaded, err := registry.LoadManifest(dir)
			if err == nil {
				manifest = &loaded
			}
			manifests[item.Project] = manifest
		}
		if manifest == nil {
			return ""
		}
		ref, ok := roadmap.ParseRef(item.Ref)
		if !ok {
			return ""
		}
		index, ok := ref.Resolve(manifest.Missions)
		if !ok || manifest.Missions[index].Title != item.Title {
			return ""
		}
		return manifest.Missions[index].Due
	}
}

// weekCheckpointLine is the one-line text form: "Nov 3 overdue 1d  Title (Project)".
func weekCheckpointLine(c weekCheckpoint) string {
	date := c.Due
	if t, err := time.Parse("2006-01-02", c.Due); err == nil {
		date = t.Format("Jan 2")
	}
	var when string
	switch c.State {
	case checkpointOverdue:
		when = fmt.Sprintf("overdue %dd", -c.Days)
	case checkpointToday:
		when = "due today"
	case checkpointDone:
		when = "done"
	default:
		when = fmt.Sprintf("in %dd", c.Days)
	}
	return fmt.Sprintf("%s %s  %s (%s)", date, when, c.Title, c.Project)
}

// gatherWeekCheckpoints fills snapshot.Checkpoints after the sections join. The
// due lookup reads manifests, so it runs under weekCheckpointBudget and a
// timeout reports "section unavailable" instead of an empty list. An upstream
// committed/carryover failure is reported the same way (empty is not "none
// due"), and unreadable due dates are counted in source_errors, never dropped
// silently.
func gatherWeekCheckpoints(snapshot *weekSnapshot, dueOf func(weekCommitment) string, now time.Time) {
	started := time.Now()
	dated := append(append([]weekCommitment{}, snapshot.Committed...), snapshot.Carryover...)
	type result struct {
		items []weekCheckpoint
		bad   []string
	}
	done := make(chan result, 1)
	go func() {
		items, bad := buildWeekCheckpoints(dated, dueOf, now)
		done <- result{items, bad}
	}()
	timer := time.NewTimer(weekCheckpointBudget)
	defer timer.Stop()
	var notes []string
	select {
	case r := <-done:
		snapshot.Checkpoints = r.items
		if len(r.bad) > 0 {
			notes = append(notes, fmt.Sprintf("%d Mission(s) have an unreadable due date and are not shown: %s", len(r.bad), strings.Join(r.bad, ", ")))
		}
	case <-timer.C:
		notes = append(notes, fmt.Sprintf("timed out after %s; %s, not fresh data", weekCheckpointBudget.Round(time.Millisecond), weekUnavailableMarker))
	}
	var down []string
	for _, source := range []string{"committed", "carryover"} {
		if _, failed := snapshot.SourceErrors[source]; failed {
			down = append(down, source)
		}
	}
	if len(down) > 0 {
		notes = append(notes, fmt.Sprintf("%s did not load; checkpoints %s", strings.Join(down, " and "), weekUnavailableMarker))
	}
	if len(notes) > 0 {
		snapshot.SourceErrors["checkpoints"] = strings.Join(notes, "; ")
	}
	snapshot.SourceMS["checkpoints"] = time.Since(started).Milliseconds()
}
