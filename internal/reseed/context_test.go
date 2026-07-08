package reseed

import (
	"strings"
	"testing"
)

func TestComposeSections(t *testing.T) {
	// Empty everything -> empty (no re-seed).
	if Compose("", "", "") != "" {
		t.Error("all-empty Compose should be empty")
	}

	// Ledger only: Facts section present, code/lessons absent.
	only := Compose("- keep the hard floor", "", "")
	if !strings.Contains(only, "RECOVERED CONTEXT") || !strings.Contains(only, "Facts:") ||
		!strings.Contains(only, "keep the hard floor") {
		t.Errorf("ledger-only missing framing/facts: %q", only)
	}
	if strings.Contains(only, "Relevant code") || strings.Contains(only, "Lessons from") {
		t.Errorf("ledger-only should not add code/lessons sections: %q", only)
	}
	if !strings.HasSuffix(only, "\n\n") {
		t.Errorf("seed must end with a blank-line separator: %q", only)
	}

	// All three: every section present.
	full := Compose("- fact", "- src/x.go:1-10\n  func x()", "- [other · fix] do the thing")
	for _, want := range []string{"Facts:", "Relevant code", "Lessons from", "src/x.go:1-10", "other · fix"} {
		if !strings.Contains(full, want) {
			t.Errorf("full compose missing %q in:\n%s", want, full)
		}
	}
}

func TestClipAndOneLine(t *testing.T) {
	if got := oneLine("  multi\n  line\ttext ", 100); got != "multi line text" {
		t.Errorf("oneLine collapse = %q", got)
	}
	long := strings.Repeat("a", 50)
	if got := clip(long, 10); len([]rune(got)) > 11 || !strings.HasSuffix(got, "…") {
		t.Errorf("clip did not cap: %q", got)
	}
	if got := firstLines("line one\nline two\nline three\nline four", 200); strings.Contains(got, "line three") {
		t.Errorf("firstLines should keep ~2 lines, got %q", got)
	}
}
