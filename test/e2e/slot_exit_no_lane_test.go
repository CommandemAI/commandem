//go:build darwin || linux

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A detached job started with no lane address (not from a chat) must finish
// cleanly: its result is recorded, no note is staged, and the job log shows no
// announce failure. Private HOME, COMMANDEM_HOME and support dir; no real lane.
func TestDetachedSlotExitWithNoLaneRecordsTheResultAndStagesNoNote(t *testing.T) {
	l := newSlotLab(t)
	const label = "exit-no-lane"
	launcher := l.cmd("slot", "run", "--label", label, "--", "/bin/sh", "-c", "echo no-lane-output; exit 3")
	launcher.Env = append(launcher.Env, "COMMANDEM_SLOT_DETACH=1", "COMMANDEM_SLOT_NO_LAUNCHD=1")
	if raw, err := launcher.CombinedOutput(); err != nil {
		t.Fatalf("detached launcher failed: %v %s", err, raw)
	}
	l.waitFor("the detached job to record exit 3", func() bool {
		j := l.job(label)
		return j != nil && j.State == "done" && j.Exit != nil && *j.Exit == 3
	})
	job := l.job(label)
	if job == nil || job.Exit == nil || *job.Exit != 3 {
		t.Fatalf("result not recorded: %+v", job)
	}
	logPath := supportPath(l.home, "slots", "jobs", job.ID+".log")
	// The exit announcement runs right after the result is written; give a
	// wrongly staged note time to appear before asserting there is none.
	time.Sleep(1500 * time.Millisecond)
	dir := supportPath(l.home, "announce")
	rows, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, row := range rows {
		if filepath.Ext(row.Name()) == ".json" {
			t.Fatalf("a lane-less job staged a note: %s", row.Name())
		}
	}
	log, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("job log missing: %v", err)
	}
	if !strings.Contains(string(log), "no-lane-output") {
		t.Fatalf("job output not captured: %q", log)
	}
	if strings.Contains(string(log), "could not stage the completion note") {
		t.Fatalf("a lane-less job reported an announce failure: %q", log)
	}
}
