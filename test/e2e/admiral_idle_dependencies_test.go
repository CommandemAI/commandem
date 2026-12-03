package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Lookout must distinguish a pending task from a task whose Mission can start.
func testAdmiralIdleLaneWaitsForMissionDependencies(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "dependency-wake-support")
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state}
	work := c.gitRepo("wake-dependent")
	foundation := c.gitRepo("wake-foundation")
	writeFoundation := func(status string) {
		t.Helper()
		writeF(t, filepath.Join(foundation, "commandem.toml"), fmt.Sprintf(`name = "wake-foundation"
[[mission]]
id = "m-12345678"
title = "Foundation"
status = %q
`, status))
	}
	writeWork := func(refs string) {
		t.Helper()
		writeF(t, filepath.Join(work, "commandem.toml"), fmt.Sprintf(`name = "wake-dependent"
[[mission]]
id = "m-00110011"
title = "Dependent Mission"
status = "now"
depends_on = [%s]
[[mission.task]]
id = "t-34567890"
title = "implement the adapter"
`, refs))
	}
	writeFoundation("later")
	writeWork(`"wake-foundation@m-12345678"`)
	for _, repo := range []string{work, foundation} {
		if _, stderr, code := c.runEnv(env, "add", repo); code != 0 {
			t.Fatalf("add: %d %s", code, stderr)
		}
	}
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Fatal("cannot establish the fixture process birth")
	}
	ledger, err := json.Marshal([]map[string]any{{
		"pid": pid, "lstart": birth, "project": "wake-dependent", "agent": "claude",
		"session_id": "fde24cdc-55af-41c0-889b-480ad0c03891",
		"address":    "claude@fde24cdc-55af-41c0-889b-480ad0c03891",
		"state":      "idle", "last_turn_end": time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339),
	}})
	if err != nil {
		t.Fatal(err)
	}
	announceLanesBinaryWrite(t, filepath.Join(state, "chat_processes.json"), string(ledger))
	wakeEvidence := func(t *testing.T) string {
		t.Helper()
		out, stderr, code := c.runEnv(env, "admiral", "status", "--json")
		if code != 0 {
			t.Fatalf("admiral status exit %d: %s", code, stderr)
		}
		var status struct {
			Admiral struct {
				Escalations []struct{ Trigger, Evidence string } `json:"escalations"`
			} `json:"admiral"`
		}
		if err := json.Unmarshal([]byte(out), &status); err != nil {
			t.Fatal(err)
		}
		for _, escalation := range status.Admiral.Escalations {
			if escalation.Trigger == "idle_lane_ready_work" {
				return escalation.Evidence
			}
		}
		return ""
	}
	for _, tc := range []struct {
		name, refs, foundation string
		want                   bool
	}{
		{"unfinished", `"wake-foundation@m-12345678"`, "later", false},
		{"finished", `"wake-foundation@m-12345678"`, "done", true},
		{"legacy-finished", `"wake-foundation#1"`, "done", true},
		{"missing-target", `"wake-foundation@m-00000000"`, "done", false},
		{"mixed", `"wake-foundation@m-12345678", "unregistered@m-abcdef01"`, "done", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeFoundation(tc.foundation)
			writeWork(tc.refs)
			got := wakeEvidence(t)
			if (!tc.want && got != "") || (tc.want && (!strings.Contains(got, "implement the adapter") || !strings.Contains(got, "t-34567890"))) {
				t.Fatalf("dependent wake = %q, want ready = %t", got, tc.want)
			}
		})
	}
}
