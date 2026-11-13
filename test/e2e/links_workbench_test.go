package e2e

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

// A run on a workbench lane records the BASE project that owns the Missions
// and the lane itself, decided from git (not from the name alone).
func TestWorkbenchRunCarriesBaseProject(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("wbbase")
	if _, stderr, code := c.run("workbench", "new", "claude-1", "wbbase"); code != 0 {
		t.Fatalf("workbench new: %d %s", code, stderr)
	}
	if _, stderr, code := c.run("enqueue", "wbbase-claude-1", "inspect the thing"); code != 0 {
		t.Fatalf("enqueue: %d %s", code, stderr)
	}
	out, stderr, code := c.run("queue", "--json")
	if code != 0 {
		t.Fatalf("queue: %d %s", code, stderr)
	}
	var payload struct {
		Runs []struct {
			Project     string `json:"project"`
			BaseProject string `json:"base_project"`
			Worktree    string `json:"worktree"`
			BaseBasis   string `json:"base_basis"`
			StartCommit string `json:"start_commit"`
		} `json:"runs"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	for _, r := range payload.Runs {
		if r.Project == "wbbase-claude-1" {
			if r.BaseProject != "wbbase" || r.Worktree != "wbbase-claude-1" || r.BaseBasis != "git" || r.StartCommit == "" {
				t.Fatalf("lane run links wrong: %+v", r)
			}
			return
		}
	}
	t.Fatalf("no run for the lane in %s", out)
}

// start_commit is the commit the run's worktree was cut from.
func TestAutopilotWorktreeRunRecordsStartCommit(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("startc")
	head, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	bin := c.fakeClaude(`{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"s","total_cost_usd":0}`)
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
		"autopilot", "startc", "say done", "--yes", "--force", "--worktree", "--max-turns", "1"); code != 0 {
		t.Fatalf("autopilot: %d %s", code, stderr)
	}
	out, _, _ := c.run("queue", "--json")
	var payload struct {
		Runs []struct {
			Project     string `json:"project"`
			StartCommit string `json:"start_commit"`
		} `json:"runs"`
	}
	_ = json.Unmarshal([]byte(out), &payload)
	for _, r := range payload.Runs {
		if r.Project == "startc" {
			if r.StartCommit != strings.TrimSpace(string(head)) {
				t.Fatalf("start_commit %q != worktree base %q", r.StartCommit, head)
			}
			return
		}
	}
	t.Fatalf("no run recorded: %s", out)
}
