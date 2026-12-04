//go:build !windows

package e2e

// Mission m-a7a462a7 follow-up from the Antigravity review of the slot
// never-vanish change (2026-12-03). Red against the binary before its fix
// (COMMANDEM_SLOT_EXP_BIN), green against the tree.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Item 2: a closed stderr must not kill a waiter with SIGPIPE before it can run.
func TestWaiterSurvivesAClosedStderrPipe(t *testing.T) {
	l := newSlotLab(t)
	release := l.fill()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	ran := filepath.Join(l.home, "pipe.ran")
	c := l.cmd("slot", "run", "--label", "epipe", "--", "sh", "-c", "echo RAN > "+ran)
	c.Stderr = w
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	l.waitFor("the job to queue", func() bool { j := l.job("epipe"); return j != nil && j.State == "queued" })
	_ = r.Close() // the reader goes away: the next stderr write raises SIGPIPE
	time.Sleep(300 * time.Millisecond)
	release() // admission prints "build slot acquired" to the dead pipe
	_ = c.Wait()
	l.waitFor("the job to finish", func() bool { j := l.job("epipe"); return j != nil && (j.State == "done" || j.State == "gone") })
	if j := l.job("epipe"); j.State != "done" {
		t.Fatalf("the waiter died on the closed pipe: %q %s", j.State, j.Reason)
	}
	if b, err := os.ReadFile(ran); err != nil || !strings.Contains(string(b), "RAN") {
		t.Fatalf("the command did not run: %v %q", err, b)
	}
}
