package main

import (
	"strings"
	"testing"
)

func TestRoffEsc(t *testing.T) {
	cases := map[string]string{
		"plain":    "plain",
		"dry-run":  `dry\-run`,
		`a\b`:      `a\\b`,
		"--flag":   `\-\-flag`,
		"a-b\\c-d": `a\-b\\c\-d`,
	}
	for in, want := range cases {
		if got := roffEsc(in); got != want {
			t.Errorf("roffEsc(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestBuildManPage(t *testing.T) {
	page := buildManPage(newRootCmd())
	for _, want := range []string{".TH COMMANDEM 1", ".SH NAME", ".SH COMMANDS", ".B status", ".B deploy"} {
		if !strings.Contains(page, want) {
			t.Errorf("man page missing %q", want)
		}
	}
	// Hyphenated command names must be roff-escaped (raw hyphen would render as a
	// Unicode minus), so the RAW form must not appear.
	if strings.Contains(page, ".B auto-triage") {
		t.Error("command name not roff-escaped: found raw '.B auto-triage'")
	}
	if !strings.Contains(page, `.B auto\-triage`) {
		t.Error("expected escaped '.B auto\\-triage' in the man page")
	}
}

func TestBuildMarkdownRefEndsWithOneNewline(t *testing.T) {
	ref := buildMarkdownRef(newRootCmd())
	if !strings.HasSuffix(ref, "\n") || strings.HasSuffix(ref, "\n\n") {
		t.Fatalf("generated CLI reference must end with exactly one newline")
	}
}
