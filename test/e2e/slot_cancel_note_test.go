//go:build darwin

package e2e

// Mission m-625f8d30: a lane that started a detached slot job is told when the
// job is canceled before it ever ran. Trigger: `slot cancel` removes a queued
// launchd job, so no waiter process exists to stage the exit note, and the
// starting lane kept waiting for a result that could not come.

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestSlotCancelOfAQueuedDetachedJobNotifiesTheStartingLane(t *testing.T) {
	l := newSlotLab(t)
	release := l.fill()
	defer release()
	const (
		project = "Slot cancel note fixture"
		addr    = "codex@33333333-3333-4333-8333-333333333333"
		label   = "cancel-note-control"
	)
	pid := os.Getpid()
	ps := exec.Command("/bin/ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	ps.Env = []string{"LC_ALL=C"}
	birth, err := ps.Output()
	if err != nil || strings.TrimSpace(string(birth)) == "" {
		t.Fatalf("cannot identify fixture ancestry: %v", err)
	}
	row := map[string]any{
		"pid": pid, "lstart": strings.TrimSpace(string(birth)), "project": project,
		"agent": "codex", "address": addr, "session_id": "slot-cancel-fixture",
		"preferenceKey": "slot-cancel-fixture", "state": "idle",
	}
	data, _ := json.Marshal([]map[string]any{row})
	if err := os.WriteFile(supportPath(l.home, "chat_processes.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	c := l.cmd("slot", "run", "--label", label, "--", "/bin/sh", "-c", "exit 0")
	c.Env = append(c.Env, "COMMANDEM_SLOT_DETACH=1")
	if raw, err := c.CombinedOutput(); err != nil {
		t.Fatalf("detached launcher failed: %v %s", err, raw)
	}
	l.waitFor("the job to queue", func() bool { j := l.job(label); return j != nil && j.State == "queued" })
	job := l.job(label)
	if out, errb, code := runCmd(l.cmd("slot", "cancel", job.ID, "--yes")); code != 0 {
		t.Fatalf("cancel: exit=%d out=%s err=%s", code, out, errb)
	}
	dir := supportPath(l.home, "announce")
	var notes []string
	l.waitFor("a cancel note for the starting lane", func() bool {
		notes = nil
		rows, _ := os.ReadDir(dir)
		for _, r := range rows {
			if filepath.Ext(r.Name()) == ".json" {
				notes = append(notes, filepath.Join(dir, r.Name()))
			}
		}
		return len(notes) > 0
	})
	if len(notes) != 1 {
		t.Fatalf("got %d notes, want 1", len(notes))
	}
	raw, _ := os.ReadFile(notes[0])
	var got struct{ Project, To, Message string }
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	log := supportPath(l.home, "slots", "jobs", job.ID+".log")
	if got.To != addr || got.Project != project || !strings.Contains(got.Message, label) ||
		!strings.Contains(strings.ToLower(got.Message), "cancel") || !strings.Contains(got.Message, log) {
		t.Fatalf("cancel note wrong: %+v", got)
	}
}
