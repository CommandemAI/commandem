package buildslot

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestJobRecordIsPrivateAndRoundTrips(t *testing.T) {
	isolate(t)
	id := NewJobID()
	if !ValidJobID(id) {
		t.Fatalf("NewJobID %q is not valid", id)
	}
	j := NewJob(id, "pathem-download-rebase", "git rebase --continue", "/work", time.Now())
	if err := WriteJob(j); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(JobsDir()); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("jobs dir mode: %v %v", fi, err)
	}
	if fi, err := os.Stat(jobPath(id)); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("job file mode: %v %v", fi, err)
	}
	got, err := ReadJob(id)
	if err != nil || got.Label != j.Label || got.State != JobQueued || got.PID != os.Getpid() || got.PIDStart == "" {
		t.Fatalf("round trip: %+v %v", got, err)
	}
	for _, bad := range []string{"", "../x", "ABCDEF0123456789", "abc", "0123456789abcdeg"} {
		if ValidJobID(bad) {
			t.Fatalf("id %q accepted", bad)
		}
		if _, err := ReadJob(bad); err == nil {
			t.Fatalf("ReadJob(%q) accepted", bad)
		}
	}
}

// The 2026-12-03 case: a queued waiter's process is killed outright. Its
// record must read GONE with the facts, never stay "queued".
func TestKilledQueuedWaiterReadsGoneWithTheReason(t *testing.T) {
	isolate(t)
	now := time.Now()
	j := NewJob(NewJobID(), "pathem-download-rebase", "git rebase --continue", "/work", now.Add(-22*time.Second))
	j.PID, j.PIDStart, j.PPID, j.PGID, j.SID = 99001, "Thu Dec  3 15:46:13 2026", 85228, 2836, 2836
	j.ParentCommand = "zsh -lc pathem-heavy.sh"
	j.Position, j.Load, j.Threshold = 7, 51, 40
	if err := WriteJob(j); err != nil {
		t.Fatal(err)
	}
	live := func(int, string) bool { return true }
	if got := ObserveJobs(now, live); len(got) != 1 || got[0].State != JobQueued {
		t.Fatalf("live waiter should stay queued: %+v", got)
	}
	dead := func(int, string) bool { return false }
	got := ObserveJobs(now, dead)
	if len(got) != 1 || got[0].State != JobGone {
		t.Fatalf("killed waiter must read gone: %+v", got)
	}
	for _, want := range []string{"ended while it was queued", "position 7", "load was 51 (limit 40)", "started by pid 85228", "it did NOT run"} {
		if !strings.Contains(got[0].Reason, want) {
			t.Fatalf("reason lacks %q: %s", want, got[0].Reason)
		}
	}
	// The verdict is persisted: the next reader sees it even if the pid is "alive" again.
	again := ObserveJobs(now, live)
	if len(again) != 1 || again[0].State != JobGone || again[0].Reason == "" {
		t.Fatalf("gone verdict not persisted: %+v", again)
	}
}

func TestPidReuseIsNotALiveWaiter(t *testing.T) {
	// Our own pid with a different recorded start is another process.
	if ProcessAlive(os.Getpid(), "Mon Jan  1 00:00:00 1990") {
		t.Fatal("a recycled pid (start differs) counted as the live waiter")
	}
	if !ProcessAlive(os.Getpid(), ProcStart(os.Getpid())) {
		t.Fatal("the real waiter was not seen as alive")
	}
	if ProcessAlive(0, "") || ProcessAlive(-5, "") {
		t.Fatal("invalid pid counted as alive")
	}
}

func TestReadActiveJobsDoesNotReapDeadRecords(t *testing.T) {
	isolate(t)
	now := time.Now()
	live := NewJob(NewJobID(), "vm-wait", "", "/fixture", now)
	live.State, live.PID, live.PIDStart = JobRunning, 111, "runner birth"
	dead := NewJob(NewJobID(), "old waiter", "", "/fixture", now)
	dead.PID, dead.PIDStart = 222, "dead birth"
	for _, job := range []Job{live, dead} {
		if err := WriteJob(job); err != nil {
			t.Fatal(err)
		}
	}
	got := ReadActiveJobs(now, func(pid int, start string) bool { return pid == live.PID && start == live.PIDStart })
	if len(got) != 1 || got[0].ID != live.ID {
		t.Fatalf("active jobs = %+v, want the live runner only", got)
	}
	stored, err := ReadJob(dead.ID)
	if err != nil || stored.State != JobQueued {
		t.Fatalf("read-only observation changed the dead job: %+v, %v", stored, err)
	}
}

