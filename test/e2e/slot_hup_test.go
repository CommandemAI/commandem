//go:build !windows

package e2e

// Mission m-a7a462a7 follow-up from the Antigravity review of the slot
// never-vanish change (2026-12-03). Red against the binary before its fix
// (COMMANDEM_SLOT_EXP_BIN), green against the tree.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

// Item 3: a detached job ignores SIGHUP; admission must not re-enable it and
// forward the hangup to the running command. The command here resets SIGHUP to
// its default (as many programs do), so a forwarded hangup would kill it.
func TestDetachedJobKeepsIgnoringSIGHUPWhileRunning(t *testing.T) {
	l := newSlotLab(t)
	ran := filepath.Join(l.home, "hup.ran")
	started := filepath.Join(l.home, "hup.started")
	c := l.cmd("slot", "run", "--label", "hup-run", "--", "perl", "-e",
		`$SIG{HUP}="DEFAULT"; open(S,">",$ARGV[0]); close S; sleep 2; open(F,">",$ARGV[1]); print F "RAN\n"; close F`, started, ran)
	c.Env = append(c.Env, "COMMANDEM_SLOT_DETACH=1")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("detach: %v %s", err, out)
	}
	l.waitFor("the command to start", func() bool { _, err := os.Stat(started); return err == nil })
	out, _ := exec.Command("sh", "-c", "pgrep -f 'slot run --label hup-run' | head -5").Output()
	sent := 0
	for _, f := range strings.Fields(string(out)) {
		if pid, err := strconv.Atoi(f); err == nil && pid != os.Getpid() {
			if syscall.Kill(pid, syscall.SIGHUP) == nil {
				sent++
			}
		}
	}
	if sent == 0 {
		t.Fatal("found no slot run process to hang up")
	}
	l.waitFor("the job to finish", func() bool { j := l.job("hup-run"); return j != nil && j.State == "done" })
	if j := l.job("hup-run"); j.Exit == nil || *j.Exit != 0 {
		t.Fatalf("a hangup after admission ended the detached job: %+v", j)
	}
	if b, err := os.ReadFile(ran); err != nil || !strings.Contains(string(b), "RAN") {
		t.Fatalf("the command did not finish: %v %q", err, b)
	}
}
