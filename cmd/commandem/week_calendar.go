package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

type weekCalendarWindow struct {
	start time.Time
	end   time.Time
}

func weekMonday(day time.Time) time.Time {
	midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	return midnight.AddDate(0, 0, -(int(day.Weekday())+6)%7)
}

func selectWeekWindow(now time.Time, selection string) (weekCalendarWindow, error) {
	monday := weekMonday(now)
	switch {
	case selection == "":
	case strings.HasPrefix(selection, "+") || strings.HasPrefix(selection, "-"):
		offset, err := strconv.Atoi(selection)
		if err != nil || offset < -5200 || offset > 5200 {
			return weekCalendarWindow{}, fmt.Errorf("invalid week offset %q", selection)
		}
		monday = monday.AddDate(0, 0, offset*7)
	default:
		yearText, weekText, ok := strings.Cut(selection, "-W")
		year, yearErr := strconv.Atoi(yearText)
		week, weekErr := strconv.Atoi(weekText)
		if !ok || len(yearText) != 4 || len(weekText) != 2 || yearErr != nil || weekErr != nil || year < 1 || week < 1 || week > 53 {
			return weekCalendarWindow{}, fmt.Errorf("invalid ISO week %q", selection)
		}
		janFourth := time.Date(year, time.January, 4, 0, 0, 0, 0, now.Location())
		monday = weekMonday(janFourth).AddDate(0, 0, (week-1)*7)
		if isoWeekID(monday) != selection {
			return weekCalendarWindow{}, fmt.Errorf("invalid ISO week %q", selection)
		}
	}
	return weekCalendarWindow{monday, monday.AddDate(0, 0, 7)}, nil
}

func (window weekCalendarWindow) kind(now time.Time) string {
	if now.Before(window.start) {
		return "future"
	}
	if !now.Before(window.end) {
		return "past"
	}
	return "current"
}

type weekCalendarItem struct {
	Project   string `json:"project"`
	Kind      string `json:"kind"`
	ID        string `json:"id,omitempty"`
	MissionID string `json:"mission_id,omitempty"`
	Title     string `json:"title"`
	Due       string `json:"due"`
}

func loadWeekCalendarItems(window weekCalendarWindow, includeUndated bool) ([]weekCalendarItem, error) {
	items := []weekCalendarItem{}
	configs, err := registry.Load()
	if err != nil {
		return items, err
	}
	configs, _ = roadmap.SelectProjects(configs, roadmap.Options{})
	start, end := window.start.Format(time.DateOnly), window.end.Format(time.DateOnly)
	var sourceErrors []error
	for _, config := range configs {
		manifest, err := registry.LoadManifest(config.WorkingDir)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			sourceErrors = append(sourceErrors, fmt.Errorf("%s: %w", config.Name, err))
			continue
		}
		if manifest.RoadmapErr != nil {
			sourceErrors = append(sourceErrors, fmt.Errorf("%s: %w", config.Name, manifest.RoadmapErr))
		}
		add := func(item weekCalendarItem) {
			item.Project = config.Name
			if item.Due == "" {
				if includeUndated && item.Kind == "owner_step" {
					items = append(items, item)
				}
				return
			}
			day, err := time.Parse(time.DateOnly, item.Due)
			if err != nil || day.Format(time.DateOnly) != item.Due {
				sourceErrors = append(sourceErrors, fmt.Errorf("%s: invalid due date for %s %q", config.Name, item.Kind, item.ID))
				return
			}
			if item.Due >= start && item.Due < end {
				items = append(items, item)
			}
		}
		for _, campaign := range manifest.Campaigns {
			add(weekCalendarItem{Kind: "campaign", ID: campaign.Id, Title: campaign.Title, Due: campaign.Due})
		}
		for _, mission := range manifest.Missions {
			add(weekCalendarItem{Kind: "mission", ID: mission.Id, Title: mission.Title, Due: mission.Due})
			for _, task := range mission.Tasks {
				if task.TaskState() == "ask" {
					add(weekCalendarItem{Kind: "owner_step", ID: task.Id, MissionID: mission.Id, Title: task.Title, Due: task.Due})
				}
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Due != b.Due {
			return a.Due < b.Due
		}
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Title < b.Title
	})
	return items, errors.Join(sourceErrors...)
}

type weekCalendarMonth struct {
	Month         string                 `json:"month"`
	ViewKind      string                 `json:"view_kind"`
	WindowStart   string                 `json:"window_start"`
	WindowEnd     string                 `json:"window_end"`
	CalendarItems []weekCalendarItem     `json:"calendar_items"`
	Weeks         []weekCalendarMonthRow `json:"weeks"`
	SourceErrors  map[string]string      `json:"source_errors,omitempty"`
}

type weekCalendarMonthRow struct {
	Week string   `json:"week"`
	Days []string `json:"days"`
}

func readWeekCalendarMonth(now time.Time, selection string) (weekCalendarMonth, error) {
	start, err := time.ParseInLocation("2006-01", selection, now.Location())
	if err != nil || start.Format("2006-01") != selection {
		return weekCalendarMonth{}, fmt.Errorf("invalid calendar month %q", selection)
	}
	end := start.AddDate(0, 1, 0)
	items, sourceErr := loadWeekCalendarItems(weekCalendarWindow{start, end}, false)
	month := weekCalendarMonth{Month: selection, ViewKind: "month", WindowStart: start.Format(time.DateOnly), WindowEnd: end.Format(time.DateOnly), CalendarItems: items}
	for day := start; day.Before(end); day = day.AddDate(0, 0, 1) {
		week := isoWeekID(day)
		if len(month.Weeks) == 0 || month.Weeks[len(month.Weeks)-1].Week != week {
			month.Weeks = append(month.Weeks, weekCalendarMonthRow{Week: week})
		}
		row := &month.Weeks[len(month.Weeks)-1]
		row.Days = append(row.Days, day.Format(time.DateOnly))
	}
	if sourceErr != nil {
		month.SourceErrors = map[string]string{"calendar": sourceErr.Error()}
	}
	return month, nil
}

