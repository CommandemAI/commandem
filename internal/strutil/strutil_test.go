package strutil

import (
	"testing"
	"unicode/utf8"
)

func TestTruncRunesNeverSplitsRune(t *testing.T) {
	// "café… 日本語" — multi-byte runes at boundaries a byte-slice would split.
	s := "café… 日本語"
	for n := 0; n <= len([]rune(s))+2; n++ {
		got := TruncRunes(s, n)
		if !utf8.ValidString(got) {
			t.Errorf("TruncRunes(%q, %d) = %q is not valid UTF-8", s, n, got)
		}
		if rc := utf8.RuneCountInString(got); rc > n {
			t.Errorf("TruncRunes(%q, %d) returned %d runes, want <= %d", s, n, rc, n)
		}
	}
	if TruncRunes("abc", 0) != "" {
		t.Error("n<=0 should yield empty")
	}
	if TruncRunes("abc", 10) != "abc" {
		t.Error("n >= len should return input unchanged")
	}
	// ASCII parity with the old byte-slice behavior.
	if TruncRunes("hello world", 5) != "hello" {
		t.Error("ASCII truncation should match s[:n]")
	}
}

func TestEllipsis(t *testing.T) {
	if got := Ellipsis("hello world", 5); got != "hello..." {
		t.Errorf("Ellipsis = %q", got)
	}
	if got := Ellipsis("short", 10); got != "short" {
		t.Errorf("no cut should not append: %q", got)
	}
	// Multi-byte: must stay valid UTF-8 and append only when cut.
	got := Ellipsis("日本語のテキスト", 3)
	if !utf8.ValidString(got) || got != "日本語..." {
		t.Errorf("Ellipsis multibyte = %q", got)
	}
}

func TestTitleFirst(t *testing.T) {
	if got := TitleFirst("hello"); got != "Hello" {
		t.Errorf("TitleFirst(hello) = %q", got)
	}
	// A multi-byte leading rune must not corrupt (the L3 class of bug).
	got := TitleFirst("über")
	if !utf8.ValidString(got) || got != "Über" {
		t.Errorf("TitleFirst(über) = %q", got)
	}
	if TitleFirst("") != "" {
		t.Error("empty should stay empty")
	}
}
