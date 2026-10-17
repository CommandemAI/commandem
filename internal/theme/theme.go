// Package theme is the FULL-PALETTE theme model + a VS Code theme importer.
// The app's original theming is a preset (appearance mode + accent + bubble);
// this adds a swappable palette -- background/foreground/accent, the 16-color
// terminal ANSI palette, and editor colors -- so a VS Code theme .json can make
// the terminal + editor + chrome feel like Dracula/Nord/Solarized. The Go side
// parses + stores; the app reads the active theme and applies it.
package theme

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Theme is commandem's normalized palette (what the app consumes).
type Theme struct {
	Name       string   `json:"name"`
	Appearance string   `json:"appearance"` // "dark" | "light"
	Background string   `json:"background"`
	Foreground string   `json:"foreground"`
	Accent     string   `json:"accent"`
	EditorBG   string   `json:"editor_background"`
	EditorFG   string   `json:"editor_foreground"`
	TermBG     string   `json:"terminal_background"`
	TermFG     string   `json:"terminal_foreground"`
	ANSI       []string `json:"ansi"` // exactly 16 hex colors (xterm order)
	Status     Status   `json:"status"`
	Syntax     Syntax   `json:"syntax"`           // phase 2: editor token colors
	Surfaces   Surfaces `json:"surfaces"`         // chrome pass: elevation ladder
	Chrome     *Chrome  `json:"chrome,omitempty"` // toolbar/window chrome style, additive
	Source     string   `json:"source,omitempty"` // "vscode:<original name>"
}

// Chrome holds additive per-theme CHROME preferences -- how the app's own
// window chrome renders (toolbars), as opposed to Theme's content colors.
// A pointer on Theme so it's truly ABSENT (not just zero-valued) for an old
// theme file or a freshly imported VS Code theme, which leave it nil: the
// toolbar falls back to the built-in default. Room is left here for a later
// field (e.g. a density knob) without another schema break.
type Chrome struct {
	// ToolbarStyle is "glass" or "underline" (see ToolbarStyleGlass/
	// ToolbarStyleUnderline). Empty or unrecognized degrades to the
	// built-in default via ResolvedToolbarStyle -- never an error.
	ToolbarStyle string `json:"toolbar_style,omitempty"`
}

// The two toolbar chrome styles (owner decision 2026-10-15, after
// toolbar-style-mockups.html): GLASS is one translucent capsule behind the
// whole strip with the active tab a soft accent-tinted pill (macOS 26/27
// "Liquid Glass"); UNDERLINE is flat, dense items with a hairline under the
// row and a 2pt accent bar under the active tab -- the compact option.
const (
	ToolbarStyleGlass     = "glass"
	ToolbarStyleUnderline = "underline"
)

// ResolvedToolbarStyle returns this Chrome's effective toolbar style: its
// own value when it's one of the two known styles, else the built-in
// default ("glass"). An absent/unrecognized value degrades rather than
// erroring, matching the project's "a hand-edited pref degrades rather than
// hard-fails" doctrine (see "How commandem recall scope works").
func (c *Chrome) ResolvedToolbarStyle() string {
	if c == nil {
		return ToolbarStyleGlass
	}
	switch c.ToolbarStyle {
	case ToolbarStyleGlass, ToolbarStyleUnderline:
		return c.ToolbarStyle
	default:
		return ToolbarStyleGlass
	}
}

// ToolbarStyle is the theme-level convenience: a nil Chrome (old theme file,
// a freshly imported VS Code theme) resolves the same way an empty one
// would -- "glass", never a crash or an empty string a renderer has to
// special-case.
func (t Theme) ToolbarStyle() string { return t.Chrome.ResolvedToolbarStyle() }

// Surfaces is the chrome elevation ladder: the handful of background roles the
// whole app renders through (base window -> panes -> popovers), imported from
// the VS Code surface keys when present, else DERIVED from the theme's own
// bg/fg so a theme that omits them never leaves a role uncolored.
type Surfaces struct {
	Base     string `json:"base"`     // window / root
	Surface  string `json:"surface"`  // panes, cards, rows
	Elevated string `json:"elevated"` // popovers, sheets, menus
	Sidebar  string `json:"sidebar"`  // the sidebar
	Inset    string `json:"inset"`    // fields, wells, code blocks (deeper)
}

// Status holds the semantic colors (StatusPalette).
type Status struct {
	Good string `json:"good"`
	Warn string `json:"warn"`
	Bad  string `json:"bad"`
	Info string `json:"info"`
}

