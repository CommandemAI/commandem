package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const dispatchMissionFixtureRef = "alpha@m-1234abcd"

func dispatchMissionCLI(t *testing.T) (*cli, []string) {
	t.Helper()
	c := newCLI(t)
	dir := filepath.Join(c.home, "project")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest := "name = \"alpha\"\nforge = \"none\"\n[[mission]]\nid = \"m-1234abcd\"\ntitle = \"Inspect labels\"\nstatus = \"now\"\n"
	if err := os.WriteFile(filepath.Join(dir, "commandem.toml"), []byte(manifest), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"},
		{"config", "user.name", "fixture"},
		{"config", "user.email", "fixture@users.noreply.github.com"},
		{"config", "commit.gpgsign", "false"},
		{"add", "commandem.toml"},
		{"commit", "-qm", "fixture"},
	} {
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		cmd.Env = append(baseEnv(c.home), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git fixture %v: %v %s", args, err, out)
		}
	}
	fake := c.fakeClaude(`{"type":"result","subtype":"success","result":"AUTOPILOT_DONE","session_id":"dispatch-mission-fixture","total_cost_usd":0}`)
	env := []string{"COMMANDEM_HOME=" + filepath.Join(c.home, "support"), "COMMANDEM_CLAUDE_BIN=" + fake,
		"COMMANDEM_AGENT_MEM_MB=0", "COMMANDEM_NO_DOTENV=1", "COMMANDEM_LANG=en",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
	if out, diag, code := c.runEnv(env, "add", dir); code != 0 {
		t.Fatalf("register fixture: exit=%d stdout=%q stderr=%q", code, out, diag)
	}
	return c, env
}

func dispatchMissionCLIArgs(mode, raw string, execute bool) []string {
	var args []string
	switch mode {
	case "task":
		args = []string{"orchestrate", "alpha", "--task", "inspect one label", "--task", "inspect another label"}
	case "goal":
		args = []string{"orchestrate", "--goal", "add a label", "--projects", "alpha"}
	case "conduct":
		// A simple goal with one target suppresses both decomposition AND
		// integration. --assign also explicitly supplies the intended plan.
		args = []string{"conduct", "add a label", "--projects", "alpha", "--assign", "alpha=add a label"}
	default:
		panic("unknown dispatch fixture mode")
	}
	args = append(args, "--agent", "claude", "--model", "sonnet", "--effort", "low", "--force", "--json", "--read-only", "--fanout", "1", "--max-turns", "1", "--max-budget-usd", "1")
	if raw != "" {
		args = append(args, "--mission", raw)
	}
	if execute {
		args = append(args, "--execute", "--yes")
	}
	return args
}

func requireDispatchMissionCLIRecords(t *testing.T, c *cli, env []string, want int) {
	t.Helper()
	type row struct {
		RunID      string `json:"run_id"`
		Project    string `json:"project"`
		MissionRef string `json:"mission_ref"`
		Phase      string `json:"phase"`
		Reason     string `json:"reason"`
	}
	read := func(receipts bool) []row {
		args := []string{"queue", "--json"}
		if receipts {
			args = append(args, "--receipts")
		}
		out, diag, code := c.runEnv(env, args...)
		var payload struct {
			Runs     []row `json:"runs"`
			Receipts []row `json:"receipts"`
		}
		if err := json.Unmarshal([]byte(out), &payload); code != 0 || err != nil {
			t.Fatalf("records: exit=%d decode=%v stdout=%q stderr=%q", code, err, out, diag)
		}
		if receipts {
			return payload.Receipts
		}
		return payload.Runs
	}
	runs, receipts := read(false), read(true)
	if len(runs) != want || len(receipts) != want {
		t.Fatalf("dispatch records: want %d each; runs=%+v receipts=%+v", want, runs, receipts)
	}
	byID := make(map[string]row, len(runs))
	for _, run := range runs {
		if run.RunID == "" || run.Project != "alpha" || run.MissionRef != dispatchMissionFixtureRef || run.Phase != "done" {
			t.Fatalf("invalid durable Mission run: %+v", run)
		}
		if _, duplicate := byID[run.RunID]; duplicate {
			t.Fatalf("duplicate run: %+v", run)
		}
		byID[run.RunID] = run
	}
	seen := make(map[string]bool, len(receipts))
	for _, receipt := range receipts {
		if receipt.Project != "alpha" || receipt.MissionRef != dispatchMissionFixtureRef || receipt.Reason != "sentinel" || byID[receipt.RunID].RunID == "" || seen[receipt.RunID] {
			t.Fatalf("receipt must match one dispatched Mission run and completed fake turn: %+v", receipt)
		}
		seen[receipt.RunID] = true
	}
}

// Drive the shipped binary with a pinned local fake. A parsed flag alone
// cannot pass: the execute cases require matching durable runs and receipts.
func TestDispatchMissionRefs(t *testing.T) {
	for _, mode := range []string{"task", "goal", "conduct"} {
		t.Run(mode, func(t *testing.T) {
			t.Run("dry_run", func(t *testing.T) {
				for _, tc := range []struct{ name, raw string }{{"canonical", dispatchMissionFixtureRef}, {"legacy", "alpha#1"}, {"without_flag", ""}} {
					t.Run(tc.name, func(t *testing.T) {
						c, env := dispatchMissionCLI(t)
						out, diag, code := c.runEnv(env, dispatchMissionCLIArgs(mode, tc.raw, false)...)
						var plan struct {
							DryRun     bool   `json:"dry_run"`
							MissionRef string `json:"mission_ref"`
						}
						if err := json.Unmarshal([]byte(out), &plan); code != 0 || err != nil || !plan.DryRun {
							t.Fatalf("dry plan: exit=%d decode=%v stdout=%q stderr=%q", code, err, out, diag)
						}
						wantRef := ""
						if tc.raw != "" {
							wantRef = dispatchMissionFixtureRef
						}
						if plan.MissionRef != wantRef {
							t.Fatalf("dry plan mission_ref=%q, want canonical %q; stdout=%q", plan.MissionRef, wantRef, out)
						}
						requireDispatchMissionCLIRecords(t, c, env, 0)
					})
				}
			})
			t.Run("dangling", func(t *testing.T) {
				c, env := dispatchMissionCLI(t)
				out, diag, code := c.runEnv(env, dispatchMissionCLIArgs(mode, "alpha@m-ffffffff", true)...)
				if code != 2 || out != "" || !strings.Contains(diag, "does not resolve") {
					t.Fatalf("dangling Mission: exit=%d stdout=%q stderr=%q", code, out, diag)
				}
				requireDispatchMissionCLIRecords(t, c, env, 0)
			})
			for _, tc := range []struct{ name, raw string }{{"execute_canonical", dispatchMissionFixtureRef}, {"execute_legacy", "alpha#1"}} {
				t.Run(tc.name, func(t *testing.T) {
					c, env := dispatchMissionCLI(t)
					out, diag, code := c.runEnv(env, dispatchMissionCLIArgs(mode, tc.raw, true)...)
					if code != 0 || !json.Valid([]byte(out)) {
						t.Fatalf("fake execute: exit=%d stdout=%q stderr=%q", code, out, diag)
					}
					want := 1
					if mode == "task" {
						want = 2
					}
					requireDispatchMissionCLIRecords(t, c, env, want)
				})
			}
		})
	}
}
