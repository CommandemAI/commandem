package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestThemeImportActivateAndListEndToEnd(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	source := filepath.Join(c.home, "audit-theme.json")
	writeF(t, source, `{
      // JSONC is accepted by VS Code and by the importer.
      "name": "E2E Glacier",
      "colors": {
        "editor.background": "#F4F7FB",
        "editor.foreground": "#172033",
        "focusBorder": "#185ABC",
        "terminal.ansiGreen": "#18733A",
      },
      "tokenColors": [
        {"scope":"keyword.control", "settings":{"foreground":"#7A2E99"}}
      ]
    }`)

	out, stderr, code := c.run("theme", "import", source, "--use", "--json")
	if code != 0 {
		t.Fatalf("theme import exited %d: %s", code, stderr)
	}
	var imported struct {
		Active bool `json:"active"`
		Theme  struct {
			Name, Appearance, Background string
			ANSI                         []string `json:"ansi"`
		} `json:"theme"`
	}
	if err := json.Unmarshal([]byte(out), &imported); err != nil {
		t.Fatalf("decode import output: %v\n%s", err, out)
	}
	if !imported.Active || imported.Theme.Name != "E2E Glacier" ||
		imported.Theme.Appearance != "light" || len(imported.Theme.ANSI) != 16 {
		t.Fatalf("unexpected normalized import: %#v", imported)
	}

	out, stderr, code = c.run("theme", "ls", "--json")
	if code != 0 {
		t.Fatalf("theme ls exited %d: %s", code, stderr)
	}
	var listed struct {
		Active string   `json:"active"`
		Themes []string `json:"themes"`
		Items  []struct {
			ID, Name, Appearance, Source string
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		t.Fatalf("decode list output: %v\n%s", err, out)
	}
	if listed.Active != "e2e-glacier" || len(listed.Themes) < 9 {
		t.Fatalf("active/themes = %q/%d, want imported active plus 8 built-ins", listed.Active, len(listed.Themes))
	}
	foundImported, foundBuiltin := false, false
	for _, item := range listed.Items {
		if item.ID == "e2e-glacier" && item.Name == "E2E Glacier" && item.Appearance == "light" {
			foundImported = true
		}
		if item.Source == "commandem:builtin" {
			foundBuiltin = true
		}
	}
	if !foundImported || !foundBuiltin {
		t.Fatalf("picker metadata missing imported=%v builtin=%v", foundImported, foundBuiltin)
	}

	stored := filepath.Join(c.home, "Library", "Application Support", "commandem", "themes", "e2e-glacier.json")
	if _, err := os.Stat(stored); err != nil {
		t.Fatalf("normalized theme was not stored for the app: %v", err)
	}
}
