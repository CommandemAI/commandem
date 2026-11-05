package projectdashboard

import (
	"context"
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCollectCallerOwnedLaneRequiresBothProcessGenerations(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	paths := Paths{filepath.Join(root, "snapshot"), filepath.Join(root, "lanes"), filepath.Join(root, "runs"), filepath.Join(root, "receipts")}
	owner, child := os.Getppid(), os.Getpid()
	ownerBirth := agents.ProcLstart(owner)
	childBirth := agents.ProcLstart(child)
	if ownerBirth == "" || childBirth == "" {
		t.Fatal("owned process observation unavailable")
	}
	type probe struct {
		name                          string
		owner                         int
		ownerBirth, childBirth, state string
		confirmed                     bool
	}
	cases := []probe{{"owned idle", owner, ownerBirth, childBirth, "idle", true}, {"owned busy", owner, ownerBirth, childBirth, "busy", true}, {"other owner", child, childBirth, childBirth, "idle", false}, {"reused owner", owner, "wrong", childBirth, "idle", false}, {"reused child", owner, ownerBirth, "wrong", "busy", false}, {"missing owner birth", owner, "", childBirth, "idle", false}}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			row := map[string]any{"pid": child, "lstart": c.childBirth, "ownerPid": c.owner, "ownerLstart": c.ownerBirth, "project": "P", "agent": "codex", "address": "codex@fixture", "state": c.state, "last_turn_end": "2026-11-05T11:00:00Z"}
			data, _ := json.Marshal([]any{row})
			if err := os.WriteFile(paths.Lanes, data, 0600); err != nil {
				t.Fatal(err)
			}
			d := Collect(context.Background(), registry.ProjectConfig{Name: "P", WorkingDir: root}, paths, time.Now())
			if len(d.Tracker.Rows) != 1 {
				t.Fatalf("tracker row not delivered: %d", len(d.Tracker.Rows))
			}
			wire, _ := json.Marshal(d.Tracker.Rows[0])
			var got map[string]any
			_ = json.Unmarshal(wire, &got)
			confirmed, _ := got["app_owned_state"].(bool)
			if confirmed != c.confirmed {
				t.Errorf("app owned observation=%v want=%v", confirmed, c.confirmed)
			}
			if c.confirmed && got["last_turn_end"] != "2026-11-05T11:00:00Z" {
				t.Error("last turn observation missing")
			}
			if d.Tracker.Rows[0].LiveVerified {
				t.Error("app observation must not become run worker verification")
			}
			after, _ := os.ReadFile(paths.Lanes)
			if string(after) != string(data) {
				t.Error("collector mutated its ledger")
			}
		})
	}
}

func TestCollectObservesAnotherLiveAppOwnerWithoutRebindingIt(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	child := exec.Command("/bin/cat")
	input, err := child.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = child.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close(); _ = child.Wait() }()
	owner := os.Getpid()
	pid := child.Process.Pid
	ownerBirth := agents.ProcLstart(owner)
	birth := agents.ProcLstart(pid)
	if ownerBirth == "" || birth == "" {
		t.Fatal("owned child observation unavailable")
	}
	paths := Paths{filepath.Join(root, "snapshot"), filepath.Join(root, "lanes"), filepath.Join(root, "runs"), filepath.Join(root, "receipts")}
	row := map[string]any{"pid": pid, "lstart": birth, "ownerPid": owner, "ownerLstart": ownerBirth, "project": "P", "agent": "codex", "address": "codex@fixture", "state": "idle"}
	data, _ := json.Marshal([]any{row})
	if err = os.WriteFile(paths.Lanes, data, 0600); err != nil {
		t.Fatal(err)
	}
	d := Collect(context.Background(), registry.ProjectConfig{Name: "P", WorkingDir: root}, paths, time.Now())
	wire, _ := json.Marshal(d.Tracker.Rows)
	var rows []map[string]any
	_ = json.Unmarshal(wire, &rows)
	if len(rows) != 1 || rows[0]["app_owned_state"] != true {
		t.Fatal("a different live owner with matching child ancestry must remain observable")
	}
}
