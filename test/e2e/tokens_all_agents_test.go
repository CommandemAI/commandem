package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTokensAllAgents drives the real binary over a seeded Codex archive in a
// temp HOME: the frozen legacy keys stay, `all_agents` appears only on request,
// a workbench-style cwd (a linked git worktree) lands on its base project, an
// unowned cwd is reported unattributed, and --cache-only never reads.
func TestTokensAllAgents(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	alpha := c.gitRepo("alpha")
	// A real linked worktree of alpha (what a workbench is on disk).
	lane := filepath.Join(c.home, "Code", "worktrees", "alpha-lane")
	if out, err := runGit(alpha, "worktree", "add", "-q", "-b", "agent/lane", lane); err != nil {
		t.Fatalf("worktree add: %v\n%s", err, out)
	}
	line := func(ord int, ti, to, li, lo int) string {
		return fmt.Sprintf(`{"timestamp":"2026-11-01T0%d:00:00.000Z","ordinal":%d,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":%d,"cached_input_tokens":0,"output_tokens":%d,"total_tokens":%d},"last_token_usage":{"input_tokens":%d,"cached_input_tokens":0,"output_tokens":%d,"total_tokens":%d}}}}`+"\n",
			ord, ord, ti, to, ti+to, li, lo, li+lo)
	}
	meta := func(id, cwd string) string {
		return fmt.Sprintf(`{"timestamp":"2026-11-01T00:00:00.000Z","ordinal":0,"type":"session_meta","payload":{"id":%q,"cwd":%q}}`+"\n", id, cwd)
	}
	dir := filepath.Join(c.home, ".codex", "sessions", "2026", "11", "01")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeF(t, filepath.Join(dir, "rollout-a.jsonl"), meta("a", alpha)+line(1, 100, 10, 100, 10)+line(2, 250, 20, 150, 10)) // 270
	writeF(t, filepath.Join(dir, "rollout-b.jsonl"), meta("b", lane)+line(1, 40, 10, 40, 10))                              // 50, via git common dir
	writeF(t, filepath.Join(dir, "rollout-c.jsonl"), meta("c", "/nowhere/else")+line(1, 7, 3, 7, 3))                       // 10, unattributed

	out, stderr, code := c.run("tokens", "alpha", "--json")
	if code != 0 {
		t.Fatalf("tokens --json exit %d: %s", code, stderr)
	}
	var plain map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &plain); err != nil {
		t.Fatal(err)
	}
	if _, ok := plain["all_agents"]; ok {
		t.Fatalf("all_agents must be absent without --all-agents: frozen shape changed")
	}
	for _, k := range []string{"by_project", "total", "providers", "archive_analysis"} {
		if _, ok := plain[k]; !ok {
			t.Errorf("legacy key %q missing", k)
		}
	}

	out, stderr, code = c.run("tokens", "alpha", "--all-agents", "--json")
	if code != 0 {
		t.Fatalf("tokens --all-agents exit %d: %s", code, stderr)
	}
	var rep struct {
		AllAgents struct {
			Scope string `json:"scope"`
			Total struct {
				Tokens int64 `json:"tokens"`
			} `json:"total"`
			ByAgent []struct {
				Provider     string   `json:"provider"`
				Profile      string   `json:"profile"`
				Tokens       int64    `json:"tokens"`
				EstCostUSD   *float64 `json:"est_cost_usd"`
				CostEvidence string   `json:"cost_evidence"`
			} `json:"by_agent"`
			Unattributed struct {
				Tokens int64 `json:"tokens"`
			} `json:"unattributed"`
			Coverage []struct {
				Provider string `json:"provider"`
				Evidence string `json:"evidence"`
			} `json:"coverage"`
			Evidence string `json:"evidence"`
		} `json:"all_agents"`
	}
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	a := rep.AllAgents
	if a.Scope != "alpha" || a.Total.Tokens != 320 {
		t.Errorf("scope %q total %d, want alpha 320 (270 + 50 via the linked worktree)", a.Scope, a.Total.Tokens)
	}
	if a.Unattributed.Tokens != 10 {
		t.Errorf("unattributed = %d, want 10", a.Unattributed.Tokens)
	}
	if len(a.ByAgent) != 1 || a.ByAgent[0].Provider != "codex" || a.ByAgent[0].Profile != "default" ||
		a.ByAgent[0].EstCostUSD != nil || a.ByAgent[0].CostEvidence != "unknown" {
		t.Errorf("by_agent = %+v, want one codex@default row with unknown cost", a.ByAgent)
	}
	notRead := false
	for _, cv := range a.Coverage {
		if cv.Evidence == "not_read" {
			notRead = true
		}
	}
	if !notRead || a.Evidence != "partial" {
		t.Errorf("coverage = %+v evidence %q, want not_read agents and partial", a.Coverage, a.Evidence)
	}

	// Cache-only on a warm cache returns the same number without opening a transcript.
	out, _, code = c.run("tokens", "alpha", "--all-agents", "--cache-only", "--json")
	if code != 0 || !strings.Contains(out, `"cache_only": true`) {
		t.Errorf("cache-only exit %d:\n%s", code, out)
	}
	if !strings.Contains(out, "legacy transcript analysis skipped under --cache-only") {
		t.Errorf("cache-only must skip and disclose the legacy transcript read:\n%s", out)
	}
	// And --cache-only alone is a usage error.
	if _, _, code = c.run("tokens", "alpha", "--cache-only"); code != 2 {
		t.Errorf("--cache-only without --all-agents exit = %d, want 2", code)
	}
	if _, err := os.Stat(supportPath(c.home, "cache", "tokenarchive")); err != nil {
		t.Errorf("cache dir not created under the temp support dir: %v", err)
	}
}

func runGit(dir string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	return string(out), err
}
