package compile

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/CommandemAI/commandem/internal/policy"
)

// TestFlagshipTemplatesCompileForClaude loads the actual embedded payloads,
// not a second hand-authored definition, through both the store and compiler.
// This lives in A3 after T1 so intermediate landings have no forward import.
func TestFlagshipTemplatesCompileForClaude(t *testing.T) {
	for _, slug := range []string{"blank", "deep-researcher", "bug-hunter-auditor"} {
		t.Run(slug, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			doc, err := templates.Store().LoadTemplate(slug)
			if err != nil {
				t.Fatal(err)
			}
			plan, err := Compile(doc.Definition, agentdef.CompileClaude, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Files) != 1 || plan.Files[0].Path != filepath.Join(".claude", "agents", slug+".md") {
				t.Fatalf("unexpected compiled target: %v", plan.Files)
			}
			text := string(plan.Files[0].Data)
			if !strings.HasPrefix(text, "---\n") {
				t.Fatal("compiled file has no YAML front matter")
			}
			block, body, found := strings.Cut(text[4:], "\n---\n")
			if !found {
				t.Fatal("compiled front matter not closed")
			}
			var fm struct {
				Name            string   `yaml:"name"`
				DisallowedTools []string `yaml:"disallowedTools"`
				PermissionMode  string   `yaml:"permissionMode"`
			}
			if err := yaml.Unmarshal([]byte(block), &fm); err != nil {
				t.Fatal(err)
			}
			if fm.Name != slug {
				t.Fatalf("name %q does not bind template %q", fm.Name, slug)
			}
			wantMode := "default"
			if doc.Definition.Permissions.Mode == agentdef.PermissionPlan {
				wantMode = "plan"
			}
			if fm.PermissionMode != wantMode {
				t.Fatalf("unexpected permission mode %q", fm.PermissionMode)
			}
			if prompt := strings.TrimSpace(doc.Definition.System); prompt != "" && !strings.Contains(body, prompt) {
				t.Fatal("compiled system prompt lost actual template content")
			}
			if slug == "bug-hunter-auditor" {
				for _, denied := range policy.DefaultFloor() {
					if !slices.Contains(fm.DisallowedTools, denied) {
						t.Fatalf("compiled auditor lost fleet floor %q", denied)
					}
				}
			}
		})
	}
}
