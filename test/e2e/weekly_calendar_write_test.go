package e2e

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWeeklyCalendarCommitmentTargetsOnlySelectedWeek(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Calendar commitment fixture"); code != 0 {
		t.Fatalf("add Mission: exit %d: %s", code, stderr)
	}
	const ref = "alpha#1"
	run := func(args ...string) {
		t.Helper()
		if _, stderr, code := c.run(args...); code != 0 {
			t.Fatalf("%v: exit %d: %s", args, code, stderr)
		}
	}
	monday := calendarMonday(time.Now())
	weekPath := func(offset int) string {
		return supportPath(c.home, filepath.Join("weeks", calendarFixtureWeek(monday.AddDate(0, 0, 7*offset))+".json"))
	}
	run("week", "--commit", ref, "--week", "+1")
	if got, err := os.ReadFile(weekPath(1)); err != nil || !strings.Contains(string(got), "Calendar commitment fixture") {
		t.Fatalf("future commitment missing: %v", err)
	}
	if _, err := os.Stat(weekPath(0)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("future commit wrote current week: %v", err)
	}
	run("week", "--uncommit", ref, "--week", "+1")
	if got, err := os.ReadFile(weekPath(1)); err == nil && strings.Contains(string(got), "Calendar commitment fixture") {
		t.Fatal("uncommit retained the selected Mission")
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if _, _, code := c.run("week", "--commit", ref, "--week", "-1"); code == 0 {
		t.Fatal("past commitment accepted")
	}
}

func TestWeeklyCalendarAgentWritesAreRefused(t *testing.T) {
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Calendar agent refusal fixture"); code != 0 {
		t.Fatalf("add Mission: exit %d: %s", code, stderr)
	}
	for _, args := range [][]string{
		{"week", "--commit", "alpha#1", "--week", "+1"},
		{"week", "--uncommit", "alpha#1", "--week", "+1"},
		{"week", "--rollover"},
	} {
		if _, _, code := c.runEnv([]string{"COMMANDEM_AGENT_RUN=1"}, args...); code == 0 {
			t.Errorf("agent write accepted: %v", args)
		}
	}
	dir := supportPath(c.home, "weeks")
	if entries, err := os.ReadDir(dir); err == nil {
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".json") {
				t.Errorf("agent write left a calendar record: %s", entry.Name())
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
