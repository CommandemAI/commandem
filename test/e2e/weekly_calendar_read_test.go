package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type weeklyCalendarFixture struct {
	Week          string `json:"week"`
	WindowStart   string `json:"window_start"`
	WindowEnd     string `json:"window_end"`
	Source        string `json:"source"`
	ViewKind      string `json:"view_kind"`
	CalendarItems []struct {
		Kind  string `json:"kind"`
		Title string `json:"title"`
		Due   string `json:"due"`
	} `json:"calendar_items"`
}

func calendarMonday(now time.Time) time.Time {
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	return day.AddDate(0, 0, -(int(day.Weekday())+6)%7)
}

func calendarFixtureWeek(now time.Time) string {
	y, w := now.ISOWeek()
	return fmt.Sprintf("%04d-W%02d", y, w)
}

func TestWeeklyCalendarReadWindows(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	monday := calendarMonday(time.Now())
	future := monday.AddDate(0, 0, 7)
	due := future.Format(time.DateOnly)
	run := func(args ...string) string {
		t.Helper()
		out, stderr, code := c.run(args...)
		if code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, stderr)
		}
		return out
	}
	read := func(selection string) weeklyCalendarFixture {
		t.Helper()
		var out weeklyCalendarFixture
		if err := json.Unmarshal([]byte(run("week", "--week", selection, "--json")), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	run("roadmap", "alpha", "--add-campaign", "Calendar campaign fixture", "--due", due)
	past := read("-1")
	if start := monday.AddDate(0, 0, -7); past.Week != calendarFixtureWeek(start) ||
		past.WindowStart != start.Format(time.DateOnly) || past.WindowEnd != monday.Format(time.DateOnly) ||
		past.ViewKind != "past" || past.Source != "reconstructed" {
		t.Fatalf("past window = %+v", past)
	}
	next := read("+1")
	if next.Week != calendarFixtureWeek(future) || next.ViewKind != "future" {
		t.Fatalf("next window = %+v", next)
	}
	found := false
	for _, item := range next.CalendarItems {
		found = found || item.Kind == "campaign" && item.Title == "Calendar campaign fixture" && item.Due == due
	}
	if !found {
		t.Fatalf("missing due campaign: %+v", next.CalendarItems)
	}
	if exact := read(calendarFixtureWeek(future)); exact.Week != next.Week || exact.WindowStart != next.WindowStart {
		t.Fatalf("exact selection = %+v, relative = %+v", exact, next)
	}
	month := run("week", "--month", due[:7], "--json")
	if !strings.Contains(month, "Calendar campaign fixture") {
		t.Fatalf("missing due campaign in month: %s", month)
	}
}

func TestWeeklyCalendarReadsFrozenReview(t *testing.T) {
	c := newCLI(t)
	week := calendarFixtureWeek(calendarMonday(time.Now()).AddDate(0, 0, -7))
	path := supportPath(c.home, filepath.Join("weeks", week+".json"))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	frozen := fmt.Sprintf(`{"schema_version":1,"week":%q,"committed":[],"review":{"schema_version":1,"week":%q,"finished":[{"task":"Frozen receipt fixture"}]}}`, week, week)
	if err := os.WriteFile(path, []byte(frozen), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("week", "--week", week, "--json")
	if code != 0 || !strings.Contains(out, "Frozen receipt fixture") || !strings.Contains(out, "archived") {
		t.Fatalf("read frozen review: exit %d, stdout=%s stderr=%s", code, out, stderr)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != frozen {
		t.Fatalf("view mutated stored archive: %v", err)
	}
}

func TestWeeklyCalendarRolloverPersistsReviewOnlyOnce(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	previous := calendarFixtureWeek(calendarMonday(time.Now()).AddDate(0, 0, -7))
	path := supportPath(c.home, filepath.Join("weeks", previous+".json"))
	run := func() []byte {
		t.Helper()
		if _, stderr, code := c.run("week", "--rollover", "--json"); code != 0 {
			t.Fatalf("rollover: exit %d: %s", code, stderr)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	before := run()
	var stored struct {
		Review *weeklyCalendarFixture `json:"review"`
	}
	if err := json.Unmarshal(before, &stored); err != nil {
		t.Fatal(err)
	}
	if stored.Review == nil || stored.Review.Week != previous || stored.Review.Source != "archived" {
		t.Fatalf("rollover did not persist the selected week review: %+v", stored.Review)
	}
	if after := run(); string(after) != string(before) {
		t.Fatal("repeat rollover rewrote the frozen review")
	}
}
