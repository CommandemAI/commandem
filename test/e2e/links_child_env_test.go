package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func (c *cli) envRecordingClaude(out string) string {
	c.t.Helper()
	bin := filepath.Join(c.home, "fake-claude-env")
	script := "#!/bin/sh\nprintf '%s\\n' \"$COMMANDEM_RUN_ID\" >> '" + out + "'\n" +
		"sleep 1\n" +
		"printf '%s\\n' '{\"type\":\"result\",\"subtype\":\"success\",\"result\":\"AUTOPILOT_DONE\",\"session_id\":\"s\",\"total_cost_usd\":0}'\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		c.t.Fatal(err)
	}
	return bin
}

func seenRunIDs(t *testing.T, path string) []string {
	t.Helper()
	b, _ := os.ReadFile(path)
	var ids []string
	for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
		if l != "" {
			ids = append(ids, l)
		}
	}
	sort.Strings(ids)
	return ids
}

// The agent child sees its OWN run id as COMMANDEM_RUN_ID.
func TestChildSeesItsOwnRunID(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("childenv")
	seen := filepath.Join(c.home, "seen")
	bin := c.envRecordingClaude(seen)
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_RUN_ID=stale-inherited"},
		"autopilot", "childenv", "say done", "--yes", "--force", "--max-turns", "1"); code != 0 {
		t.Fatalf("autopilot: %d %s", code, stderr)
	}
	ids := seenRunIDs(t, seen)
	runs := c.queueRuns()
	if len(ids) != 1 || len(runs) != 1 || ids[0] != runs[0].RunID {
		t.Fatalf("child saw %v, queue run is %+v", ids, runs)
	}
}

// Two workers in ONE process must see two different ids. This is the control
// that fails if anyone "simplifies" the ctx plumbing to os.Setenv.
func TestFanoutChildrenSeeDifferentRunIDs(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("fanenv")
	seen := filepath.Join(c.home, "seen")
	bin := c.envRecordingClaude(seen)
	if _, stderr, code := c.runEnv([]string{"COMMANDEM_CLAUDE_BIN=" + bin, "COMMANDEM_AGENT_MEM_MB=0"},
		"orchestrate", "fanenv", "--task", "one", "--task", "two", "--execute", "--yes", "--force", "--fanout", "2", "--json"); code != 0 {
		t.Fatalf("orchestrate: %d %s", code, stderr)
	}
	ids := seenRunIDs(t, seen)
	if len(ids) != 2 || ids[0] == ids[1] || ids[0] == "" {
		t.Fatalf("two workers must see two distinct run ids, saw %v", ids)
	}
	out, _, _ := c.run("queue", "--json")
	var payload struct {
		Runs []struct {
			RunID string `json:"run_id"`
		} `json:"runs"`
	}
	_ = json.Unmarshal([]byte(out), &payload)
	have := map[string]bool{}
	for _, r := range payload.Runs {
		have[r.RunID] = true
	}
	for _, id := range ids {
		if !have[id] {
			t.Errorf("child run id %q matches no queue run %v", id, have)
		}
	}
}
