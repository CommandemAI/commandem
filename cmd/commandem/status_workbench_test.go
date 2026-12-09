package main

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/checks"
)

func TestStatusSinceWorkbenchScope(t *testing.T) {
	_, base, lane := activityLanesFixture(t)
	history, err := checks.OpenHistory()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, name := range []string{base, lane} {
		if err := history.Append(checks.HistoryEntry{TS: now, Project: name, Event: "check_failed"}); err != nil {
			t.Fatal(err)
		}
		if err := agents.AppendReceipt(agents.Receipt{RunID: name, Project: name, FinishedAt: now}); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		name      string
		extraArgs []string
		wantLane  int
	}{
		{name: "default"},
		{name: "opt in", extraArgs: []string{"--include-workbenches"}, wantLane: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := append([]string{"status", "--since", "1h", "--json"}, tc.extraArgs...)
			code, out := execVerbStdout(t, args...)
			if code != 0 {
				t.Fatalf("status --since exit=%d output=%s", code, out)
			}
			var result struct {
				Changes []statusChange `json:"changes"`
			}
			if err := json.Unmarshal([]byte(out), &result); err != nil {
				t.Fatal(err)
			}
			type row struct{ project, kind string }
			counts := map[row]int{}
			for _, change := range result.Changes {
				counts[row{change.Project, change.Kind}]++
			}
			for _, kind := range []string{"check", "run"} {
				baseCount, laneCount := counts[row{base, kind}], counts[row{lane, kind}]
				if baseCount != 1 || laneCount != tc.wantLane {
					t.Errorf("%s counts: base=%d lane=%d, want base=1 lane=%d", kind, baseCount, laneCount, tc.wantLane)
				}
			}
		})
	}
}
