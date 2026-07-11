package main

import (
	"strings"
	"testing"
)

// withColor forces the color gate for the duration of a test.
func withColor(t *testing.T, on bool) {
	t.Helper()
	colorOverride = &on
	t.Cleanup(func() { colorOverride = nil })
}

func TestPaintGating(t *testing.T) {
	withColor(t, false)
	if got := paint("hi", ansiRed); got != "hi" {
		t.Errorf("color off: paint should be a no-op, got %q", got)
	}
	withColor(t, true)
	got := paint("hi", ansiRed)
	if !strings.HasPrefix(got, ansiRed) || !strings.HasSuffix(got, ansiReset) || !strings.Contains(got, "hi") {
		t.Errorf("color on: want wrapped, got %q", got)
	}
}

func TestColorizeStateSummary(t *testing.T) {
	withColor(t, true)
	cases := map[string]string{
		"FAILING 2/3: test": ansiRed,
		"ERROR: boom":       ansiRed,
		"OK (5 checks)":     ansiGreen,
		"running pid=42":    ansiCyan,
		"finished: log":     ansiCyan,
		"idle":              "", // untinted
	}
	for in, wantCode := range cases {
		got := colorizeStateSummary(in)
		if wantCode == "" {
			if got != in {
				t.Errorf("%q: want untinted, got %q", in, got)
			}
			continue
		}
		if !strings.HasPrefix(got, wantCode) {
			t.Errorf("%q: want prefix %q, got %q", in, wantCode, got)
		}
	}
}

func TestColorizeStateSummaryOffIsIdentity(t *testing.T) {
	withColor(t, false)
	for _, in := range []string{"FAILING x", "OK y", "idle"} {
		if got := colorizeStateSummary(in); got != in {
			t.Errorf("color off: %q -> %q, want identity", in, got)
		}
	}
}

func TestColorizeGlyph(t *testing.T) {
	withColor(t, true)
	if got := colorizeGlyph("[ok]", "pass"); !strings.HasPrefix(got, ansiGreen) {
		t.Errorf("pass glyph not green: %q", got)
	}
	if got := colorizeGlyph("[!]", "fail"); !strings.HasPrefix(got, ansiRed) {
		t.Errorf("fail glyph not red: %q", got)
	}
	withColor(t, false)
	if got := colorizeGlyph("[ok]", "pass"); got != "[ok]" {
		t.Errorf("color off: glyph should be bare, got %q", got)
	}
}
