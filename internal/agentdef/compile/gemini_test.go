package compile

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

// TestGeminiCapabilityVocabulary locks in the full eight-capability mapping
// verified against the installed gemini-cli 0.59.0 bundle's own TOOL_NAME
// constants (caps.go) -- a regression here means the bundle's own names
// changed underneath a CLI upgrade, which `commandem clis` and a re-run of
// this unit's verification method (not just this test) should catch.
func TestGeminiCapabilityVocabulary(t *testing.T) {
	def := blankFixture()
	def.Permissions.Mode = "" // isolate this test to capability translation only
	def.Tools.Allow = []string{"read", "grep", "glob", "edit", "write", "bash", "web_fetch", "web_search"}

	plan, err := Compile(def, agentdef.CompileGemini, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(gemini) = %v", err)
	}
	for _, w := range plan.Warnings {
		if w.Field == "tools.allow" {
			t.Errorf("every capability here is verified; expected no tools.allow warnings, got %+v", w)
		}
	}
	data := string(plan.Files[0].Data)
	for _, want := range []string{"read_file", "grep_search", "glob", "replace", "write_file", "run_shell_command", "web_fetch", "google_web_search"} {
		if !strings.Contains(data, want) {
			t.Errorf("expected gemini tool name %q in the rendered file:\n%s", want, data)
		}
	}
}

func TestGeminiBashPatternWarns(t *testing.T) {
	def := blankFixture()
	def.Tools.Allow = []string{"read", "Bash(git log:*)"}

	plan, err := Compile(def, agentdef.CompileGemini, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(gemini) = %v", err)
	}
	if strings.Contains(string(plan.Files[0].Data), "Bash(") {
		t.Errorf("claude's Bash(...) pattern syntax must never reach a gemini file:\n%s", plan.Files[0].Data)
	}
	found := false
	for _, w := range plan.Warnings {
		if strings.Contains(w.Message, "Bash(git log:*)") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a warning naming the dropped Bash(...) pattern, got %+v", plan.Warnings)
	}
}

func TestGeminiTargetPath(t *testing.T) {
	def := blankFixture()
	plan, err := Compile(def, agentdef.CompileGemini, t.TempDir())
	if err != nil {
		t.Fatalf("Compile(gemini) = %v", err)
	}
	want := ".gemini/agents/blank.md"
	if got := filepath.ToSlash(plan.Files[0].Path); got != want {
		t.Errorf("gemini target path = %q; want %q", got, want)
	}
}
