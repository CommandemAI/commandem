package main

// These tests intentionally use only pre-tracker Go APIs. Literal new TOML
// keys are fixture data, so a missing experiments key is semantic RED.
import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/support"
)

func experimentLegacyWeekCollectors() weekCollectors {
	return weekCollectors{
		inbox:     func(context.Context, time.Time) []inboxItem { return nil },
		roadmap:   func() []roadmap.MissionCard { return nil },
		reminders: func(time.Time) []Reminder { return nil },
		usage:     func(time.Time) fleetUsageReport { return fleetUsageReport{} },
		digest:    func() json.RawMessage { return nil },
		receipts:  func() []weekReceipt { return nil },
		committed: func() ([]weekCommitment, error) { return nil, nil },
		carryover: func() ([]weekCommitment, error) { return nil, nil },
	}
}

func TestWeekExperimentArrayWithLegacyEightCollectors(t *testing.T) {
	got := gatherWeek(context.Background(), time.Date(2026, 10, 15, 12, 0, 0, 0, time.UTC), experimentLegacyWeekCollectors())
	if len(got.SourceMS) != 8 {
		t.Fatalf("legacy collectors changed: %#v", got.SourceMS)
	}
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]json.RawMessage
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	rows, ok := out["experiments"]
	if !ok {
		t.Fatal("Week JSON omitted the experiments collection after real gatherWeek delivery")
	}
	if string(rows) != "[]" {
		t.Fatalf("nil optional collector must encode [], got %s", rows)
	}
}

func experimentLinkFixture(t *testing.T, project string) string {
	t.Helper()
	dir := t.TempDir()
	manifest := fmt.Sprintf(`name = %q
[[campaign]]
id = "c-11111111"
title = "Goal"
status = "now"
[[mission]]
id = "m-11111111"
title = "Keep work current"
status = "now"
campaign = "Goal"
[[experiment]]
name = "linked-study"
lifecycle_only = true
mission_id = "m-11111111"
status = "done"
cap_usd = 10.0
spend_usd = 0.0
spend_source = "reported"
`, project)
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestRoadmapAndBoardExposeScopedExperimentLinksWithoutWritingMessages(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_WORKSPACE", "")
	experimentLinkFixture(t, "FixtureA")
	experimentLinkFixture(t, "FixtureB")
	boardDir := support.Path("board")
	if err := os.MkdirAll(boardDir, 0700); err != nil {
		t.Fatal(err)
	}
	logPath, readPath := filepath.Join(boardDir, "board.jsonl"), filepath.Join(boardDir, "board_read.json")
	logBytes := []byte("{\"id\":\"fixture-note\",\"from\":\"FixtureB\",\"to\":\"FixtureA\",\"body\":\"kept\",\"at\":\"2026-10-15T12:00:00Z\"}\n")
	readBytes := []byte("[\"fixture-note\"]\n")
	if err := os.WriteFile(logPath, logBytes, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(readPath, readBytes, 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		args []string
		want int
	}{
		{"project-roadmap", []string{"roadmap", "FixtureA", "--json"}, 1},
		{"fleet-roadmap", []string{"roadmap", "--board", "--json"}, 2},
		{"project-messages", []string{"board", "FixtureA", "--json"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			code, text := execVerb(t, tc.args...)
			if code != 0 {
				t.Fatalf("delivery failed exit%d: %s", code, text)
			}
			var out map[string]json.RawMessage
			if err := json.Unmarshal([]byte(text), &out); err != nil {
				t.Fatalf("invalid JSON: %v: %s", err, text)
			}
			raw, ok := out["experiments"]
			if !ok {
				t.Fatal("production read omitted experiment links")
			}
			var rows []struct{ Project, Name string }
			if err := json.Unmarshal(raw, &rows); err != nil {
				t.Fatal(err)
			}
			if len(rows) != tc.want {
				t.Fatalf("linked rows=%d want%d", len(rows), tc.want)
			}
			for _, row := range rows {
				if tc.want == 1 && row.Project != "FixtureA" {
					t.Fatal("other project leaked into explicit scope")
				}
			}
		})
	}
	for path, want := range map[string][]byte{logPath: logBytes, readPath: readBytes} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("read mutated board file %s", filepath.Base(path))
		}
	}
}
