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
	"time"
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

func quickDecode(t *testing.T, out string) map[string]any {
	t.Helper()
	var d struct {
		Quick map[string]any `json:"quick"`
	}
	if err := json.Unmarshal([]byte(out), &d); err != nil {
		t.Fatalf("decode: %v\n%s", err, out)
	}
	return d.Quick
}

func TestQuickLiveWritesCacheThenCachedServesIt(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-cache")

	out, stderr, code := c.run("quick", "quick-cache", "--cached", "--json")
	if code != 0 {
		t.Fatalf("--cached (empty) exit %d: %s", code, stderr)
	}
	if q := quickDecode(t, out); q["cache"] != "empty" {
		t.Fatalf("cache before any live run = %v", q["cache"])
	}
	if _, stderr, code := c.run("quick", "quick-cache", "--json"); code != 0 {
		t.Fatalf("live exit %d: %s", code, stderr)
	}
	out, stderr, code = c.run("quick", "quick-cache", "--cached", "--json")
	if code != 0 {
		t.Fatalf("--cached exit %d: %s", code, stderr)
	}
	q := quickDecode(t, out)
	if q["cache"] != "cached" || q["stale"] != true || q["cached_at"] == nil || q["source_ms"] == nil {
		t.Fatalf("cached payload: %v", q)
	}
}

func TestQuickCachedIgnoresUnreadableTranscriptDir(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-nodisk")
	if _, stderr, code := c.run("quick", "quick-nodisk", "--json"); code != 0 {
		t.Fatalf("seed: %s", stderr)
	}
	claude := filepath.Join(c.home, ".claude")
	if err := os.MkdirAll(filepath.Join(claude, "projects"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(claude, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(claude, 0o755) })
	start := time.Now()
	out, stderr, code := c.run("quick", "quick-nodisk", "--cached", "--json")
	if code != 0 || time.Since(start) > 3*time.Second {
		t.Fatalf("exit %d after %v: %s", code, time.Since(start), stderr)
	}
	if quickDecode(t, out)["cache"] != "cached" {
		t.Fatal("expected a cache hit")
	}
}

func TestQuickPinUnpinCLI(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-pin")
	out, stderr, code := c.run("quick", "quick-pin", "--pin", "saved:review-diff", "--json")
	if code != 0 {
		t.Fatalf("pin exit %d: %s", code, stderr)
	}
	if !strings.Contains(out, `"pinned": "saved:review-diff"`) {
		t.Fatalf("pin output: %s", out)
	}
	if _, _, code := c.run("quick", "quick-pin", "--pin", "saved:does-not-exist"); code == 0 {
		t.Fatal("unknown id must fail")
	}
	out, _, _ = c.run("quick", "quick-pin", "--cached", "--json")
	pinned, _ := quickDecode(t, out)["pinned"].(map[string]any)
	items, _ := pinned["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("pinned items: %v", pinned)
	}
	if _, _, code := c.run("quick", "quick-pin", "--unpin", "saved:review-diff"); code != 0 {
		t.Fatal("unpin failed")
	}
	out, _, _ = c.run("quick", "quick-pin", "--cached", "--json")
	pinned, _ = quickDecode(t, out)["pinned"].(map[string]any)
	if items, _ := pinned["items"].([]any); len(items) != 0 {
		t.Fatalf("after unpin: %v", pinned)
	}
}

func TestQuickPinRefusedInAgentRunAndPlugin(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-gate")
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		if _, _, code := c.runEnv([]string{env}, "quick", "quick-gate", "--pin", "saved:review-diff"); code == 0 {
			t.Errorf("--pin must be refused under %s", env)
		}
		if _, _, code := c.runEnv([]string{env}, "quick", "quick-gate", "--cached", "--json"); code != 0 {
			t.Errorf("--cached must stay allowed under %s", env)
		}
	}
}

func TestQuickAgentProfileFlagsAccepted(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-agent")
	out, stderr, code := c.run("quick", "quick-agent", "--agent", "codex", "--profile", "work", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if quickDecode(t, out)["cache"] != "live" {
		t.Fatal("expected live")
	}
	out, _, _ = c.run("quick", "quick-agent", "--cached", "--json")
	if quickDecode(t, out)["cache"] != "empty" {
		t.Fatal("codex/work cache must not satisfy the default key")
	}
	out, _, _ = c.run("quick", "quick-agent", "--cached", "--agent", "codex", "--profile", "work", "--json")
	if quickDecode(t, out)["cache"] != "cached" {
		t.Fatal("codex/work key should hit")
	}
}

func TestQuickJSONReportsSourceMS(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("quick-ms")
	out, _, code := c.run("quick", "quick-ms", "--json")
	if code != 0 {
		t.Fatal(out)
	}
	ms, _ := quickDecode(t, out)["source_ms"].(map[string]any)
	for _, k := range []string{"pinned", "frequent", "saved", "scripts", "context", "cache_read", "total"} {
		if _, ok := ms[k]; !ok {
			t.Errorf("source_ms missing %q: %v", k, ms)
		}
	}
}