// A killed waiter whose parent has not reaped it is a zombie: still in the
// process table, never going to run.
func TestZombieWaiterIsNotAlive(t *testing.T) {
	c := exec.Command("sh", "-c", "exit 0")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	pid := c.Process.Pid
	start := ""
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if st, s, found, _ := procInfo(pid); found && strings.HasPrefix(st, "Z") {
			start = s
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if start == "" {
		t.Skip("could not observe the zombie state on this system")
	}
	if ProcessAlive(pid, start) {
		t.Fatal("a zombie waiter counted as alive")
	}
	_ = c.Wait()
	if ProcessAlive(pid, start) {
		t.Fatal("a reaped waiter counted as alive")
	}
}

func TestFinishedJobsArePrunedAfterADay(t *testing.T) {
	isolate(t)
	now := time.Now()
	old := NewJob(NewJobID(), "old", "x", "/", now.Add(-30*time.Hour))
	old.State, old.EndedAt = JobDone, now.Add(-26*time.Hour)
	recent := NewJob(NewJobID(), "recent", "x", "/", now.Add(-time.Hour))
	recent.State, recent.EndedAt = JobDone, now.Add(-50*time.Minute)
	for _, j := range []Job{old, recent} {
		if err := WriteJob(j); err != nil {
			t.Fatal(err)
		}
	}
	got := ObserveJobs(now, func(int, string) bool { return true })
	if len(got) != 1 || got[0].ID != recent.ID {
		t.Fatalf("prune: %+v", got)
	}
	if _, err := os.Stat(jobPath(old.ID)); !os.IsNotExist(err) {
		t.Fatal("old record not removed")
	}
}

// A queue record removed under a waiting job (a reaper or a delete) used to
// return a bare "build queue ticket disappeared". It must say what happened.
func TestReapedQueueRecordFailsWithTheReason(t *testing.T) {
	isolate(t)
	one := func() int { return 1 }
	running, err := tryFor(t, Request{N: one, Label: "holder"}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Release()
	removed := false
	req := Request{N: one, Label: "queued-job", OnWait: func([]SlotState, int) {
		if removed {
			return
		}
		removed = true
		matches, _ := filepath.Glob(filepath.Join(Dir(), "queue", "wait-*"))
		for _, m := range matches {
			_ = os.Remove(m) // the reaper (or anything) takes the record
		}
	}}
	_, err = tryFor(t, req, 5*time.Second)
	var wf *WaitFailure
	if !errors.As(err, &wf) || wf.Reason != "ticket_removed" {
		t.Fatalf("want ticket_removed WaitFailure, got %T %v", err, err)
	}
	for _, want := range []string{"did NOT run", "queue record was removed", "queue position 1", "gate: queue", "run it again"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("message lacks %q: %s", want, err)
		}
	}
}

func TestInterruptedWaitNamesTheGateAndTheLoad(t *testing.T) {
	isolate(t)
	two := func() int { return 2 }
	a, _ := tryFor(t, Request{N: two, Label: "a"}, time.Second)
	b, _ := tryFor(t, Request{N: two, Label: "b"}, time.Second)
	defer a.Release()
	defer b.Release()
	req := Request{N: two, Label: "late", Policy: holdPolicy(time.Hour), Load: func() float64 { return 51 }}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	_, err := AcquireWith(ctx, req)
	var wf *WaitFailure
	if !errors.As(err, &wf) || wf.Reason != "wait_expired" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("want wait_expired wrapping the deadline, got %T %v", err, err)
	}
	if wf.Gate != "load hold" || wf.Load != 51 || wf.Threshold != 40 {
		t.Fatalf("gate facts: %+v", wf)
	}
	if !strings.Contains(err.Error(), "gate: load hold; load 51, limit 40") {
		t.Fatalf("message: %s", err)
	}
}

func TestNormalAdmissionStillRuns(t *testing.T) {
	isolate(t)
	h, err := tryFor(t, Request{N: func() int { return 2 }, Label: "plain"}, time.Second)
	if err != nil {
		t.Fatalf("normal admission failed: %v", err)
	}
	h.Release()
}

// Item 4 (Mission m-a7a462a7 follow-up): pruning an expired job record must
// take its output log with it, and an orphaned old log (record already gone)
// must go too; a recent log stays.
func TestPruningAnExpiredJobAlsoRemovesItsOutputLog(t *testing.T) {
	isolate(t)
	now := time.Now()
	old := NewJob(NewJobID(), "old", "x", "/", now.Add(-30*time.Hour))
	old.State, old.EndedAt = JobDone, now.Add(-26*time.Hour)
	recent := NewJob(NewJobID(), "recent", "x", "/", now.Add(-time.Hour))
	recent.State, recent.EndedAt = JobDone, now.Add(-50*time.Minute)
	for _, j := range []Job{old, recent} {
		if err := WriteJob(j); err != nil {
			t.Fatal(err)
		}
	}
	orphan := filepath.Join(JobsDir(), NewJobID()+".log")
	for _, p := range []string{filepath.Join(JobsDir(), old.ID+".log"), filepath.Join(JobsDir(), recent.ID+".log"), orphan} {
		if err := os.WriteFile(p, []byte("out\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	past := now.Add(-48 * time.Hour)
	if err := os.Chtimes(orphan, past, past); err != nil {
		t.Fatal(err)
	}
	ObserveJobs(now, func(int, string) bool { return true })
	if _, err := os.Stat(filepath.Join(JobsDir(), old.ID+".log")); !os.IsNotExist(err) {
		t.Fatal("the expired job's log was left behind")
	}
	if _, err := os.Stat(orphan); !os.IsNotExist(err) {
		t.Fatal("an old orphaned log was left behind")
	}
	if _, err := os.Stat(filepath.Join(JobsDir(), recent.ID+".log")); err != nil {
		t.Fatalf("a recent job's log must stay: %v", err)
	}
}
