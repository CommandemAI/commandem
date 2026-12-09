package buildslot

import (
	"strings"
	"testing"
	"time"
)

// Raise the grade, roadmap 1305.14: a gone job must say who stopped it
// (slot cancel, or unknown) and whether its launcher outlived it, so "vanished"
// can be split into "the turn tore it down" and "something else killed it".
func TestGoneJobRecordsStoppedByAndLauncherAlive(t *testing.T) {
	isolate(t)
	now := time.Now()
	j := NewJob(NewJobID(), "x", "go test ./...", "/work", now.Add(-time.Minute))
	j.PID, j.PPID = 99101, 99100
	if err := WriteJob(j); err != nil {
		t.Fatal(err)
	}
	// The job's own pid is dead; its launcher (the ppid) is still alive.
	launcherAlive := func(pid int, _ string) bool { return pid == 99100 }
	got := ObserveJobs(now, launcherAlive)
	if len(got) != 1 || got[0].State != JobGone {
		t.Fatalf("want gone: %+v", got)
	}
	g := got[0]
	if g.StoppedBy != StoppedByUnknown {
		t.Fatalf("stopped_by = %q, want %q", g.StoppedBy, StoppedByUnknown)
	}
	if g.LauncherAlive == nil || !*g.LauncherAlive {
		t.Fatalf("launcher_alive = %v, want true", g.LauncherAlive)
	}
	if !strings.Contains(g.Reason, "its launcher (pid 99100) is still alive") {
		t.Fatalf("reason does not say the launcher outlived it: %s", g.Reason)
	}

	// Opposite: launcher dead too, and a cancel already named itself.
	k := NewJob(NewJobID(), "y", "go test ./x", "/work", now.Add(-time.Minute))
	k.PID, k.PPID, k.StoppedBy = 99201, 99200, StoppedBySlotCancel
	if err := WriteJob(k); err != nil {
		t.Fatal(err)
	}
	for _, j := range ObserveJobs(now, func(int, string) bool { return false }) {
		if j.ID != k.ID {
			continue
		}
		if j.StoppedBy != StoppedBySlotCancel || j.LauncherAlive == nil || *j.LauncherAlive {
			t.Fatalf("cancel mark or dead launcher lost: %+v", j)
		}
		if !strings.Contains(j.Reason, "stopped by slot cancel") {
			t.Fatalf("reason does not name the stopper: %s", j.Reason)
		}
	}
}
