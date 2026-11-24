package web

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/theme"
)

// Mission m-92ecc379, theme parity. The web client's theme tests
// (src/state/theme.test.ts) check contrast for every built-in palette and
// pin the stylesheet's first paint to Midnight, but they run on a copy of the
// palettes (src/state/themeFixtures.ts) because Node cannot read Go. This is
// the other half: the copy must be the list internal/theme defines, and the
// stylesheet's first-paint background must be Midnight's.
func TestWebThemeFixturesMatchBuiltins(t *testing.T) {
	raw, err := os.ReadFile("src/state/themeFixtures.ts")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	builtins := theme.Builtins()
	for _, th := range builtins {
		want := fmt.Sprintf("[%q, %q, %q, %q, %q],", th.Name, th.Appearance, th.Background, th.Foreground, th.Accent)
		if !strings.Contains(src, want) {
			t.Errorf("themeFixtures.ts is missing or has drifted from the built-in theme: %s", want)
		}
	}
	rows := regexp.MustCompile(`(?m)^\s*\["Commandem [^"]+", "(dark|light)", `).FindAllString(src, -1)
	if len(rows) != len(builtins) {
		t.Errorf("themeFixtures.ts lists %d themes, internal/theme has %d", len(rows), len(builtins))
	}
}

func TestWebStylesheetFirstPaintIsMidnight(t *testing.T) {
	raw, err := os.ReadFile("src/styles/index.css")
	if err != nil {
		t.Fatal(err)
	}
	var midnight *theme.Theme
	for _, th := range theme.Builtins() {
		if th.Name == "Commandem Midnight" {
			th := th
			midnight = &th
		}
	}
	if midnight == nil {
		t.Fatal("no Commandem Midnight built-in theme")
	}
	css := string(raw)
	for token, want := range map[string]string{
		"--cmd-bg":       midnight.Surfaces.Base,
		"--cmd-surface":  midnight.Surfaces.Surface,
		"--cmd-input-bg": midnight.Surfaces.Inset,
		"--cmd-fg":       midnight.Foreground,
	} {
		m := regexp.MustCompile(regexp.QuoteMeta(token) + `:\s*([^;]+);`).FindStringSubmatch(css)
		if m == nil {
			t.Errorf("index.css does not declare %s", token)
			continue
		}
		if got := strings.TrimSpace(m[1]); !strings.EqualFold(got, want) {
			t.Errorf("index.css %s = %s, want Midnight's %s", token, got, want)
		}
	}
}