// Syntax holds editor token colors, mapped from VS Code tokenColors (TextMate
// scopes) into the small set of categories our tree-sitter highlighter uses.
type Syntax struct {
	Comment  string `json:"comment"`
	String   string `json:"string"`
	Keyword  string `json:"keyword"`
	Number   string `json:"number"`
	Function string `json:"function"`
	Type     string `json:"type"`
	Variable string `json:"variable"`
	Constant string `json:"constant"`
}

// standardANSI is the xterm 16-color fallback (used per-slot when a VS Code
// theme omits a terminal.ansi* key -- most do define them, some don't).
var standardANSI = []string{
	"#000000", "#cd0000", "#00cd00", "#cdcd00", "#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5",
	"#7f7f7f", "#ff0000", "#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff",
}

// vsAnsiKeys are the VS Code color keys in xterm slot order (0..15).
var vsAnsiKeys = []string{
	"terminal.ansiBlack", "terminal.ansiRed", "terminal.ansiGreen", "terminal.ansiYellow",
	"terminal.ansiBlue", "terminal.ansiMagenta", "terminal.ansiCyan", "terminal.ansiWhite",
	"terminal.ansiBrightBlack", "terminal.ansiBrightRed", "terminal.ansiBrightGreen", "terminal.ansiBrightYellow",
	"terminal.ansiBrightBlue", "terminal.ansiBrightMagenta", "terminal.ansiBrightCyan", "terminal.ansiBrightWhite",
}

// vscodeTheme is the subset of a VS Code color theme we read. Colors values are
// json.RawMessage, not string: a VALID theme (e.g. GitHub's) can carry a
// non-string value like a color-scale array under some keys, and a strict
// map[string]string would reject the whole file. colorStr extracts a string
// value and skips anything else.
type vscodeTheme struct {
	Name        string                     `json:"name"`
	Type        string                     `json:"type"` // "dark" | "light" | "hc"
	Colors      map[string]json.RawMessage `json:"colors"`
	TokenColors []vscodeToken              `json:"tokenColors"`
}

