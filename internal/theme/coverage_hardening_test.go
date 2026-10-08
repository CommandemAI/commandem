package theme

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func isolatedThemeStore(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	base := t.TempDir()
	t.Setenv("COMMANDEM_HOME", base)
	return base
}

func writeThemeFixture(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The baseline left the picker and use operations untested. Exercise the same
// store functions they use, including corrupt files and reset persistence.
func TestThemeStoreLifecycle(t *testing.T) {
	base := isolatedThemeStore(t)
	if Dir() != filepath.Join(base, "themes") {
		t.Fatalf("Dir = %q", Dir())
	}
	if List() != nil || Summaries() != nil || Active() != "" {
		t.Fatal("new store must be empty")
	}
	if err := SetActive(""); err != nil {
		t.Fatal(err)
	}
	if _, err := Load("missing"); !os.IsNotExist(err) {
		t.Fatalf("missing load = %v", err)
	}
	themes := []Theme{
		{Name: "Zulu Night", Appearance: "dark", Accent: "#123456", Source: "vscode:Zulu"},
		{Name: "Alpha Day", Appearance: "light", Accent: "#abcdef"},
	}
	for _, th := range themes {
		if err := Save(th); err != nil {
			t.Fatal(err)
		}
		got, err := Load(th.Name)
		if err != nil || !reflect.DeepEqual(got, th) {
			t.Fatalf("round trip = %#v, %v; want %#v", got, err, th)
		}
	}
	if Path("Alpha Day") != filepath.Join(Dir(), "alpha-day.json") {
		t.Fatalf("Path = %q", Path("Alpha Day"))
	}
	writeThemeFixture(t, Path("broken"), "{bad json")
	writeThemeFixture(t, filepath.Join(Dir(), "notes.txt"), "ignored")
	if err := os.Mkdir(filepath.Join(Dir(), "directory.json"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := List(); !reflect.DeepEqual(got, []string{"alpha-day", "broken", "zulu-night"}) {
		t.Fatalf("List = %v", got)
	}
	want := []Summary{
		{ID: "alpha-day", Name: "Alpha Day", Appearance: "light", Accent: "#abcdef"},
		{ID: "zulu-night", Name: "Zulu Night", Appearance: "dark", Accent: "#123456", Source: "vscode:Zulu"},
	}
	if got := Summaries(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Summaries = %#v", got)
	}
	if _, err := Load("broken"); err == nil || !strings.Contains(err.Error(), `corrupt theme "broken"`) {
		t.Fatalf("corrupt load = %v", err)
	}
	for _, name := range []string{"Zulu Night", "Alpha Day"} {
		if err := SetActive(name); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(activePath())
		if err != nil || string(b) != Slug(name) || Active() != Slug(name) {
			t.Fatalf("active marker = %q, %v", b, err)
		}
	}
	writeThemeFixture(t, activePath(), " alpha-day\n")
	if Active() != "alpha-day" {
		t.Fatalf("trimmed marker = %q", Active())
	}
	if err := SetActive(" \t"); err != nil {
		t.Fatal(err)
	}
	if Active() != "" {
		t.Fatal("clear left active theme")
	}
	if _, err := os.Stat(activePath()); !os.IsNotExist(err) {
		t.Fatalf("cleared marker still exists: %v", err)
	}
}

func TestThemeStoreBlockedDirectory(t *testing.T) {
	isolatedThemeStore(t)
	writeThemeFixture(t, Dir(), "file blocks theme directory")
	if err := Save(Theme{Name: "Blocked"}); err == nil {
		t.Fatal("Save accepted file as directory")
	}
	if err := SetActive("Blocked"); err == nil {
		t.Fatal("SetActive accepted file as directory")
	}
	if err := SetActive(""); err == nil {
		t.Fatal("clear hid invalid parent error")
	}
	if err := EnsureBuiltins(); err == nil {
		t.Fatal("EnsureBuiltins hid stat failure")
	}
	if List() != nil || Active() != "" {
		t.Fatal("blocked directory should not produce themes or active slug")
	}
}

func TestEnsureBuiltinsPersistsAndPreservesExisting(t *testing.T) {
	isolatedThemeStore(t)
	if err := EnsureBuiltins(); err != nil {
		t.Fatal(err)
	}
	builtins := Builtins()
	if len(List()) != len(builtins) {
		t.Fatalf("installed %d, want %d", len(List()), len(builtins))
	}
	for _, want := range builtins {
		got, err := Load(want.Name)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("builtin round trip = %#v, %v", got, err)
		}
	}
	edited := builtins[0]
	edited.Accent = "#123456"
	if err := Save(edited); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(Path(builtins[1].Name)); err != nil {
		t.Fatal(err)
	}
	if err := EnsureBuiltins(); err != nil {
		t.Fatal(err)
	}
	got, err := Load(edited.Name)
	if err != nil || !reflect.DeepEqual(got, edited) {
		t.Fatalf("existing theme overwritten: %#v, %v", got, err)
	}
	if _, err := Load(builtins[1].Name); err != nil {
		t.Fatalf("missing builtin not restored: %v", err)
	}
}

func TestImportJSONCEscapedStringsAndTrailingCommas(t *testing.T) {
	src := `{
 // line comment
 "name": "URL https://example.invalid /* literal */ \"quoted\" \\path",
 "colors": { /* block comment */ "editor.background": "#123456", },
 "tokenColors": [ {"scope": ["comment",], "settings": {"foreground": "#abcdef",},}, ],
 } // final comment without newline`
	got, err := ImportVSCode([]byte(src), "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != `URL https://example.invalid /* literal */ "quoted" \path` || got.Background != "#123456" || got.Syntax.Comment != "#abcdef" {
		t.Fatalf("JSONC import = %#v", got)
	}
	for _, src := range []string{`{"colors":{/* unterminated`, `{"colors":{`, `{"colors":[]}`} {
		if _, err := ImportVSCode([]byte(src), ""); err == nil {
			t.Fatalf("accepted malformed input %q", src)
		}
	}
}

func TestImportMissingPaletteKeys(t *testing.T) {
	for _, tc := range []struct{ name, kind, bg, fg string }{
		{"dark", "dark", "#1e1e1e", "#d4d4d4"},
		{"light", "LIGHT", "#ffffff", "#1e1e1e"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ImportVSCode([]byte(`{"type":"`+tc.kind+`","colors":{"focusBorder":42,"editor.foreground":{},"terminal.ansiRed":"invalid"}}`), "")
			if err != nil {
				t.Fatal(err)
			}
			if got.Name != "imported" || got.Source != "vscode:unknown" || got.Appearance != tc.name || got.Background != tc.bg || got.Foreground != tc.fg || got.Accent != "#0a84ff" {
				t.Fatalf("fallback palette = %#v", got)
			}
			if got.EditorBG != tc.bg || got.TermBG != tc.bg || got.EditorFG != tc.fg || got.TermFG != tc.fg {
				t.Fatal("editor/terminal defaults differ from primary palette")
			}
			if !reflect.DeepEqual(got.ANSI, standardANSI) {
				t.Fatalf("ANSI defaults = %v", got.ANSI)
			}
			if got.Status != (Status{Good: "#00cd00", Warn: "#cdcd00", Bad: "#cd0000", Info: "#00cdcd"}) {
				t.Fatalf("status = %#v", got.Status)
			}
			want := Syntax{Comment: "#7f7f7f", String: "#00cd00", Keyword: "#cd00cd", Number: "#cdcd00", Function: "#0000ee", Type: "#00cdcd", Variable: tc.fg, Constant: "#cdcd00"}
			if got.Syntax != want {
				t.Fatalf("syntax defaults = %#v", got.Syntax)
			}
			for _, color := range []string{got.Surfaces.Base, got.Surfaces.Surface, got.Surfaces.Elevated, got.Surfaces.Sidebar, got.Surfaces.Inset} {
				if normHex(color) != color {
					t.Fatalf("missing/invalid surface = %q", color)
				}
			}
		})
	}
}

func TestTokenScopesSpecificityAndInvalidEntries(t *testing.T) {
	src := `{"colors":{"editor.background":"#000000"},"tokenColors":[
 {"scope":"comment", "settings":{"foreground":"#111111"}},
 {"scope":"comment.line", "settings":{"foreground":"#222222"}},
 {"scope":"comment.line", "settings":{"foreground":"#333333"}},
 {"scope":["string.quoted, variable.other", "storage"], "settings":{"foreground":"#445566AA"}},
 {"scope":"constant.numeric.integer", "settings":{"foreground":"#123456"}},
 {"scope":"support.function", "settings":{"foreground":"#234567"}},
 {"scope":"entity.name.type", "settings":{"foreground":"#345678"}},
 {"scope":"constant.language", "settings":{"foreground":"#456789"}},
 {"scope":"comment.line.more", "settings":{"foreground":"invalid"}},
 {"scope":42, "settings":{"foreground":"#ffffff"}},
 {"settings":{"foreground":"#ffffff"}}
 ]}`
	got, err := ImportVSCode([]byte(src), "Override")
	if err != nil {
		t.Fatal(err)
	}
	want := Syntax{Comment: "#222222", String: "#445566", Keyword: "#445566", Variable: "#445566", Number: "#123456", Function: "#234567", Type: "#345678", Constant: "#456789"}
	if got.Syntax != want || got.Name != "Override" {
		t.Fatalf("scope mapping = %#v, name %q", got.Syntax, got.Name)
	}
	for _, tc := range []struct {
		raw  string
		want []string
	}{
		{`42`, nil}, {`{}`, nil}, {`" , "`, nil},
		{`[" comment, string ", "", "variable"]`, []string{"comment", "string", "variable"}},
	} {
		if got := (vscodeToken{Scope: json.RawMessage(tc.raw)}).scopeList(); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("scopeList(%s) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}
