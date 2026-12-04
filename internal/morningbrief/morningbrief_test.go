package morningbrief

import (
	"encoding/json"
	"testing"
	"time"
)

func f(v float64) *float64 { return &v }

// The fixed night: 12:00Z on 2026-12-04; the window reaches back 18 hours.
func fixtureNight() Input {
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	return Input{
		Now: now,
		Runs: []Run{
			{Project: "Commandem", Task: "fix the slot race", Phase: "done", EndedAt: now.Add(-3 * time.Hour)},
			{Project: "Pathem", Task: "tidy   the\nreadme", Phase: "done", EndedAt: now.Add(-9 * time.Hour)},
			{Project: "Pathem", Task: "old work", Phase: "done", EndedAt: now.Add(-30 * time.Hour)}, // outside the window
			{Project: "Commandem", Task: "migrate the store", Phase: "failed", Reason: "budget", EndedAt: now.Add(-5 * time.Hour)},
			{Project: "Commandem", Task: "still running", Phase: "executing", EndedAt: now.Add(-1 * time.Hour)}, // not terminal
			{Project: "Commandem", Task: "from the future", Phase: "done", EndedAt: now.Add(2 * time.Hour)},     // clock skew: ignored
		},
		Steps: []Step{
			{Project: "Pathem", Title: "Approve the release notes", Kind: "task"},
			{Project: "Commandem", Title: "Pick the sample size", Kind: "decision"},
		},
		StepCount: 4, // two more than the list carries
		Nightly:   Nightly{Known: true, State: "failing", StartedAt: now.Add(-10 * time.Hour), HowKnown: "nightly full suite log result line"},
		Usage: []Usage{
			{Provider: "codex", Account: "a", Window: "weekly", UsedPct: f(40), LimitState: "ok"},
			{Provider: "claude", Account: "b", Window: "weekly", UsedPct: f(91), LimitState: "near"},
			{Provider: "gemini", Account: "c", Window: "daily"}, // no reading
		},
	}
}

func TestFixtureNightProducesAKnownBrief(t *testing.T) {
	b := Build(fixtureNight())
	if b.Day != Day(fixtureNight().Now) || b.SchemaVersion != 1 {
		t.Fatalf("day/schema: %+v", b)
	}
	if b.LandedCount != 2 || len(b.Landed) != 2 || b.Landed[0].Text != "fix the slot race" || b.Landed[1].Text != "tidy the readme" {
		t.Fatalf("landed (newest first, whitespace folded, window and future cut): %+v", b.Landed)
	}
	if b.FailedCount != 1 || b.Failed[0].Text != "migrate the store (budget)" {
		t.Fatalf("failed: %+v", b.Failed)
	}
	if b.OwnerSteps.Count != 4 || len(b.OwnerSteps.Items) != 2 || b.OwnerSteps.Items[0].Text != "Pick the sample size" {
		t.Fatalf("steps (count exact, a decision first): %+v", b.OwnerSteps)
	}
	if b.Nightly.State != "failing" || b.Nightly.HowKnown == "" {
		t.Fatalf("nightly: %+v", b.Nightly)
	}
	if len(b.Usage) != 3 || b.Usage[0].Provider != "claude" || b.Usage[2].Provider != "gemini" {
		t.Fatalf("usage tightest first, unknown last: %+v", b.Usage)
	}
	if want := "2 finished, 1 failed, 4 waiting on you, nightly failing"; b.Headline != want {
		t.Fatalf("headline = %q, want %q", b.Headline, want)
	}
	if b.Quiet {
		t.Fatal("a busy night is not quiet")
	}
	// Deterministic: the same input gives byte-identical JSON.
	a, _ := json.Marshal(Build(fixtureNight()))
	c, _ := json.Marshal(Build(fixtureNight()))
	if string(a) != string(c) {
		t.Fatal("the brief is not deterministic")
	}
}

func TestAQuietNightSaysSo(t *testing.T) {
	b := Build(Input{Now: fixtureNight().Now, Nightly: Nightly{Known: true, State: "passing", StartedAt: fixtureNight().Now}})
	if !b.Quiet || b.Headline != "Quiet night: nothing needs you." || b.LandedCount != 0 {
		t.Fatalf("quiet: %+v", b)
	}
	if got := Build(Input{Now: fixtureNight().Now}).Nightly.State; got != "unknown" {
		t.Fatalf("no nightly result must read unknown, got %q", got)
	}
}

func TestListsAreCappedButCountsStayExact(t *testing.T) {
	in := Input{Now: fixtureNight().Now}
	for i := 0; i < 9; i++ {
		in.Runs = append(in.Runs, Run{Project: "P", Task: "t", Phase: "done", EndedAt: in.Now.Add(-time.Duration(i+1) * time.Minute)})
	}
	b := Build(in)
	if b.LandedCount != 9 || len(b.Landed) != maxItems {
		t.Fatalf("cap: count %d len %d", b.LandedCount, len(b.Landed))
	}
}

func TestDismissalIsPerDayAndSurvivesRestart(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	if IsDismissed("2026-12-04") {
		t.Fatal("nothing dismissed yet")
	}
	if err := Dismiss("2026-12-04"); err != nil {
		t.Fatal(err)
	}
	if !IsDismissed("2026-12-04") {
		t.Fatal("dismissed today must read dismissed")
	}
	if IsDismissed("2026-12-05") {
		t.Fatal("tomorrow's brief must show again")
	}
}
