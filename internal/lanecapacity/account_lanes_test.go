package lanecapacity

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/usagefleet"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func TestCapacityLaneHelperProcess(t *testing.T) {
	if os.Getenv("CAPACITY_LANE_FIXTURE") != "1" {
		return
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

func TestCapacityCountsThreeVerifiedLiveAccountLanes(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	now := time.Now().UTC()
	rows := []map[string]any{}
	for i := 0; i < 3; i++ {
		child := exec.Command(os.Args[0], "-test.run=^TestCapacityLaneHelperProcess$")
		child.Env = append(os.Environ(), "CAPACITY_LANE_FIXTURE=1")
		input, err := child.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = input.Close(); _ = child.Wait() })
		birth := workbench.ProcessStart(child.Process.Pid)
		if birth == "" {
			t.Fatal("fixture process birth unavailable")
		}
		rows = append(rows, map[string]any{"pid": child.Process.Pid, "lstart": birth, "agent": "codex", "account": "fixture", "state": "idle", "session_id": string(rune('a' + i)), "last_turn_end": now.Add(-time.Hour).Format(time.RFC3339)})
	}
	rows = append(rows, map[string]any{"pid": os.Getpid(), "lstart": "wrong-birth", "agent": "codex", "account": "fixture", "state": "busy"})
	rows = append(rows, map[string]any{"pid": os.Getpid(), "lstart": workbench.ProcessStart(os.Getpid()), "agent": "codex", "state": "busy"})
	// A duplicate row is not another lane or an inferred helper.
	rows = append(rows, rows[0])
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "chat_processes.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	weekly, short := 20., 20.
	report := Read(context.Background(), root, root, 2, 0, []usagefleet.Row{
		{Provider: "codex", Account: "fixture", Kind: "subscription", Window: "7d", UsedPct: &weekly, AsOf: now.Format(time.RFC3339)},
		{Provider: "codex", Account: "fixture", Kind: "subscription", Window: "5h", UsedPct: &short, AsOf: now.Format(time.RFC3339), ResetsAt: now.Add(time.Hour).Format(time.RFC3339)},
	}, now)
	data, err := json.Marshal(report.Accounts)
	if err != nil {
		t.Fatal(err)
	}
	var accounts []map[string]any
	if err := json.Unmarshal(data, &accounts); err != nil {
		t.Fatal(err)
	}
	if len(accounts) != 1 || accounts[0]["live_lanes"] != float64(3) {
		t.Fatalf("three verified idle processes must count once each: %s", data)
	}
	if accounts[0]["helpers_coverage"] != "unknown" {
		t.Fatalf("helper coverage must not be guessed: %s", data)
	}
}

func TestAccountLaneCountsPreserveUnknownAndCanonicalBinding(t *testing.T) {
	source := chatlanes.Snapshot{SourceStatus: chatlanes.SourceAvailable}
	pid := int64(1234)
	birth, agent, account := "fixture-birth", "acp:copilot", "fixture"
	source.Lanes = []chatlanes.Entry{{PID: &pid, Lstart: &birth, Agent: &agent, Account: &account, State: chatlanes.StateIdle}}
	rows := accountLaneCounts([]Account{{Provider: "copilot", Account: account}}, source, func(p int, b string) bool { return p == 1234 && b == birth })
	if len(rows) != 1 || rows[0].LiveLanes == nil || *rows[0].LiveLanes != 1 {
		t.Fatalf("canonical account binding lost: %+v", rows)
	}
	rows = accountLaneCounts(rows, chatlanes.Snapshot{SourceStatus: chatlanes.SourceMissing}, nil)
	if rows[0].LiveLanes != nil || rows[0].LiveLaneCoverage != chatlanes.SourceMissing {
		t.Fatalf("missing source must not become zero: %+v", rows)
	}
}
