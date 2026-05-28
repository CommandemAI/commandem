package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// TestCompletionBash verifies that `polaris completion bash` produces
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
	if !strings.Contains(out, "polaris") {
		t.Error("bash completion output does not mention polaris")
	}
}

// TestCompletionZsh verifies that `polaris completion zsh` produces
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
	if !strings.Contains(out, "polaris") {
		t.Error("zsh completion output does not mention polaris")
	}
}

// TestCompletionFish verifies that `polaris completion fish` produces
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
	if !strings.Contains(out, "polaris") {
		t.Error("fish completion output does not mention polaris")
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
