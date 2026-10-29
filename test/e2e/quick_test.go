// Tests for `commandem quick` -- the chat composer's Quick Actions data
// source (owner request 2026-10-29). These drive the REAL built binary
// against a real registered git-repo project, proving the shipped CLI
// actually parses --render/--run/--save and resolves a project, not just
// that the internal aggregator logic compiles (see internal/quick's and
// cmd/commandem/quick_test.go's unit coverage for that).
package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestQuickJSONOnFreshProjectHasFourSections(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("quick-fresh")

	out, stderr, code := c.run("quick", "quick-fresh", "--json")
	if code != 0 {
		t.Fatalf("quick --json exit %d: %s", code, stderr)
	}
	var decoded struct {
		Quick struct {
			Project  string `json:"project"`
			Frequent struct {
				Status string `json:"status"`
			} `json:"frequent"`
			Saved struct {
				Status string `json:"status"`
			} `json:"saved"`
			Scripts struct {
				Status string `json:"status"`
			} `json:"scripts"`
			Context struct {
				Status string `json:"status"`
			} `json:"context"`
		} `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if decoded.Quick.Project != "quick-fresh" {
		t.Errorf("project = %q", decoded.Quick.Project)
	}
	for name, status := range map[string]string{
		"frequent": decoded.Quick.Frequent.Status,
		"saved":    decoded.Quick.Saved.Status,
		"scripts":  decoded.Quick.Scripts.Status,
		"context":  decoded.Quick.Context.Status,
	} {
		if status != "ok" && status != "empty" && status != "unavailable" {
			t.Errorf("section %s has an invalid status %q (must be ok/empty/unavailable)", name, status)
		}
	}
	_ = dir
}

func TestQuickRenderBuiltinRecipe(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-render")

	out, stderr, code := c.run("quick", "quick-render", "--render", "review-diff", "--json")
	if code != 0 {
		t.Fatalf("quick --render exit %d: %s", code, stderr)
	}
	var decoded struct {
		Rendered   string `json:"rendered"`
		NeedsInput bool   `json:"needs_input"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if !strings.Contains(decoded.Rendered, "quick-render") {
		t.Errorf("rendered = %q, want it to mention the project name", decoded.Rendered)
	}
	if decoded.NeedsInput {
		t.Error("review-diff has no {{input}} placeholder; needs_input should be false")
	}
}

func TestQuickRunRefusesUndeclaredScript(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-undeclared")

	_, _, code := c.run("quick", "quick-undeclared", "--run", "rm -rf /", "--json")
	if code == 0 {
		t.Fatal("an undeclared --run id must be refused by the real binary, never shelled")
	}
}

func TestQuickRunDeclaredScript(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("quick-declared")
	manifestPath := filepath.Join(dir, "commandem.toml")
	existing, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	withScript := string(existing) + "\n[[script]]\nname = \"greet\"\ncommand = \"echo hello-from-e2e\"\ndescription = \"greets\"\n"
	if err := os.WriteFile(manifestPath, []byte(withScript), 0o644); err != nil {
		t.Fatal(err)
	}
	// Re-add so the registry's own copy (registry.Load's source for check/
	// run/deploy) picks up the edit too -- quickBuildScripts reads [[script]]
	// fresh from the in-repo manifest regardless, but this keeps the fixture
	// honest about what a real re-registration looks like.
	if _, stderr, code := c.run("add", dir); code != 0 {
		t.Fatalf("re-add after editing manifest: exit %d: %s", code, stderr)
	}

	out, stderr, code := c.run("quick", "quick-declared", "--run", "script:greet", "--json")
	if code != 0 {
		t.Fatalf("quick --run script:greet exit %d: %s", code, stderr)
	}
	var decoded struct {
		Result struct {
			Output   string `json:"output"`
			ExitCode int    `json:"exit_code"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	if decoded.Result.ExitCode != 0 || !strings.Contains(decoded.Result.Output, "hello-from-e2e") {
		t.Errorf("result = %+v", decoded.Result)
	}
}

func TestQuickSaveViaStdinThenRender(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-save")

	if _, stderr, code := c.runStdin("Summarize {{diff}} in one paragraph.",
		"quick", "quick-save", "--save", "e2e-summary", "--json"); code != 0 {
		t.Fatalf("quick --save exit %d: %s", code, stderr)
	}

	out, stderr, code := c.run("quick", "quick-save", "--render", "e2e-summary", "--json")
	if code != 0 {
		t.Fatalf("quick --render of a just-saved recipe exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, "Summarize") {
		t.Errorf("rendered output missing the saved template text: %s", out)
	}
}

// commandem --help lists quick's own help; a brand-new verb needs this too.
func TestQuickHelpListed(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("quick", "--help")
	if code != 0 {
		t.Fatalf("quick --help exit %d", code)
	}
	if !strings.Contains(out, "--render") || !strings.Contains(out, "--run") || !strings.Contains(out, "--save") {
		t.Errorf("quick --help missing documented flags: %s", out)
	}
}