// colorStr returns the string value of a colors key, or "" for a missing key
// or a non-string value (an array/object/number).
func (vt vscodeTheme) colorStr(key string) string {
	raw, ok := vt.Colors[key]
	if !ok {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return s
}

// vscodeToken is one tokenColors entry. Scope is a string OR a []string in the
// wild, so it decodes as json.RawMessage and scopeList normalizes it.
type vscodeToken struct {
	Scope    json.RawMessage `json:"scope"`
	Settings struct {
		Foreground string `json:"foreground"`
	} `json:"settings"`
}

func (t vscodeToken) scopeList() []string {
	if len(t.Scope) == 0 {
		return nil
	}
	var one string
	if json.Unmarshal(t.Scope, &one) == nil {
		// A single scope string can itself be a comma-separated list.
		return splitScopes(one)
	}
	var many []string
	if json.Unmarshal(t.Scope, &many) == nil {
		var out []string
		for _, s := range many {
			out = append(out, splitScopes(s)...)
		}
		return out
	}
	return nil
}

func splitScopes(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// ImportVSCode parses a VS Code color-theme JSON (tolerant of JSONC comments +
// trailing commas) into a normalized Theme. `name` overrides the theme name
// when non-empty (else the theme's own name, else "imported").
func ImportVSCode(data []byte, name string) (Theme, error) {
	var vt vscodeTheme
	if err := json.Unmarshal(data, &vt); err != nil {
		// Retry after stripping JSONC comments + trailing commas (some themes
		// ship as JSONC, which encoding/json rejects).
		if err2 := json.Unmarshal(stripJSONC(data), &vt); err2 != nil {
			return Theme{}, fmt.Errorf("not a valid VS Code theme JSON: %w", err)
		}
	}
	if len(vt.Colors) == 0 {
		return Theme{}, fmt.Errorf("no \"colors\" map -- not a VS Code color theme (a token-only theme has no palette to import)")
	}

	c := func(keys ...string) string {
		for _, k := range keys {
			if v := normHex(vt.colorStr(k)); v != "" {
				return v
			}
		}
		return ""
	}

	// Appearance: some themes declare light/dark only in the extension's
	// package.json (uiTheme), NOT the theme JSON's `type`. Prefer the editor
	// background, then other full-surface backgrounds present in standalone
	// theme files. VS Code's built-in Light High Contrast is the key real-world
	// case: it omits editor.background but declares white title/status surfaces.
	// Getting this wrong sets the app's colorScheme wrong and breaks text contrast.
	appearance := "dark"
	if strings.EqualFold(vt.Type, "light") {
		appearance = "light"
	}
	observedBG := c("editor.background", "sideBar.background", "titleBar.activeBackground",
		"menu.background", "dropdown.background", "notifications.background", "statusBar.background")
	if bg := observedBG; bg != "" {
		if luminance(bg) > 0.5 {
			appearance = "light"
		} else {
			appearance = "dark"
		}
	} else if strings.TrimSpace(vt.Type) == "" {
		// A few VS Code built-ins keep uiTheme only in the extension manifest
		// and have no full-surface background in the JSON. Their own display
		// name is the only signal available to a standalone-file importer.
		label := strings.ToLower(firstNonEmpty(vt.Name, name))
		if strings.Contains(label, "light") && !strings.Contains(label, "dark") {
			appearance = "light"
		}
	}
	// Sensible ground colors per appearance when a key is missing.
	defBG, defFG := "#1e1e1e", "#d4d4d4"
	if appearance == "light" {
		defBG, defFG = "#ffffff", "#1e1e1e"
	}

	primaryBG := firstNonEmpty(c("editor.background", "sideBar.background", "titleBar.activeBackground"), defBG)
	primaryFG := firstNonEmpty(c("editor.foreground", "foreground", "sideBar.foreground",
		"titleBar.activeForeground"), defFG)
	th := Theme{
		Name:       firstNonEmpty(name, vt.Name, "imported"),
		Appearance: appearance,
		Background: primaryBG,
		Foreground: primaryFG,
		// Accent: the color VS Code uses for focus/emphasis, in preference order.
		Accent: firstNonEmpty(
			c("focusBorder", "button.background", "activityBarBadge.background",
				"textLink.foreground", "progressBar.background"),
			"#0a84ff"),
		EditorBG: firstNonEmpty(c("editor.background"), primaryBG),
		EditorFG: firstNonEmpty(c("editor.foreground"), primaryFG),
		TermBG:   firstNonEmpty(c("terminal.background", "editor.background"), primaryBG),
		TermFG:   firstNonEmpty(c("terminal.foreground", "editor.foreground"), primaryFG),
		Source:   "vscode:" + firstNonEmpty(vt.Name, "unknown"),
	}

	th.ANSI = make([]string, 16)
	for i, key := range vsAnsiKeys {
		th.ANSI[i] = firstNonEmpty(c(key), standardANSI[i])
	}
	// Semantic colors: prefer VS Code's own error/warning keys, else derive from
	// the ANSI palette (green/yellow/red/cyan).
	th.Status = Status{
		Good: firstNonEmpty(c("editorGutter.addedBackground", "gitDecoration.addedResourceForeground"), th.ANSI[2]),
		Warn: firstNonEmpty(c("editorWarning.foreground", "list.warningForeground"), th.ANSI[3]),
		Bad:  firstNonEmpty(c("editorError.foreground", "errorForeground"), th.ANSI[1]),
		Info: firstNonEmpty(c("editorInfo.foreground", "textLink.foreground"), th.ANSI[6]),
	}
	th.Syntax = mapSyntax(vt.TokenColors, th)
	// Chrome elevation ladder: prefer the VS Code surface keys, else derive
	// from base<->fg (a lighter step per elevation) and base<->black for inset.
	base := th.Background
	th.Surfaces = Surfaces{
		Base:     base,
		Surface:  firstNonEmpty(c("panel.background", "sideBarSectionHeader.background"), blendHex(base, th.Foreground, 0.06)),
		Elevated: firstNonEmpty(c("editorWidget.background", "menu.background", "dropdown.background"), blendHex(base, th.Foreground, 0.12)),
		Sidebar:  firstNonEmpty(c("sideBar.background", "activityBar.background"), blendHex(base, th.Foreground, 0.03)),
		Inset:    firstNonEmpty(c("input.background", "textCodeBlock.background"), blendHex(base, "#000000", 0.06)),
	}
	return th, nil
}

// blendHex linearly interpolates two #rrggbb colors by t in [0,1]. Invalid
// inputs return `a` (or "" if a is empty). Used to derive the surface ladder.
func blendHex(a, b string, t float64) string {
	ar, ag, ab, ok := rgb(a)
	br, bg, bb, ok2 := rgb(b)
	if !ok || !ok2 {
		return a
	}
	lerp := func(x, y int) int {
		v := float64(x) + (float64(y)-float64(x))*t
		if v < 0 {
			v = 0
		} else if v > 255 {
			v = 255
		}
		return int(v + 0.5)
	}
	return fmt.Sprintf("#%02x%02x%02x", lerp(ar, br), lerp(ag, bg), lerp(ab, bb))
}

// luminance is perceptual brightness in [0,1] (Rec. 601). >0.5 = a light color.
func luminance(hex string) float64 {
	r, g, b, ok := rgb(hex)
	if !ok {
		return 0
	}
	return (0.299*float64(r) + 0.587*float64(g) + 0.114*float64(b)) / 255
}

func rgb(hex string) (r, g, b int, ok bool) {
	h := normHex(hex)
	if h == "" {
		return 0, 0, 0, false
	}
	h = strings.TrimPrefix(h, "#")
	var v int64
	fmt.Sscanf(h, "%06x", &v)
	return int(v>>16) & 0xff, int(v>>8) & 0xff, int(v) & 0xff, true
}

// mapSyntax picks a color for each of our token categories from the VS Code
// tokenColors (TextMate scopes). We resolve a category to the token whose scope
// is the LONGEST (most specific) prefix match for the category's scope list --
// TextMate precedence is by specificity. Missing categories fall back to the
// theme's editor foreground / ANSI so the editor is never uncolored.
func mapSyntax(tokens []vscodeToken, th Theme) Syntax {
	// Build scope -> foreground (first definition wins per TextMate order, but
	// we keep the most specific via the length compare in lookup).
	type entry struct {
		scope string
		fg    string
	}
	var entries []entry
	for _, t := range tokens {
		fg := normHex(t.Settings.Foreground)
		if fg == "" {
			continue
		}
		for _, sc := range t.scopeList() {
			entries = append(entries, entry{scope: sc, fg: fg})
		}
	}
	// lookup: the fg of the entry whose scope is the longest prefix of any of
	// the wanted category scopes (or vice versa -- a wanted scope prefixing the
	// entry scope also matches, e.g. "string" matches "string.quoted.double").
	lookup := func(wanted []string) string {
		best, bestLen := "", -1
		for _, w := range wanted {
			for _, e := range entries {
				if strings.HasPrefix(e.scope, w) || strings.HasPrefix(w, e.scope) {
					if len(e.scope) > bestLen {
						best, bestLen = e.fg, len(e.scope)
					}
				}
			}
		}
		return best
	}
	fg := th.Foreground
	return Syntax{
		Comment:  firstNonEmpty(lookup([]string{"comment"}), th.ANSI[8]),
		String:   firstNonEmpty(lookup([]string{"string"}), th.ANSI[2]),
		Keyword:  firstNonEmpty(lookup([]string{"keyword", "storage"}), th.ANSI[5]),
		Number:   firstNonEmpty(lookup([]string{"constant.numeric", "constant"}), th.ANSI[3]),
		Function: firstNonEmpty(lookup([]string{"entity.name.function", "support.function"}), th.ANSI[4]),
		Type:     firstNonEmpty(lookup([]string{"entity.name.type", "support.type", "storage.type"}), th.ANSI[6]),
		Variable: firstNonEmpty(lookup([]string{"variable"}), fg),
		Constant: firstNonEmpty(lookup([]string{"constant.language", "support.constant"}), th.ANSI[3]),
	}
}

// --- store: themes/<slug>.json under the support dir + an active-name pref ---

// Dir is the themes directory under the support dir.
func Dir() string { return filepath.Join(support.Dir(), "themes") }

// Path is the file for a theme name (slugified).
func Path(name string) string { return filepath.Join(Dir(), Slug(name)+".json") }

// Slug normalizes a name to a filename-safe slug.
func Slug(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// Save writes a theme (atomic).
func Save(t Theme) error {
	b, err := json.MarshalIndent(t, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(Path(t.Name), b, 0o644)
}

// Load reads a theme by name.
func Load(name string) (Theme, error) {
	b, err := os.ReadFile(Path(name))
	if err != nil {
		return Theme{}, err
	}
	var t Theme
	if err := json.Unmarshal(b, &t); err != nil {
		return Theme{}, fmt.Errorf("corrupt theme %q: %w", name, err)
	}
	return t, nil
}

// DiscoverVSCode finds VS Code color-theme JSON files installed on this
// machine: the built-in themes inside the VS Code / Cursor / VSCodium /
// Insiders app bundles, plus every installed theme extension under the user's
// extension dirs. Returns absolute paths, deduped + sorted. Not every match is
// a COLOR theme (icon themes live in the same dir); ImportVSCode rejects those.
func DiscoverVSCode() []string {
	home, _ := os.UserHomeDir()
	var patterns []string
	for _, app := range []string{
		"/Applications/Visual Studio Code.app",
		"/Applications/Visual Studio Code - Insiders.app",
		"/Applications/VSCodium.app",
		"/Applications/Cursor.app",
	} {
		patterns = append(patterns, filepath.Join(app, "Contents/Resources/app/extensions/*/themes/*.json"))
	}
	for _, dir := range []string{".vscode", ".vscode-insiders", ".vscodium", ".cursor"} {
		patterns = append(patterns, filepath.Join(home, dir, "extensions/*/themes/*.json"))
	}
	seen := map[string]bool{}
	var out []string
	for _, p := range patterns {
		matches, _ := filepath.Glob(p)
		for _, m := range matches {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out
}

// activePath holds the slug of the active theme ("" file / absent = none, the
// preset system applies).
func activePath() string { return filepath.Join(Dir(), ".active") }

// SetActive marks a theme active (empty name clears it).
func SetActive(name string) error {
	if strings.TrimSpace(name) == "" {
		err := os.Remove(activePath())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return store.WriteAtomic(activePath(), []byte(Slug(name)), 0o644)
}

// Active returns the active theme slug ("" = none).
func Active() string {
	b, err := os.ReadFile(activePath())
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// List returns the installed theme names, sorted.
func List() []string {
	entries, err := os.ReadDir(Dir())
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			out = append(out, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(out)
	return out
}

// Summary is the stable picker metadata for a stored theme. ID is the slug the
// CLI accepts; Name is the human label preserved from the source theme.
type Summary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Appearance string `json:"appearance"`
	Accent     string `json:"accent"`
	Source     string `json:"source,omitempty"`
}

func Summaries() []Summary {
	var out []Summary
	for _, id := range List() {
		th, err := Load(id)
		if err != nil {
			continue
		}
		out = append(out, Summary{ID: id, Name: th.Name, Appearance: th.Appearance,
			Accent: th.Accent, Source: th.Source})
	}
	return out
}

// --- JSONC tolerance ---------------------------------------------------------

var trailingComma = regexp.MustCompile(`,(\s*[}\]])`)

// stripJSONC removes // and /* */ comments (outside strings) and trailing
// commas, so a JSONC theme file parses. A small state machine, not a full
// parser -- enough for VS Code theme files.
func stripJSONC(data []byte) []byte {
	var out []byte
	inStr, esc := false, false
	for i := 0; i < len(data); i++ {
		ch := data[i]
		if inStr {
			out = append(out, ch)
			if esc {
				esc = false
			} else if ch == '\\' {
				esc = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			out = append(out, ch)
			continue
		}
		if ch == '/' && i+1 < len(data) {
			if data[i+1] == '/' { // line comment
				for i < len(data) && data[i] != '\n' {
					i++
				}
				if i < len(data) {
					out = append(out, '\n')
				}
				continue
			}
			if data[i+1] == '*' { // block comment
				i += 2
				for i+1 < len(data) && !(data[i] == '*' && data[i+1] == '/') {
					i++
				}
				i++ // skip the closing '/'
				continue
			}
		}
		out = append(out, ch)
	}
	return trailingComma.ReplaceAll(out, []byte("$1"))
}

// --- helpers -----------------------------------------------------------------

var hexRe = regexp.MustCompile(`^#?[0-9a-fA-F]{3,8}$`)

// normHex validates + normalizes a color to #rrggbb (dropping any alpha and
// expanding #rgb). Returns "" for an unparseable value (so fallbacks apply).
func normHex(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || !hexRe.MatchString(s) {
		return ""
	}
	s = strings.TrimPrefix(s, "#")
	switch len(s) {
	case 3: // #rgb -> #rrggbb
		return "#" + string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	case 6, 8: // #rrggbb or #rrggbbaa -> drop alpha
		return "#" + strings.ToLower(s[:6])
	}
	return ""
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
