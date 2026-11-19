package main

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// Retired screen names (CLAUDE.md Names: Bridge, Squadron; never Monitor or
// Swarm as a product label) must not come back in help text or summaries.
// Verbs, flags and JSON keys keep their names; only the words people read move.
var retiredLabelPhrases = regexp.MustCompile(
	`Monitor workspace|Monitor snapshot|Monitor: \d|(Name|name) this swarm|not a swarm|bounded swarm|one swarm's|swarm of worker`)

func TestHelpGoldensUseNoRetiredLabels(t *testing.T) {
	files, _ := filepath.Glob(filepath.Join("testdata", "golden", "help_*.txt"))
	if len(files) < 10 {
		t.Fatalf("expected the help goldens, found %d", len(files))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := retiredLabelPhrases.Find(b); m != nil {
			t.Errorf("%s uses retired label %q", f, m)
		}
	}
}

// The registered help text (what --help prints) must match the goldens, which
// carry the new words; and the observe summary line names the Bridge.
func TestObserveSummaryLineNamesTheBridge(t *testing.T) {
	got := observeSummaryLine(7, 3, 0)
	if want := "Bridge: 7 signals from 3 sources."; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	got = observeSummaryLine(7, 3, 2)
	if want := "Bridge: 7 signals from 3 sources (2 source failures)."; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	if retiredLabelPhrases.MatchString(got) {
		t.Fatalf("summary uses a retired label: %q", got)
	}
}

// Control: the guard regex must be able to fail.
func TestRetiredLabelGuardCanFail(t *testing.T) {
	for _, s := range []string{"for the Monitor workspace", "Name this swarm", "Monitor: 3 signals"} {
		if !retiredLabelPhrases.MatchString(s) {
			t.Errorf("guard missed %q", s)
		}
	}
}
