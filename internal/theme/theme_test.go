package theme

import (
	"encoding/json"
	"math"
	"testing"
)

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

func TestSurfaceLadder(t *testing.T) {
	// Imports sideBar.background (present) but derives the rest.
	src := `{"type":"dark","colors":{"editor.background":"#282A36","editor.foreground":"#F8F8F2","sideBar.background":"#21222C"}}`
	th, err := ImportVSCode([]byte(src), "T")
	if err != nil {
		t.Fatal(err)
	}
	s := th.Surfaces
	if s.Base != "#282a36" {
		t.Errorf("base = %q, want the editor background", s.Base)
	}
	if s.Sidebar != "#21222c" {
		t.Errorf("sidebar = %q, want the IMPORTED sideBar.background #21222c", s.Sidebar)
	}
	// Derived surfaces must differ from base (a real elevation step) and be
	// valid hex.
	for name, v := range map[string]string{"surface": s.Surface, "elevated": s.Elevated, "inset": s.Inset} {
		if v == "" || v[0] != '#' || len(v) != 7 {
			t.Errorf("%s = %q is not a #rrggbb color", name, v)
		}
		if v == s.Base {
			t.Errorf("%s should be an elevation step off base, not equal to it", name)
		}
	}
}

func TestBlendHex(t *testing.T) {
	if got := blendHex("#000000", "#ffffff", 0.5); got != "#808080" {
		t.Errorf("blend black->white 0.5 = %q, want ~#808080", got)
	}
	if got := blendHex("#282a36", "#ffffff", 0.0); got != "#282a36" {
		t.Errorf("blend t=0 should be a: %q", got)
	}
	if got := blendHex("zzz", "#fff", 0.5); got != "zzz" {
		t.Errorf("invalid input should return a: %q", got)
	}
}

func TestAppearanceAndTolerance(t *testing.T) {
	// No `type` (declared in package.json in the wild) + a light bg -> light.
	th, err := ImportVSCode([]byte(`{"colors":{"editor.background":"#ffffff","editor.foreground":"#1e1e1e"}}`), "L")
	if err != nil || th.Appearance != "light" {
		t.Errorf("light bg should infer light, got %q (err %v)", th.Appearance, err)
	}
	// Dark bg -> dark.
	d, _ := ImportVSCode([]byte(`{"colors":{"editor.background":"#101010","editor.foreground":"#eee"}}`), "D")
	if d.Appearance != "dark" {
		t.Errorf("dark bg should infer dark, got %q", d.Appearance)
	}
	// A NON-STRING colors value (GitHub's color-scale array) must be tolerated,
	// not fail the whole import.
	arr := `{"colors":{"editor.background":"#101010","symbolIcon.constantForeground":["#aff5b4","#7ee787"]}}`
	if _, err := ImportVSCode([]byte(arr), "A"); err != nil {
		t.Errorf("a non-string colors value should be tolerated, got %v", err)
	}
}

func TestAppearanceFallsBackToOtherFullSurfaceColors(t *testing.T) {
	// VS Code's built-in Light High Contrast theme omits editor.background and
	// declares its light chrome through title/status surface keys instead.
	src := `{"name":"Light HC","colors":{"titleBar.activeBackground":"#ffffff","titleBar.activeForeground":"#000000","focusBorder":"#0000ff"}}`
	th, err := ImportVSCode([]byte(src), "")
	if err != nil {
		t.Fatal(err)
	}
	if th.Appearance != "light" || th.Background != "#ffffff" || th.Foreground != "#000000" {
		t.Errorf("surface-only light theme = appearance %q bg %q fg %q", th.Appearance, th.Background, th.Foreground)
	}
}

func TestAppearanceFallsBackToNameWhenVSCodeManifestOwnsTheType(t *testing.T) {
	// The real built-in hc_light.json has neither `type` nor a full-surface
	// background; its package.json owns uiTheme=hc-light. Standalone import can
	// still preserve the intended mode from the theme's own display name.
	src := `{"name":"Light High Contrast","colors":{"statusBarItem.remoteBackground":"#ffffff","focusBorder":"#0000ff"}}`
	th, err := ImportVSCode([]byte(src), "")
	if err != nil {
		t.Fatal(err)
	}
	if th.Appearance != "light" || th.Background != "#ffffff" || th.Foreground != "#1e1e1e" {
		t.Errorf("manifest-typed light theme = appearance %q bg %q fg %q", th.Appearance, th.Background, th.Foreground)
	}
}

