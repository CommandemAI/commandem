package swarmtemplate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/recipe"
)

// TestTemplateRecipeReceivesTaskInput: 19 of 25 builtin recipes take their
// brief through {{input}}. A template must be able to supply it (the same
// brief `recipe run <name> --all "<brief>"` passes), parameterized like any
// other string, or every such recipe dispatches with an empty brief.
func TestTemplateRecipeReceivesTaskInput(t *testing.T) {
	tpl, err := Parse([]byte("name = 'brief'\n[params]\nbrief = { required = true }\n[targets]\nprojects = ['a']\n[task]\nrecipe = 'r'\ninput = 'do {{brief}} now'\n"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, map[string]string{"brief": "add tests"})
	if err != nil {
		t.Fatal(err)
	}
	get := func(string) (recipe.Recipe, error) {
		return recipe.Recipe{Name: "r", Template: "In {{project}}: {{input}}"}, nil
	}
	got, err := p.TaskFor("alpha", "/tmp/alpha", get)
	if err != nil {
		t.Fatal(err)
	}
	if got != "In alpha: do add tests now" {
		t.Fatalf("task = %q", got)
	}
}

// TestTemplateLeavesNonIdentifierBracesAlone: a task about templating code
// legitimately contains `{{ .Values.image }}`. Only identifier-shaped
// placeholders are template/recipe parameters; anything else is literal text
// (the recipe engine's own rule), not an "unresolved placeholder" failure.
func TestTemplateLeavesNonIdentifierBracesAlone(t *testing.T) {
	tpl, err := Parse([]byte("name = 'helm'\n[targets]\nprojects = ['a']\n[task]\ntext = 'fix {{ .Values.image }} and {{- if .x }} in {{project}}'\n"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := Render(tpl, nil)
	if err != nil {
		t.Fatalf("literal template syntax rejected: %v", err)
	}
	got, err := p.TaskFor("alpha", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "{{ .Values.image }}") || !strings.Contains(got, "in alpha") {
		t.Fatalf("task = %q", got)
	}
}

// TestTemplateStoreDoesNotQuarantineFutureTemplate: Parse rejects unknown
// keys on purpose, but a key a NEWER binary added is not corruption. An older
// binary must refuse to use that version without renaming it to .corrupt
// (contract resilience: reads tolerate a future version; only real
// corruption is quarantined).
func TestTemplateStoreDoesNotQuarantineFutureTemplate(t *testing.T) {
	st := OpenAt(t.TempDir())
	if _, err := st.Save("dep-audit", []byte(sample)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Dir(), "dep-audit", "v1.toml")
	future := sample + "\nfuture_field = 1\n"
	if err := os.WriteFile(path, []byte(future), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.Load("dep-audit", 1); err == nil {
		t.Fatal("accepted an unsupported key")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != future {
		t.Fatalf("future-version template was moved or changed: %v", err)
	}
	if _, err := os.Stat(path + ".corrupt"); !os.IsNotExist(err) {
		t.Fatalf("future-version template quarantined: %v", err)
	}
}
