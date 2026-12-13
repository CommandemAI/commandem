package usagefleet

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

var panelNow = time.Date(2026, 12, 9, 17, 20, 0, 0, time.Local)

// The captured /usage panel (Grok Build 1.0.106, 2026-12-09) reads as 62%,
// SuperGrok, resetting December 14 at 17:55 local.
func TestGrokPanelParsesTheCapturedScreen(t *testing.T) {
	got, err := parseGrokPanel(string(fixture(t, "grok_usage_panel.txt")), panelNow)
	if err != nil {
		t.Fatal(err)
	}
	want := time.Date(2026, 12, 14, 17, 55, 0, 0, time.Local)
	if got.Plan != "SuperGrok" || got.UsedPct != 62 || !got.ResetsAt.Equal(want) {
		t.Fatalf("got %+v, want SuperGrok 62%% reset %v", got, want)
	}
}

// The raw terminal bytes the CLI wrote, replayed through the screen emulator,
// give the same reading: this is the path the live probe takes.
func TestGrokPanelParsesTheCapturedTerminalBytes(t *testing.T) {
	s := newGrokScreen(40, 120)
	s.Feed(fixture(t, "grok_usage_panel.raw"))
	got, err := parseGrokPanel(s.Text(), panelNow)
	if err != nil {
		t.Fatalf("%v\n%s", err, s.Text())
	}
	if got.Plan != "SuperGrok" || got.UsedPct != 62 || got.ResetsAt.Month() != time.December || got.ResetsAt.Day() != 14 ||
		got.ResetsAt.Hour() != 17 || got.ResetsAt.Minute() != 55 {
		t.Fatalf("got %+v", got)
	}
}

// A multi-byte rune split across two reads must still land as one cell.
func TestGrokScreenHoldsASplitRune(t *testing.T) {
	s := newGrokScreen(2, 10)
	box := []byte("│")
	s.Feed(box[:1])
	s.Feed(box[1:])
	if got := s.Lines()[0]; got != "│" {
		t.Fatalf("line = %q", got)
	}
	s.Feed([]byte("\x1b[2;3Hab\x1b[2;3H\x1b[K"))
	if got := s.Lines()[1]; got != "" {
		t.Fatalf("erase line = %q", got)
	}
}

// Anything the panel does not say exactly is unknown, never a guess.
func TestGrokPanelMismatchIsUnknown(t *testing.T) {
	good := string(fixture(t, "grok_usage_panel.txt"))
	for name, text := range map[string]string{
		"empty":             "",
		"other tab":         strings.ReplaceAll(good, "Weekly limit (SuperGrok)", "Session info"),
		"no plan":           strings.ReplaceAll(good, "(SuperGrok)", ""),
		"no percent":        strings.ReplaceAll(good, "62%", "sixty"),
		"percent over 100":  strings.ReplaceAll(good, "62%", "162%"),
		"no reset":          strings.ReplaceAll(good, "Resets: December 14, 17:55", "Resets: soon"),
		"bad month":         strings.ReplaceAll(good, "December", "Smarch"),
		"bad time":          strings.ReplaceAll(good, "17:55", "25:99"),
		"two weekly limits": good + "\n" + good,
		"loading":           strings.ReplaceAll(good, "62%", "Loading..."),
	} {
		if got, err := parseGrokPanel(text, panelNow); err == nil {
			t.Errorf("%s: parsed %+v; want a mismatch error", name, got)
		}
	}
}

func TestGrokPanelResetYearRollsOver(t *testing.T) {
	text := string(fixture(t, "grok_usage_panel.txt"))
	got, err := parseGrokPanel(text, time.Date(2026, 12, 30, 9, 0, 0, 0, time.Local))
	if err != nil || got.ResetsAt.Year() != 2027 {
		// A reset that is already days past on the same year can only be next year's.
		t.Fatalf("got %+v err %v", got, err)
	}
}

// The reader's reading reaches the fleet row with its source, plan, reset and
// age; an error reads as unknown with the reason and no percent.
func TestGrokRowFromPanelReading(t *testing.T) {
	reset := time.Date(2026, 12, 14, 17, 55, 0, 0, time.Local)
	home := grokHome(t, true)
	u := ReadGrokUsage(context.Background(), GrokUsageInput{Home: home, Panel: func(context.Context, string) (GrokPanelReading, error) {
		return GrokPanelReading{Plan: "SuperGrok", UsedPct: 62, ResetsAt: reset, AsOf: panelNow}, nil
	}})
	row := GrokRow(u, "default")
	if row.UsedPct == nil || *row.UsedPct != 62 || row.Window != "weekly" || row.Plan != "SuperGrok" ||
		row.Source != GrokPanelSource || row.Evidence != EvidenceReported || row.ResetsAt != Stamp(reset) || row.AsOf != Stamp(panelNow) {
		t.Fatalf("row %+v", row)
	}
	bad := ReadGrokUsage(context.Background(), GrokUsageInput{Home: home, Panel: func(context.Context, string) (GrokPanelReading, error) {
		return GrokPanelReading{}, errors.New("panel did not match")
	}})
	if r := GrokRow(bad, "default"); r.UsedPct != nil || r.LimitState != LimitUnknown || r.Evidence != EvidenceUnavailable || !strings.Contains(r.Source, "panel did not match") {
		t.Fatalf("mismatch row %+v", r)
	}
	// A signed-out profile never starts the reader.
	called := false
	ReadGrokUsage(context.Background(), GrokUsageInput{Home: grokHome(t, false), Panel: func(context.Context, string) (GrokPanelReading, error) {
		called = true
		return GrokPanelReading{}, nil
	}})
	if called {
		t.Fatal("signed-out profile started the panel reader")
	}
}

