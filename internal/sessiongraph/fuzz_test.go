package sessiongraph

import (
	"testing"
	"unicode/utf8"
)

// FuzzMeaningfulPrompt hammers the leading-context-tag stripper that EVERY
// session parser (claude/codex/gemini) routes its first user turn through. Its
// slicing is intricate (manual index math over found tag boundaries) and it
// loops until real text remains, so the failure modes to rule out are a panic on
// a multibyte/edge boundary and a non-terminating loop (a hang is a fuzz
// failure). Invariants: never longer than the input, valid-UTF-8 preserved.
//
//	go test ./internal/sessiongraph -run x -fuzz FuzzMeaningfulPrompt
func FuzzMeaningfulPrompt(f *testing.F) {
	f.Add("just a question")
	f.Add("<system-reminder>ctx</system-reminder>real prompt")
	f.Add("<ide_opened_file path=x>...</ide_opened_file><cmd>y</cmd>do the thing")
	f.Add("<unclosed tag and then text")
	f.Add("<>")
	f.Add("<a><a><a>")         // repeated openers, no close
	f.Add("</close-only>text") // stray close
	f.Add("<тег>юникод</тег>текст")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		out := MeaningfulPrompt(s)
		if len(out) > len(s) {
			t.Fatalf("output grew: %d > %d (%q -> %q)", len(out), len(s), s, out)
		}
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Fatalf("valid UTF-8 in, invalid out: %q -> %q", s, out)
		}
	})
}

// FuzzTrunc covers the rune-truncation helper with ARBITRARY n (including the
// negative values the recent guard makes safe). Invariants: never panic, valid
// UTF-8 preserved, and for n >= 0 the result is at most n runes.
func FuzzTrunc(f *testing.F) {
	f.Add("hello", 3)
	f.Add("hello", 0)
	f.Add("hello", -1)
	f.Add("éàü😀", 2)
	f.Add("  spaced \n out  ", 5)
	f.Add("", 10)
	f.Fuzz(func(t *testing.T, s string, n int) {
		out := trunc(s, n)
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Fatalf("valid UTF-8 in, invalid out: %q,%d -> %q", s, n, out)
		}
		if n >= 0 && utf8.RuneCountInString(out) > n {
			t.Fatalf("n=%d but result has %d runes: %q", n, utf8.RuneCountInString(out), out)
		}
	})
}
