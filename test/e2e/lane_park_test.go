package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/buildslot"
)

// lane-park (Mission m-60357b43): a parked idle lane gives the Lookout no
// wake, clearing it restores the wake, and set/clear are refused unattended.
func TestLanePark(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "park-support")
	slotDir := t.TempDir()
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state, buildslot.EnvSlotSupportDir + "=" + slotDir, "COMMANDEM_BUILD_SLOTS=1"}
	repo := c.gitRepo("park-fixture")
	writeF(t, filepath.Join(repo, "commandem.toml"),
		"name = \"park-fixture\"\n[[mission]]\nid = \"m-12345678\"\ntitle = \"Ship it\"\nstatus = \"now\"\n[[mission.task]]\nid = \"t-12345678\"\ntitle = \"write the fix\"\n")
	if _, stderr, code := c.runEnv(env, "add", repo); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	const session = "fde24cdc-55af-41c0-889b-480ad0c03892"
	const address = "claude@" + session
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	raw, _ := json.Marshal([]map[string]any{{
		"pid": pid, "lstart": birth, "project": "park-fixture", "agent": "claude",
		"session_id": session, "address": address,
		"state": "idle", "last_turn_end": time.Now().UTC().Add(-30 * time.Minute).Format(time.RFC3339),
	}})
	announceLanesBinaryWrite(t, filepath.Join(state, "chat_processes.json"), string(raw))
	fires := func() bool {
		t.Helper()
		out, stderr, code := c.runEnv(env, "admiral", "status", "--json")
		if code != 0 {
			t.Fatalf("admiral status exit %d: %s", code, stderr)
		}
		var v struct {
			Admiral struct {
				Escalations []struct{ Trigger string } `json:"escalations"`
			} `json:"admiral"`
		}
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			t.Fatal(err)
		}
		for _, e := range v.Admiral.Escalations {
			if e.Trigger == "idle_lane_ready_work" {
				return true
			}
		}
		return false
	}
	if !fires() {
		t.Fatal("control: an unparked idle lane with ready work must wake")
	}
	until := time.Now().Add(2 * time.Hour).UTC().Format(time.RFC3339)
	agentEnv := append([]string{"COMMANDEM_AGENT_RUN=1"}, env...)
	if _, stderr, code := c.runEnv(agentEnv, "lane-park", "set", address, "--until", until, "--reason", "x"); code == 0 || !strings.Contains(stderr, "unattended") {
		t.Fatalf("set must be refused in an agent run: %d %s", code, stderr)
	}
	if _, stderr, code := c.runEnv(env, "lane-park", "set", address, "--reason", "no end"); code == 0 {
		t.Fatalf("a park with no end must be refused: %s", stderr)
	}
	out, stderr, code := c.runEnv(env, "lane-park", "set", address, "--until", until, "--reason", "waiting on the release build", "--by", "coordinator", "--json")
	if code != 0 || !strings.Contains(out, `"lane_park"`) {
		t.Fatalf("set: %d %s %s", code, out, stderr)
	}
	if fires() {
		t.Fatal("a parked idle lane must give no wake")
	}
	if out, _, code := c.runEnv(env, "lane-park", "ls", "--json"); code != 0 || !strings.Contains(out, `"lane_parks"`) || !strings.Contains(out, address) {
		t.Fatalf("ls: %d %s", code, out)
	}
	if _, stderr, code := c.runEnv(agentEnv, "lane-park", "clear", address); code == 0 {
		t.Fatalf("clear must be refused in an agent run: %s", stderr)
	}
	if _, stderr, code := c.runEnv(env, "lane-park", "clear", address); code != 0 {
		t.Fatalf("clear: %d %s", code, stderr)
	}
	if !fires() {
		t.Fatal("an unparked lane must wake again")
	}
}
