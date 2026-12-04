//go:build !windows

package e2e

// Mission m-a7a462a7 follow-up from the Antigravity review of the slot
// never-vanish change (2026-12-03). Red against the binary before its fix
// (COMMANDEM_SLOT_EXP_BIN), green against the tree.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Item 1: the detach parent wrote a queued record after the child had started,
// so a fast child's done record could be overwritten and then read gone. A ps
// shim delays the parent's first process lookup (its post-start write comes
// after it) so the child finishes first, as it does on a fast machine.
func TestDetachParentNeverOverwritesAFastChildsDoneRecord(t *testing.T) {
	l := newSlotLab(t)
	shim := filepath.Join(l.home, "shim")
	if err := os.MkdirAll(shim, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nif mkdir \"" + filepath.Join(shim, "once") + "\" 2>/dev/null; then sleep 1.5; fi\nexec /bin/ps \"$@\"\n"
	if err := os.WriteFile(filepath.Join(shim, "ps"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	c := l.cmd("slot", "run", "--label", "fast-child", "--", "true")
	// The fallback (setsid child) path is where the parent and child both write.
	c.Env = append(c.Env, "PATH="+shim+":"+os.Getenv("PATH"), "COMMANDEM_SLOT_DETACH=1", "COMMANDEM_SLOT_NO_LAUNCHD=1")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("detach: %v %s", err, out)
	}
	l.waitFor("the job to finish or read gone", func() bool {
		j := l.job("fast-child")
		return j != nil && (j.State == "done" || j.State == "gone")
	})
	time.Sleep(2 * time.Second) // past the delayed parent write
	if j := l.job("fast-child"); j.State != "done" {
		t.Fatalf("job read %q (%s), want done: the parent's record overwrote the child's", j.State, j.Reason)
	}
}
