package main

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestLookoutCLIBehindFiltersAndUsesStableEpisode(t *testing.T) {
	now := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	sample := clitracking.ReleaseLag{
		Installed: "1.0.0", Latest: "1.0.3", Channel: "latest",
		Releases: 3, Since: now.Add(-time.Hour), Observed: now,
	}
	unknown := sample
	unknown.Installed = ""
	stale := sample
	stale.Observed = now.Add(-72 * time.Hour)
	lag := map[string]clitracking.ReleaseLag{
		"codex": sample, "claude": sample, "gemini": unknown, "grok": stale, "muse": sample,
	}
	prefs := support.Preferences{LookoutCLIPins: "claude"}
	snapshot := rules.AdmiralSnapshot{Now: now, CLIBehind: qualifyingCLIReleaseLag(now, prefs, lag)}
	out := rules.EvaluateAdmiral(snapshot)
	if len(out) != 1 || out[0].Subject != "codex" || out[0].Trigger != rules.TriggerCLIBehind ||
		!strings.Contains(out[0].Evidence, "installed 1.0.0, latest 1.0.3, channel latest") {
		t.Fatalf("unexpected CLI escalation: %+v", out)
	}
	sample.Latest, sample.Releases = "1.0.4", 4
	lag["codex"] = sample
	snapshot.CLIBehind = qualifyingCLIReleaseLag(now, prefs, lag)
	next := rules.EvaluateAdmiral(snapshot)
	if len(next) != 1 || next[0].ID != out[0].ID {
		t.Fatalf("latest version bump replaced the open episode: %+v", next)
	}
}
