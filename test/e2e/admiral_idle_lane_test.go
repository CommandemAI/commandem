package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// The Lookout names an idle lane whose project has ready work, outside any
// squadron (Mission m-a7a462a7). Controls: a recently active lane, and a
// project whose only open task is an owner step.
func TestAdmiralIdleLaneReadyWorkRealBinary(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "idle-lane-support")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state}
	repo := c.gitRepo("idle-fixture")
	manifest := func(task string) string {
		return "name = \"idle-fixture\"\n[[mission]]\nid = \"m-12345678\"\ntitle = \"Ship it\"\nstatus = \"now\"\n[[mission.task]]\nid = \"t-12345678\"\ntitle = \"" + task + "\"\n" + "[[mission.task]]\nid = \"t-87654321\"\ntitle = \"owner thing\"\nstate = \"ask\"\n"
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), manifest("write the fix"))
	if _, stderr, code := c.runEnv(env, "add", repo); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Fatal("cannot establish the fixture process birth")
	}
	lane := func(ago time.Duration) {
		raw, _ := json.Marshal([]map[string]any{{
			"pid": pid, "lstart": birth, "project": "idle-fixture", "agent": "claude",
			"session_id": "fde24cdc-55af-41c0-889b-480ad0c03891", "address": "claude@fde24cdc-55af-41c0-889b-480ad0c03891",
			"state": "idle", "last_turn_end": time.Now().UTC().Add(-ago).Format(time.RFC3339),
		}})
		announceLanesBinaryWrite(t, filepath.Join(state, "chat_processes.json"), string(raw))
	}
	fires := func() string {
		t.Helper()
		out, stderr, code := c.runEnv(env, "admiral", "status", "--json")
		if code != 0 {
			t.Fatalf("admiral status exit %d: %s", code, stderr)
		}
		var v struct {
			Admiral struct {
				Escalations []struct{ Trigger, Evidence string } `json:"escalations"`
			} `json:"admiral"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		for _, e := range v.Admiral.Escalations {
			if e.Trigger == "idle_lane_ready_work" {
				return e.Evidence
			}
		}
		return ""
	}
	lane(30 * time.Minute)
	if ev := fires(); !strings.Contains(ev, "write the fix") || !strings.Contains(ev, "t-12345678") ||
		strings.Contains(ev, "owner thing") || strings.Contains(ev, "t-87654321") {
		t.Fatalf("idle lane with ready work did not fire on the ready task: %q", ev)
	}
	lane(2 * time.Minute)
	if ev := fires(); ev != "" {
		t.Fatalf("lane idle under the threshold fired: %q", ev)
	}
	lane(30 * time.Minute)
	writeF(t, filepath.Join(repo, "commandem.toml"), "name = \"idle-fixture\"\n[[mission]]\nid = \"m-12345678\"\ntitle = \"Ship it\"\nstatus = \"now\"\n[[mission.task]]\ntitle = \"owner thing\"\nstate = \"ask\"\n")
	if ev := fires(); ev != "" {
		t.Fatalf("drained queue (owner step only) fired: %q", ev)
	}
	future := strings.Replace(manifest("wait for planned start"), "status = \"now\"\n", "status = \"now\"\nplanned_start = \"2100-01-01\"\n", 1)
	writeF(t, filepath.Join(repo, "commandem.toml"), future)
	if ev := fires(); ev != "" {
		t.Fatalf("future-planned queue and owner step fired: %q", ev)
	}
}
