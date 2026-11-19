package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestAutopilotUnmetGoalHasFailureExitAndRunState(t *testing.T) {
	for _, tc := range []struct {
		name, text, reason string
		extra              []string
		cost               float64
		stop               bool
		code               int
	}{
		{name: "turn cap", text: "working", reason: "max-turns", code: 4},
		{name: "budget", text: "working", reason: "budget", cost: .02, extra: []string{"--max-budget-usd", "0.01"}, code: 3},
		{name: "verify exhausted", text: "AUTOPILOT_DONE", reason: "max-turns", extra: []string{"--verify", "false"}, code: 5},
		{name: "blocked", text: "Need a human.\nAUTOPILOT_BLOCKED", reason: "blocked", code: 6},
		{name: "kill", text: "working", reason: "stopped", stop: true, extra: []string{"--max-turns", "1"}, code: 130},
		{name: "sentinel success", text: "AUTOPILOT_DONE", reason: "sentinel", code: 0},
		{name: "verified success", text: "AUTOPILOT_DONE", reason: "verified", extra: []string{"--verify", "true"}, code: 0},
		{name: "until success", text: "working", reason: "until", extra: []string{"--until", "true"}, code: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			roleFixture(t, "")
			t.Setenv("COMMANDEM_EGRESS_SANDBOX", "")
			t.Setenv("COMMANDEM_SANDBOX_WRITABLE", "")
			t.Setenv("COMMANDEM_AGENT_MEM_MB", "0")
			binDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(binDir, "ps"), []byte("#!/bin/sh\nprintf 'fixture-process-start\\n'\n"), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
			line, err := json.Marshal(map[string]any{"type": "result", "subtype": "success", "result": tc.text, "session_id": "fixture-stop-session", "total_cost_usd": tc.cost})
			if err != nil {
				t.Fatal(err)
			}
			script := "#!/bin/sh\n"
			if tc.stop {
				script += "touch '" + support.Path("agents.runner.stop") + "'\n"
			}
			script += "printf '%s\\n' '" + string(line) + "'\n"
			bin := filepath.Join(binDir, "provider")
			if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
			args := append([]string{"autopilot", "role-fixture", "implement bounded task", "--yes", "--force", "--seed=false", "--max-turns", "1"}, tc.extra...)
			code, out, diag := roleVerb(t, args...)
			if code != tc.code {
				t.Errorf("exit=%d want=%d: %s %s", code, tc.code, out, diag)
			}
			receipts, err := agents.RecentReceipts(1)
			if err != nil || len(receipts) != 1 {
				t.Fatalf("receipt count=%d error=%v", len(receipts), err)
			}
			if receipts[0].Reason != tc.reason {
				t.Fatalf("reason=%s want=%s", receipts[0].Reason, tc.reason)
			}
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := store.GetRun(receipts[0].RunID)
			if run == nil {
				t.Fatal("missing run")
			}
			want := agents.Done
			if tc.code != 0 {
				want = agents.Failed
			}
			if run.Phase != want {
				t.Errorf("persisted phase=%s want=%s", run.Phase, want)
			}
			state := store.Get("role-fixture")
			wantState := agents.Executed
			if tc.code != 0 {
				wantState = agents.Failed
			}
			if state == nil || state.Phase != wantState {
				t.Errorf("project state=%+v want phase=%s", state, wantState)
			}
		})
	}
}
