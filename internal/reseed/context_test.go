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

func TestStripLeadingGeneratedSeed(t *testing.T) {
	seed := Compose("- keep the hard floor", "- internal/agents/chat.go:2628-2680", "")
	turn := seed + "Both"
	if got := StripLeadingGeneratedSeed(turn); got != "Both" {
		t.Fatalf("stripped composed turn = %q, want actual user remainder", got)
	}
	if got := StripLeadingGeneratedSeed(seed); got != "" {
		t.Fatalf("seed-only turn = %q, want no visible user content", got)
	}
	if got := StripLeadingGeneratedSeed(strings.TrimSpace(seed)); got != "" {
		t.Fatalf("trimmed seed-only replay = %q, want no visible user content", got)
	}

	// The generated block must be both leading and complete. Similar user text
	// and a torn persisted block remain byte-for-byte visible rather than being
	// broadly rewritten by a Markdown or delimiter heuristic.
	incomplete := strings.TrimSuffix(seed, "--- END RECOVERED CONTEXT ---\n\n") + "Both"
	for _, text := range []string{
		"Please quote this:\n" + turn,
		incomplete,
		"--- RECOVERED CONTEXT ---\nuser-authored note\n--- END RECOVERED CONTEXT ---\n\nBoth",
	} {
		if got := StripLeadingGeneratedSeed(text); got != text {
			t.Fatalf("non-generated text changed:\n got %q\nwant %q", got, text)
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
