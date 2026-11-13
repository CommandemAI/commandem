package journal

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestLockOpenFailureWritesNothing(t *testing.T) {
	j := enabledFixture(t)
	if err := os.Remove(filepath.Join(j.Dir, "journal.lck")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(j.Dir, "journal.lck"), 0700); err != nil {
		t.Fatal(err)
	}
	before := contents(t, j.segmentPath())
	_, err := j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrLockUnavailable) {
		t.Errorf("lock open failure admitted write: %v", err)
	}
	if !bytes.Equal(contents(t, j.segmentPath()), before) {
		t.Error("lock failure changed segment")
	}
}
func TestLockErrorIsNotTreatedAsHeld(t *testing.T) {
	j := enabledFixture(t)
	before := contents(t, j.segmentPath())
	ops := j.fs()
	calls := 0
	ops.blockLock = func(*os.File) error { calls++; return errors.New("synthetic flock fault") }
	j.ops = &ops
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "200ms")
	start := time.Now()
	_, err := j.Append(context.Background(), event(t))
	blockingTestCleanup(t, filepath.Join(j.Dir, "journal.lck"), func() {})
	if !errors.Is(err, ErrLockUnavailable) {
		t.Errorf("flock error mistaken for held/success: %v", err)
	}
	if calls != 1 {
		t.Errorf("typed flock error retried %d times, want one attempt", calls)
	}
	if time.Since(start) > 1200*time.Millisecond {
		t.Error("typed flock error exceeded parent fence")
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("lock error wrote data")
	}
}
func TestLockBusyTimesOutAndWritesNothing(t *testing.T) {
	j := enabledFixture(t)
	before := contents(t, j.segmentPath())
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0])
	cmd.Env = append(os.Environ(), "JOURNAL_TEST_HELPER=hold", "JOURNAL_TEST_DIR="+j.Dir)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	release, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer release.Close()
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	s := bufio.NewScanner(pipe)
	if !s.Scan() || s.Text() != "held" {
		t.Fatal("holder did not acquire real lock")
	}
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "100ms")
	start := time.Now()
	_, err = j.Append(context.Background(), event(t))
	if !errors.Is(err, ErrLockBusy) {
		t.Errorf("contended lock not refused: %v", err)
	}
	if time.Since(start) > time.Second+100*time.Millisecond {
		t.Error("lock wait unbounded")
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Error("busy lock wrote segment")
	}
	_ = release.Close()
	if err = cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
