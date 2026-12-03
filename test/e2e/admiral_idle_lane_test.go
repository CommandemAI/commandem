package e2e

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// The Lookout names an idle lane whose project has ready work, outside any
// squadron (Mission m-a7a462a7). Controls: a recently active lane, and a
// project whose only open task is an owner step.
func TestAdmiralIdleLaneReadyWorkRealBinary(t *testing.T) {
	c := newCLI(t)
	state := filepath.Join(c.home, "idle-lane-support")
	slotDir := t.TempDir()
	t.Setenv(buildslot.EnvSlotSupportDir, slotDir)
	env := []string{"COMMANDEM_SUPPORT_DIR=" + state, buildslot.EnvSlotSupportDir + "=" + slotDir, "COMMANDEM_BUILD_SLOTS=1"}
	repo := c.gitRepo("idle-fixture")
	manifest := func(task string) string {
		return "name = \"idle-fixture\"\n[[mission]]\nid = \"m-12345678\"\ntitle = \"Ship it\"\nstatus = \"now\"\n[[mission.task]]\nid = \"t-12345678\"\ntitle = \"" + task + "\"\n" + "[[mission.task]]\nid = \"t-87654321\"\ntitle = \"owner thing\"\nstate = \"ask\"\n"
	}
	writeF(t, filepath.Join(repo, "commandem.toml"), manifest("write the fix"))
	if _, stderr, code := c.runEnv(env, "add", repo); code != 0 {
		t.Fatalf("add: %d %s", code, stderr)
	}
	const session = "fde24cdc-55af-41c0-889b-480ad0c03891"
	const address = "claude@" + session
	pid := os.Getpid()
	birth := agents.ProcLstart(pid)
	if birth == "" {
		t.Fatal("cannot establish the fixture process birth")
	}
	lane := func(ago time.Duration) {
		raw, _ := json.Marshal([]map[string]any{{
			"pid": pid, "lstart": birth, "project": "idle-fixture", "agent": "claude",
			"session_id": session, "address": address,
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
	t.Run("exact session holds or waits for a slot", func(t *testing.T) {
		one := func() int { return 1 }
		other, err := buildslot.AcquireWith(t.Context(), buildslot.Request{N: one, Label: "fixture", Session: "unrelated-session"})
		if err != nil {
			t.Fatal(err)
		}
		defer other.Release()
		if ev := fires(); ev == "" {
			t.Fatal("an unrelated holder suppressed the idle lane")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		waiting, result, done := make(chan struct{}, 1), make(chan error, 1), make(chan struct{})
		defer func() { cancel(); <-done }()
		go func() {
			defer close(done)
			held, err := buildslot.AcquireWith(ctx, buildslot.Request{N: one, Label: "fixture", Session: session,
				OnWait: func([]buildslot.SlotState, int) {
					select {
					case waiting <- struct{}{}:
					default:
					}
				}})
			result <- err
			if err == nil {
				defer held.Release()
				<-ctx.Done()
			}
		}()
		select {
		case <-waiting:
		case <-ctx.Done():
			t.Fatal("fixture session did not queue for the slot")
		}
		if ev := fires(); ev != "" {
			t.Errorf("lane waiting for a slot fired: %q", ev)
		}
		other.Release()
		if err := <-result; err != nil {
			t.Fatal(err)
		}
		if ev := fires(); ev != "" {
			t.Errorf("lane holding a slot fired: %q", ev)
		}
		cancel()
		<-done
		if ev := fires(); ev == "" {
			t.Fatal("released slot suppressed the idle lane")
		}
	})
	board := squadron.New("Idle lane test board", "idle-fixture", time.Now())
	store := squadron.OpenAt(filepath.Join(state, "squadrons"))
	if err := store.Create(board); err != nil {
		t.Fatal(err)
	}
	startChild := func(thread, toolID string) *squadron.SubagentEnroller {
		t.Helper()
		enroller := &squadron.SubagentEnroller{
			Store: store, Project: "idle-fixture", SessionID: func() string { return thread },
			Parent: func() (string, string) { return "idle-fixture|parent", address },
		}
		if err := enroller.Apply(squadron.SubagentEvent{Kind: squadron.SubagentStart, ToolUseID: toolID}, time.Now()); err != nil {
			t.Fatal(err)
		}
		saved, err := store.Load(board.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range saved.Members {
			if m.RunID == toolID && m.SubagentKey != "" && m.InProcess && m.Status == squadron.StatusRunning {
				return enroller
			}
		}
		t.Fatalf("child %s did not enroll as running", toolID)
		return nil
	}
	startChild("different-thread", "toolu_unrelated")
	if ev := fires(); ev == "" {
		t.Fatal("an unrelated running child suppressed the idle lane")
	}
	child := startChild(session, "toolu_current")
	if ev := fires(); ev != "" {
		t.Fatalf("lane waiting on a running child fired: %q", ev)
	}
	if err := child.Apply(squadron.SubagentEvent{Kind: squadron.SubagentNotify, ToolUseID: "toolu_current", Status: "completed"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if ev := fires(); ev == "" {
		t.Fatal("completed child suppressed the idle lane")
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
	t.Run("Mission dependencies", testAdmiralIdleLaneWaitsForMissionDependencies)
}
