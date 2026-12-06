//go:build darwin

package e2e

// Mission m-8440db10: `slot cancel` drops a stale queued slot job. Trigger
// 2026-12-05: stale release-priority jobs held the queue and, being launchd
// jobs, respawned when their pid was killed. These cases use the real binary,
// a private support dir and the real launchd hand-off (the lab removes any
// launchd job it leaves behind).

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlotCancelDropsAQueuedLaunchdJobByLabelAndByID(t *testing.T) {
	l := newSlotLab(t)
	release := l.fill()
	queue := func(label string) *jobView {
		t.Helper()
		c := l.cmd("slot", "run", "--label", label, "--", "/bin/sh", "-c", "echo RAN > "+filepath.Join(l.home, label+".ran"))
		c.Env = append(c.Env, "COMMANDEM_SLOT_DETACH=1")
		if raw, err := c.CombinedOutput(); err != nil {
			t.Fatalf("detached launcher failed: %v %s", err, raw)
		}
		l.waitFor(label+" to queue", func() bool { j := l.job(label); return j != nil && j.State == "queued" })
		return l.job(label)
	}
	byLabel := queue("stale-by-label")
	byID := queue("stale-by-id")

	// Without --yes and without a terminal the destructive verb refuses.
	if _, errb, code := runCmd(l.cmd("slot", "cancel", "--label", "stale-by-label")); code == 0 || !strings.Contains(errb, "--yes") {
		t.Fatalf("cancel without --yes must refuse: exit=%d %s", code, errb)
	}
	if j := l.job("stale-by-label"); j == nil || j.State != "queued" {
		t.Fatalf("refused cancel changed the job: %+v", j)
	}
	if out, errb, code := runCmd(l.cmd("slot", "cancel", "--label", "stale-by-label", "--yes")); code != 0 || !strings.Contains(out, byLabel.ID) {
		t.Fatalf("cancel by label: exit=%d out=%s err=%s", code, out, errb)
	}
	if out, errb, code := runCmd(l.cmd("slot", "cancel", byID.ID, "--yes")); code != 0 {
		t.Fatalf("cancel by id: exit=%d out=%s err=%s", code, out, errb)
	}
	for _, lbl := range []string{"stale-by-label", "stale-by-id"} {
		if j := l.job(lbl); j == nil || j.State != "canceled" {
			t.Fatalf("%s must read canceled: %+v", lbl, j)
		}
	}
	// The launchd jobs are gone, so freeing the slots must not run them.
	for _, id := range []string{byLabel.ID, byID.ID} {
		if err := exec.Command("launchctl", "list", "com.commandem.slotjob."+id).Run(); err == nil {
			t.Fatalf("launchd job for %s still exists after cancel", id)
		}
	}
	release()
	time.Sleep(2 * time.Second)
	for _, lbl := range []string{"stale-by-label", "stale-by-id"} {
		if _, err := os.Stat(filepath.Join(l.home, lbl+".ran")); err == nil {
			t.Fatalf("canceled job %s ran anyway", lbl)
		}
	}
	// Nothing live left to cancel.
	if _, _, code := runCmd(l.cmd("slot", "cancel", "--label", "stale-by-label", "--yes")); code != 1 {
		t.Fatalf("second cancel exit = %d, want 1", code)
	}
}

func runCmd(c *exec.Cmd) (string, string, int) {
	var o, e strings.Builder
	c.Stdout, c.Stderr = &o, &e
	err := c.Run()
	code := 0
	if err != nil {
		code = -1
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		}
	}
	return o.String(), e.String(), code
}