func calendarWeekCollectors(window weekCalendarWindow, kind string) weekCollectors {
	collectors := defaultWeekCollectors(window.start)
	if kind != "current" {
		// Current PR, reminder, inbox and usage readings cannot establish
		// what the owner saw in a past review or predict a future one.
		collectors.inbox, collectors.prReviews = nil, nil
		collectors.reminders, collectors.usage = nil, nil
		collectors.experiments, collectors.theaterProgress = nil, nil
	}
	collectors.receiptsChecked = func() ([]weekReceipt, error) {
		if kind == "future" {
			return []weekReceipt{}, nil
		}
		receipts, receiptErr := agents.RecentReceiptsStrict(0)
		anchors, anchorErr := sessiongraph.LoadAnchors()
		joined := joinWeekReceiptRefs(receipts, anchors, window.start)
		result := joined[:0]
		for _, receipt := range joined {
			if receipt.FinishedAt.Before(window.end) {
				result = append(result, receipt)
			}
		}
		return result, errors.Join(receiptErr, anchorErr)
	}
	// The rolling digest has no upper bound. An explicit week instead uses
	// the bounded Git count, avoiding post-window commits and cache writes.
	collectors.digest = func() json.RawMessage {
		return calendarWeekDigest(window, kind)
	}
	return collectors
}

func calendarWeekDigest(window weekCalendarWindow, kind string) json.RawMessage {
	rep := digestReport{Period: "week", Since: window.start, Until: window.end, Projects: []digestProject{}}
	if kind != "future" {
		configs, err := registry.Load()
		if err != nil {
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), weekDigestBudget)
		defer cancel()
		configs, rep.HiddenWorkbenches = roadmap.SelectProjects(configs, roadmap.Options{})
		for _, config := range configs {
			// Git's date filter is second-granular. Enforce the exclusive end
			// explicitly so a commit exactly at next Monday is excluded.
			cmd := exec.CommandContext(ctx, "git", "-C", config.WorkingDir, "log",
				"--since-as-filter="+window.start.Format(time.RFC3339),
				"--until="+window.end.Format(time.RFC3339), "--format=%ct")
			output, err := cmd.Output()
			if err != nil {
				rep.PartialProjects = append(rep.PartialProjects, config.Name)
				continue
			}
			row := digestProject{Name: config.Name}
			for _, stamp := range strings.Fields(string(output)) {
				unix, err := strconv.ParseInt(stamp, 10, 64)
				if err == nil && unix >= window.start.Unix() && unix < window.end.Unix() {
					row.Commits++
				}
			}
			accumulateDigestTotals(&rep, row)
			if row.Commits > 0 {
				rep.Projects = append(rep.Projects, row)
			}
		}
	}
	body, _ := json.Marshal(rep)
	return body
}

func readSelectedWeek(ctx context.Context, now time.Time, window weekCalendarWindow) (weekSnapshot, error) {
	kind := window.kind(now)
	if kind == "past" {
		state, err := loadWeekState(isoWeekID(window.start))
		if err != nil {
			return weekSnapshot{}, err
		}
		if state.Review != nil {
			snapshot := *state.Review
			snapshot.WindowStart, snapshot.WindowEnd = window.start.Format(time.DateOnly), window.end.Format(time.DateOnly)
			snapshot.ViewKind, snapshot.Source = kind, "archived"
			return snapshot, nil
		}
	}
	snapshot := gatherWeek(ctx, now, calendarWeekCollectors(window, kind))
	snapshot.Week = isoWeekID(window.start)
	snapshot.WindowStart, snapshot.WindowEnd = window.start.Format(time.DateOnly), window.end.Format(time.DateOnly)
	snapshot.ViewKind, snapshot.Source = kind, "live"
	if kind == "past" {
		snapshot.Source = "reconstructed"
		snapshot.SourceNote = "Reconstructed from Git and receipts. Roadmap status is current."
	}
	items, itemsErr := loadWeekCalendarItems(window, kind != "past")
	snapshot.CalendarItems = items
	if itemsErr != nil {
		snapshot.SourceErrors["calendar"] = itemsErr.Error()
	}
	return snapshot, nil
}

func archivePreviousWeek(ctx context.Context, now time.Time) error {
	window, err := selectWeekWindow(now, "-1")
	if err != nil {
		return err
	}
	review, err := readSelectedWeek(ctx, now, window)
	if err != nil || review.Source == "archived" {
		return err
	}
	// A partial reconstruction is useful as a read but must not become the
	// final archived review or permit its carryover write.
	if len(review.SourceErrors) > 0 {
		return fmt.Errorf("cannot archive %s while review sources are unavailable", review.Week)
	}
	return store.WithLock(support.Path("weeks.lock"), func() error {
		state, err := loadWeekState(review.Week)
		if err != nil || state.Review != nil {
			return err
		}
		review.Source, review.SourceNote = "archived", ""
		state.Review = &review
		return saveWeekState(state)
	})
}
