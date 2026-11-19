package main

import (
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/orchestrate"
	"path/filepath"
	"testing"
)

func TestFleetBackstopStopsAreFailedWithoutFlippingGoalSuccess(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	for _, reason := range []string{"budget", "max-turns", "blocked", "sentinel", "verified", "until"} {
		t.Run(reason, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "agents.json")
			st, err := agents.LoadStoreAt(path)
			if err != nil {
				t.Fatal(err)
			}
			rec, err := registerFleetRun(st, "fixture", "bounded goal", acrossRunOpts{kind: "conduct", model: "m"})
			if err != nil {
				t.Fatal(err)
			}
			finishFleetRun(st, rec, orchestrate.SubResult{Reason: reason})
			fresh, err := agents.LoadStoreAt(path)
			if err != nil {
				t.Fatal(err)
			}
			got := fresh.GetRun(rec.RunID)
			want := agents.Done
			if reason == "budget" || reason == "max-turns" || reason == "blocked" {
				want = agents.Failed
			}
			if got.Phase != want {
				t.Errorf("reason %s phase=%s want=%s", reason, got.Phase, want)
			}
		})
	}
}
