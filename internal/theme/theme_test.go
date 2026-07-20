package theme

import "testing"

const draculaJSONC = `{
  // a comment (JSONC)
  "name": "Dracula",
  "type": "dark",
  "colors": {
    "editor.background": "#282A36",
    "editor.foreground": "#F8F8F2",
    "focusBorder": "#BD93F9",
    "terminal.ansiRed": "#FF5555",
    "terminal.ansiGreen": "#50FA7B",
  },
  "tokenColors": [
    { "scope": "comment", "settings": { "foreground": "#6272A4" } },
    { "scope": ["string", "string.quoted"], "settings": { "foreground": "#F1FA8C" } },
    { "scope": "keyword.control", "settings": { "foreground": "#FF79C6" } }
  ]
}`

func TestImportVSCode(t *testing.T) {
	th, err := ImportVSCode([]byte(draculaJSONC), "")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if th.Name != "Dracula" || th.Appearance != "dark" {
		t.Errorf("name/appearance = %q/%q", th.Name, th.Appearance)
	}
	if th.Background != "#282a36" || th.Foreground != "#f8f8f2" {
		t.Errorf("bg/fg = %q/%q (normalized lowercase, alpha dropped)", th.Background, th.Foreground)
	}
	if th.Accent != "#bd93f9" {
		t.Errorf("accent = %q, want focusBorder #bd93f9", th.Accent)
	}
	// ANSI: defined slots take the theme's color, missing slots fall back.
	if len(th.ANSI) != 16 {
		t.Fatalf("ansi len = %d, want 16", len(th.ANSI))
	}
	if th.ANSI[1] != "#ff5555" || th.ANSI[2] != "#50fa7b" {
		t.Errorf("ansi red/green = %q/%q", th.ANSI[1], th.ANSI[2])
	}
	if th.ANSI[0] != standardANSI[0] {
		t.Errorf("undefined ansi black should fall back to standard, got %q", th.ANSI[0])
	}
	// Syntax: mapped from tokenColors (scope prefix match).
	if th.Syntax.Comment != "#6272a4" {
		t.Errorf("comment = %q", th.Syntax.Comment)
	}
	if th.Syntax.String != "#f1fa8c" {
		t.Errorf("string (from a []string scope) = %q", th.Syntax.String)
	}
	// "keyword.control" must satisfy the wanted "keyword" prefix.
	if th.Syntax.Keyword != "#ff79c6" {
		t.Errorf("keyword (from keyword.control) = %q", th.Syntax.Keyword)
	}
	// A category with no token color falls back (never empty).
	if th.Syntax.Function == "" {
		t.Errorf("function should fall back, not be empty")
	}
}

func TestImportRejectsNonTheme(t *testing.T) {
	if _, err := ImportVSCode([]byte(`{"name":"x"}`), ""); err == nil {
		t.Errorf("a theme with no colors map should be rejected")
	}
	if _, err := ImportVSCode([]byte(`not json at all`), ""); err == nil {
		t.Errorf("garbage should be rejected")
	}
}

func TestNormHex(t *testing.T) {
	cases := map[string]string{
		"#282A36":   "#282a36", // lowercased
		"#FF5555AA": "#ff5555", // alpha dropped
		"#abc":      "#aabbcc", // #rgb expanded
		"nope":      "",
		"":          "",
		"#12":       "",
	}
	for in, want := range cases {
		if got := normHex(in); got != want {
			t.Errorf("normHex(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStripJSONC(t *testing.T) {
	in := []byte("{\n // line\n \"a\": \"http://x\", /* block */ \"b\": 1,\n}")
	out := string(stripJSONC(in))
	// The URL's // inside a string must survive; the trailing comma removed.
	if !contains(out, "http://x") {
		t.Errorf("stripped a // inside a string literal: %s", out)
	}
	if contains(out, "// line") || contains(out, "/* block */") {
		t.Errorf("comments not stripped: %s", out)
	}
	if contains(out, "1,\n}") {
		t.Errorf("trailing comma not removed: %s", out)
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || indexOf(s, sub) >= 0)
}
func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
