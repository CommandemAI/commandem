package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

// confidenceOnlyResponder answers the main review prompt with a
// high-confidence bug and a low-confidence nitpick, and the confidence
// scorer prompt with their scores -- enough to drive plain `review
// --execute` end to end against a fake local model server, at zero real
// tokens.
func confidenceOnlyResponder(prompt string) string {
	if strings.Contains(prompt, "scoring code-review findings") {
		return "[92, 40]"
	}
	return "1. real race condition on shared map\n2. pre-existing style nit"
}

func setupDirtyReviewProject(t *testing.T, name string) {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q", "-b", "main")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("one\n"), 0o644)
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-qm", "feat: first")
	os.WriteFile(filepath.Join(dir, "a.txt"), []byte("two\n"), 0o644)
	if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
}

// TestReviewExecuteWithoutMinConfidenceFlagIsUnchanged: the confidence
// pass is OPT-IN for plain `review` (unlike audit's always-on pass) so an
// existing `commandem review --execute` script's cost profile and output
// shape do not change just because this feature shipped.
func TestReviewExecuteWithoutMinConfidenceFlagIsUnchanged(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	callCount := 0
	srv := fakeOpenAICompatibleServer(t, func(prompt string) string {
		callCount++
		return confidenceOnlyResponder(prompt)
	})
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "fake-local")
	setupDirtyReviewProject(t, "reviewnoconf")

	code, out := execVerb(t, "review", "reviewnoconf", "--execute", "--model", "local")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if !strings.Contains(out, "pre-existing style nit") {
		t.Errorf("without --min-confidence every raw finding must still print unfiltered:\n%s", out)
	}
	if strings.Contains(out, "finding(s) hidden") {
		t.Errorf("without --min-confidence no hiding/disclosure should happen:\n%s", out)
	}
	if callCount != 1 {
		t.Errorf("without --min-confidence only the ONE review call should fire (no extra scoring call), got %d calls", callCount)
	}
}

// TestReviewExecuteWithMinConfidenceFlagHidesLowConfidenceFinding is the
// opt-in path: passing --min-confidence runs the second scoring pass and
// hides the nitpick by default, counted and disclosed.
func TestReviewExecuteWithMinConfidenceFlagHidesLowConfidenceFinding(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", home)
	srv := fakeOpenAICompatibleServer(t, confidenceOnlyResponder)
	t.Setenv("COMMANDEM_LOCAL_LLM_URL", srv.URL)
	t.Setenv("COMMANDEM_LOCAL_LLM_MODEL", "fake-local")
	setupDirtyReviewProject(t, "reviewconf")

	code, out := execVerb(t, "review", "reviewconf", "--execute", "--model", "local", "--min-confidence", "80")
	if code != 0 {
		t.Fatalf("code=%d out=%q", code, out)
	}
	if strings.Contains(out, "pre-existing style nit") {
		t.Errorf("--min-confidence 80 must hide the low-confidence nitpick from the default view:\n%s", out)
	}
	if !strings.Contains(out, "real race condition") {
		t.Errorf("the high-confidence finding must still show:\n%s", out)
	}
	if !strings.Contains(out, "1 low-confidence finding(s) hidden") {
		t.Errorf("missing the disclosure line:\n%s", out)
	}

	code, out = execVerb(t, "review", "reviewconf", "--execute", "--model", "local", "--min-confidence", "80", "--json")
	if code != 0 {
		t.Fatalf("json: code=%d out=%q", code, out)
	}
	if !strings.Contains(out, "pre-existing style nit") {
		t.Errorf("--json must still carry the hidden finding (marked, never dropped):\n%s", out)
	}
	if !strings.Contains(out, `"hidden": true`) && !strings.Contains(out, `"hidden":true`) {
		t.Errorf("--json must mark the hidden finding:\n%s", out)
	}
}