// The cache keeps the provider from being started more than once per
// interval, never serves a value past its reset, and never turns a failed
// read into the old number.
func TestGrokPanelCache(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	home := grokHome(t, true)
	reset := panelNow.Add(5 * 24 * time.Hour)
	calls := 0
	var next func() (GrokPanelReading, error)
	read := func(now time.Time, noProbe bool) GrokUsage {
		return readGrokPanelCached(context.Background(), home, now, noProbe, func(context.Context, string) (GrokPanelReading, error) {
			calls++
			return next()
		})
	}
	next = func() (GrokPanelReading, error) {
		return GrokPanelReading{Plan: "SuperGrok", UsedPct: 62, ResetsAt: reset, AsOf: panelNow}, nil
	}
	if u := read(panelNow, true); u.UsedPct != nil || calls != 0 {
		t.Fatalf("cached-only read with an empty cache: %+v calls=%d", u, calls)
	}
	if u := read(panelNow, false); u.UsedPct == nil || *u.UsedPct != 62 || calls != 1 {
		t.Fatalf("first read: %+v calls=%d", u, calls)
	}
	if u := read(panelNow.Add(9*time.Minute), false); u.UsedPct == nil || calls != 1 {
		t.Fatalf("inside the interval it must not respawn: %+v calls=%d", u, calls)
	}
	if u := read(panelNow.Add(9*time.Minute), true); u.UsedPct == nil || u.Panel == nil || u.Panel.AsOf.IsZero() {
		t.Fatalf("cached-only read: %+v", u)
	}
	next = func() (GrokPanelReading, error) { return GrokPanelReading{}, errors.New("panel did not match") }
	if u := read(panelNow.Add(11*time.Minute), false); u.UsedPct != nil || calls != 2 || !strings.Contains(u.Reason, "panel did not match") {
		t.Fatalf("a failed read must be unknown, not the old 62: %+v calls=%d", u, calls)
	}
	if u := read(panelNow.Add(12*time.Minute), false); u.UsedPct != nil || calls != 2 {
		t.Fatalf("a failed read waits out the interval: %+v calls=%d", u, calls)
	}
	next = func() (GrokPanelReading, error) {
		return GrokPanelReading{Plan: "SuperGrok", UsedPct: 70, ResetsAt: reset, AsOf: panelNow.Add(30 * time.Minute)}, nil
	}
	if u := read(panelNow.Add(30*time.Minute), false); u.UsedPct == nil || *u.UsedPct != 70 || calls != 3 {
		t.Fatalf("recovery: %+v calls=%d", u, calls)
	}
	if u := read(reset.Add(time.Hour), true); u.UsedPct != nil {
		t.Fatalf("a reading past its reset is not current: %+v", u)
	}
}

// Real capture (grok 1.0.106, 2026-12-12): one Weekly limit in the modal, and
// the status bar under the prompt also says "Weekly limit left: 8%". The bar
// is not a second limit.
func TestGrokPanelIgnoresTheStatusBarWeeklyText(t *testing.T) {
	got, err := parseGrokPanel(string(fixture(t, "grok_usage_panel_footer.txt")), panelNow)
	if err != nil {
		t.Fatal(err)
	}
	if got.Plan != "SuperGrok" || got.UsedPct != 92 || len(got.Limits) != 1 {
		t.Fatalf("got %+v", got)
	}
}

// Synthetic fixture: the real capture plus a second labeled limit (the real
// panel has shown only one so far). Each limit keeps its label; the headline
// is the highest.
func TestGrokPanelParsesEveryLabeledWeeklyLimit(t *testing.T) {
	got, err := parseGrokPanel(string(fixture(t, "grok_usage_panel_multi.txt")), panelNow)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Limits) != 2 || got.Limits[0].Label != "SuperGrok" || got.Limits[0].UsedPct != 92 ||
		got.Limits[1].Label != "Grok Heavy" || got.Limits[1].UsedPct != 37 || got.Limits[1].ResetsAt.Day() != 15 ||
		got.Plan != "SuperGrok" || got.UsedPct != 92 {
		t.Fatalf("got %+v", got)
	}
	rows := GrokLimitRows(GrokUsage{UsedPct: &got.UsedPct, Panel: &got}, "default")
	if len(rows) != 2 || rows[0].Window != "weekly SuperGrok" || rows[1].Window != "weekly Grok Heavy" || *rows[1].UsedPct != 37 {
		t.Fatalf("rows %+v", rows)
	}
	one, _ := parseGrokPanel(string(fixture(t, "grok_usage_panel.txt")), panelNow)
	if r := GrokLimitRows(GrokUsage{UsedPct: &one.UsedPct, Panel: &one}, "default"); r != nil {
		t.Fatalf("single limit added rows: %+v", r)
	}
}

// An unrecognized panel still reads unknown, with the reason.
func TestGrokPanelUnrecognizedKeepsReason(t *testing.T) {
	_, err := parseGrokPanel("Context usage\nSession info\n", panelNow)
	if err == nil || !strings.Contains(err.Error(), "no Weekly limit section") {
		t.Fatalf("err %v", err)
	}
}
