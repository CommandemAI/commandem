package claude

import (
	"encoding/json"
	"testing"
	"unicode/utf8"
)

// These three helpers flatten UNTRUSTED transcript content (whatever a user
// typed into claude, plus harness-injected context blocks) into a short session
// title. They slice by rune and run regexes over arbitrary text, so the failure
// mode to guard against is a panic on a multibyte boundary or a pathological
// input. The fuzz invariants: never panic, and valid-UTF-8 in -> valid-UTF-8 out
// (rune slicing must not split a codepoint), with the snippet length bounded.
//
//	go test ./internal/sources/claude -run x -fuzz FuzzShortenSnippet

func FuzzShortenSnippet(f *testing.F) {
	f.Add("hello world")
	f.Add("")
	f.Add("a really long message " + longString(500))
	f.Add("emoji 😀😀😀 and accents éàü " + longString(200))
	f.Add("<system-reminder>noise</system-reminder>actual text")
	f.Fuzz(func(t *testing.T, s string) {
		out := shortenSnippet(s)
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Fatalf("valid UTF-8 input produced invalid UTF-8 output: %q -> %q", s, out)
		}
		// cap is 80 runes; the truncating branch returns 79 runes + "..." = 82.
		if n := utf8.RuneCountInString(out); n > 82 {
			t.Fatalf("snippet too long: %d runes", n)
		}
	})
}

func FuzzStripHarnessTags(f *testing.F) {
	f.Add("<ide_opened_file>x</ide_opened_file>kept")
	f.Add("<system-reminder>")        // unclosed tag
	f.Add("</task-notification>only") // stray close
	f.Add("plain text")
	f.Add("")
	f.Fuzz(func(t *testing.T, s string) {
		out := stripHarnessTags(s)
		if utf8.ValidString(s) && !utf8.ValidString(out) {
			t.Fatalf("valid UTF-8 in, invalid out: %q -> %q", s, out)
		}
	})
}

func FuzzFirstUserMessageSnippet(f *testing.F) {
	f.Add([]byte(`{"content":"hello"}`))
	f.Add([]byte(`{"content":[{"type":"text","text":"hi"}]}`))
	f.Add([]byte(`{"content":[{"type":"image"}]}`))
	f.Add([]byte(`not json at all`))
	f.Add([]byte(``))
	f.Add([]byte(`{"content":12345}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		out := firstUserMessageSnippet(json.RawMessage(raw))
		if !utf8.ValidString(out) {
			t.Fatalf("non-UTF-8 snippet from %q: %q", raw, out)
		}
	})
}

func longString(n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = 'a' + byte(i%26)
	}
	return string(b)
}
