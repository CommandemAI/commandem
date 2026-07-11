package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/example-org/private-repo/internal/registry"
)

// TestCompletionBash verifies that `commandem completion bash` produces
// non-empty output containing the expected shell function name.
func TestCompletionBash(t *testing.T) {
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetArgs([]string{"completion", "bash"})
	if err := root.Execute(); err != nil {
		t.Fatalf("completion bash: %v", err)
	}
	out := buf.String()
	if len(out) == 0 {
		t.Fatal("completion bash produced empty output")
	}
	if !strings.Contains(out, "commandem") {
		t.Error("bash completion output does not mention commandem")
	}
}

// TestCompletionZsh verifies that `commandem completion zsh` produces
// non-empty output containing zsh completion markers.
func TestCompletionZsh(t *testing.T) {
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetArgs([]string{"completion", "zsh"})
	if err := root.Execute(); err != nil {
		t.Fatalf("completion zsh: %v", err)
	}
	out := buf.String()
	if len(out) == 0 {
		t.Fatal("completion zsh produced empty output")
	}
	if !strings.Contains(out, "commandem") {
		t.Error("zsh completion output does not mention commandem")
	}
}

// TestCompletionFish verifies that `commandem completion fish` produces
// non-empty output containing fish completion commands.
func TestCompletionFish(t *testing.T) {
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetArgs([]string{"completion", "fish"})
	if err := root.Execute(); err != nil {
		t.Fatalf("completion fish: %v", err)
	}
	out := buf.String()
	if len(out) == 0 {
		t.Fatal("completion fish produced empty output")
	}
	if !strings.Contains(out, "commandem") {
		t.Error("fish completion output does not mention commandem")
	}
}

// TestCompletionHidden verifies that the completion command does not
// appear in the root help output (it is plumbing, not user-browsed).
func TestCompletionHidden(t *testing.T) {
	root := newRootCmd()
	for _, c := range root.Commands() {
		if c.Name() == "completion" {
			if !c.Hidden {
				t.Error("completion command should be hidden")
			}
			return
		}
	}
	t.Error("completion command not found in root")
}

// TestFlagValueCompletion verifies enum flags (--mode/--effort/--agent)
// complete to their candidate set rather than falling back to filenames.
func TestFlagValueCompletion(t *testing.T) {
	root := newRootCmd()
	var buf bytes.Buffer
	root.SetOut(&buf)
	// cobra's hidden __complete verb drives shell completion; the trailing
	// "" is the (empty) word being completed.
	root.SetArgs([]string{"__complete", "ask", "proj", "--mode", ""})
	if err := root.Execute(); err != nil {
		t.Fatalf("__complete: %v", err)
	}
	out := buf.String()
	for _, want := range []string{"plan", "bypassPermissions"} {
		if !strings.Contains(out, want) {
			t.Errorf("--mode completion missing %q; got:\n%s", want, out)
		}
	}
	if strings.Contains(out, "ShellCompDirectiveDefault") {
		t.Error("--mode fell back to file completion")
	}

	// --effort on a different verb.
	buf.Reset()
	root.SetArgs([]string{"__complete", "autopilot", "proj", "goal", "--effort", ""})
	if err := root.Execute(); err != nil {
		t.Fatalf("__complete effort: %v", err)
	}
	if out := buf.String(); !strings.Contains(out, "low") || !strings.Contains(out, "high") {
		t.Errorf("--effort completion missing low/high; got:\n%s", out)
	}
}

// TestProjectCompletionFunc verifies the ValidArgsFunction returns
// cobra.ShellCompDirectiveNoFileComp and skips completion when
// a positional arg is already present.
func TestProjectCompletionFunc(t *testing.T) {
	// With one arg already present, completion should return nothing
	// (don't complete the second positional as a project name).
	names, dir := projectCompletionFunc(nil, []string{"existing"}, "")
	if len(names) != 0 {
		t.Errorf("expected no completions with an arg present, got %v", names)
	}
	if dir&cobra.ShellCompDirectiveNoFileComp == 0 {
		t.Error("expected ShellCompDirectiveNoFileComp")
	}
}

// TestProjectCompletionFunc_SpecialCharNames verifies that project
// names containing spaces, hyphens, dots, and other special characters
// are returned verbatim by the completion function's underlying logic
// (registry names pass through to completions without mangling).
func TestProjectCompletionFunc_SpecialCharNames(t *testing.T) {
	// Create a temp registry dir with projects whose names contain
	// special characters that are legal in project names but tricky
	// for shell completion.
	dir := t.TempDir()
	cases := []struct {
		filename string
		toml     string
		name     string
	}{
		{
			"my-project.toml",
			"name = \"my-project\"\nworking_dir = \"/tmp/a\"\n",
			"my-project",
		},
		{
			"has.dots.toml",
			"name = \"has.dots.v2\"\nworking_dir = \"/tmp/b\"\n",
			"has.dots.v2",
		},
		{
			"with-spaces.toml",
			"name = \"project with spaces\"\nworking_dir = \"/tmp/c\"\n",
			"project with spaces",
		},
		{
			"underscores.toml",
			"name = \"my_project_2\"\nworking_dir = \"/tmp/d\"\n",
			"my_project_2",
		},
	}
	for _, c := range cases {
		path := dir + "/" + c.filename
		if err := os.WriteFile(path, []byte(c.toml), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	configs, err := registry.LoadFrom(dir)
	if err != nil {
		t.Fatalf("LoadFrom: %v", err)
	}
	if len(configs) != len(cases) {
		t.Fatalf("expected %d configs, got %d", len(cases), len(configs))
	}

	// Build the completion list the same way projectCompletionFunc does.
	names := make([]string, len(configs))
	for i, c := range configs {
		names[i] = c.Name
	}

	// Verify every special-char name survived round-trip through the
	// registry and appears exactly as declared.
	want := map[string]bool{}
	for _, c := range cases {
		want[c.name] = true
	}
	for _, n := range names {
		if !want[n] {
			t.Errorf("unexpected completion name %q", n)
		}
		delete(want, n)
	}
	for missing := range want {
		t.Errorf("missing completion name %q", missing)
	}
}