func TestBuiltinsAreCompleteAndReadable(t *testing.T) {
	got := Builtins()
	if len(got) < 8 {
		t.Fatalf("built-in selection = %d, want at least 8 full palettes", len(got))
	}
	seen := map[string]bool{}
	for _, th := range got {
		if seen[Slug(th.Name)] {
			t.Errorf("duplicate built-in slug %q", Slug(th.Name))
		}
		seen[Slug(th.Name)] = true
		if len(th.ANSI) != 16 || th.Source != "commandem:builtin" {
			t.Errorf("%s is incomplete: ansi=%d source=%q", th.Name, len(th.ANSI), th.Source)
		}
		if th.Surfaces.Base == "" || th.Surfaces.Surface == "" || th.Syntax.Keyword == "" {
			t.Errorf("%s is missing surface or syntax colors", th.Name)
		}
		if ratio := contrastRatio(th.Background, th.Foreground); ratio < 4.5 {
			t.Errorf("%s text contrast %.2f is below WCAG AA", th.Name, ratio)
		}
	}
}

func contrastRatio(a, b string) float64 {
	toLum := func(h string) float64 {
		r, g, bl, ok := rgb(h)
		if !ok {
			return 0
		}
		linear := func(v int) float64 {
			c := float64(v) / 255
			if c <= 0.04045 {
				return c / 12.92
			}
			return math.Pow((c+0.055)/1.055, 2.4)
		}
		return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(bl)
	}
	x, y := toLum(a), toLum(b)
	if x < y {
		x, y = y, x
	}
	return (x + 0.05) / (y + 0.05)
}

// --- chrome.toolbar_style (Mission: toolbar styles per theme) ---------------

func TestChromeRoundTrips(t *testing.T) {
	th := Theme{Name: "T", Chrome: &Chrome{ToolbarStyle: ToolbarStyleUnderline}}
	b, err := json.Marshal(th)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got Theme
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.Chrome == nil || got.Chrome.ToolbarStyle != ToolbarStyleUnderline {
		t.Fatalf("chrome did not round-trip: %+v", got.Chrome)
	}
	if got.ToolbarStyle() != ToolbarStyleUnderline {
		t.Errorf("ToolbarStyle() = %q, want %q", got.ToolbarStyle(), ToolbarStyleUnderline)
	}
}

func TestChromeAbsentDefaultsToGlass(t *testing.T) {
	// A theme JSON with no "chrome" key at all -- an old theme file, or a
	// freshly imported VS Code theme (ImportVSCode never sets Chrome).
	var th Theme
	if err := json.Unmarshal([]byte(`{"name":"X","appearance":"dark"}`), &th); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if th.Chrome != nil {
		t.Errorf("chrome should be nil (absent), got %+v", th.Chrome)
	}
	if got := th.ToolbarStyle(); got != ToolbarStyleGlass {
		t.Errorf("absent chrome: ToolbarStyle() = %q, want %q", got, ToolbarStyleGlass)
	}
	// ImportVSCode itself must never set Chrome -- an imported theme leaves
	// it empty so it inherits the app's default.
	imported, err := ImportVSCode([]byte(draculaJSONC), "")
	if err != nil {
		t.Fatal(err)
	}
	if imported.Chrome != nil {
		t.Errorf("ImportVSCode should leave chrome nil, got %+v", imported.Chrome)
	}
}

func TestChromeUnknownValueDegradesToGlass(t *testing.T) {
	cases := []string{"", "bogus", "Glass", "UNDERLINE", "flat"}
	for _, raw := range cases {
		th := Theme{Chrome: &Chrome{ToolbarStyle: raw}}
		if got := th.ToolbarStyle(); got != ToolbarStyleGlass {
			t.Errorf("toolbar_style=%q: ToolbarStyle() = %q, want degrade to %q", raw, got, ToolbarStyleGlass)
		}
	}
	// A recognized value is never touched.
	for _, raw := range []string{ToolbarStyleGlass, ToolbarStyleUnderline} {
		th := Theme{Chrome: &Chrome{ToolbarStyle: raw}}
		if got := th.ToolbarStyle(); got != raw {
			t.Errorf("toolbar_style=%q: ToolbarStyle() = %q, want unchanged", raw, got)
		}
	}
}

func TestBuiltinsToolbarStyle(t *testing.T) {
	// Owner decision 2026-10-15: glass is the default; Carbon (modeled on
	// IBM's dense Carbon Design System) is the one built-in that defaults
	// to underline. Every other built-in must stay glass.
	for _, th := range Builtins() {
		want := ToolbarStyleGlass
		if th.Name == "Commandem Carbon" {
			want = ToolbarStyleUnderline
		}
		if got := th.ToolbarStyle(); got != want {
			t.Errorf("%s toolbar style = %q, want %q", th.Name, got, want)
		}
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
