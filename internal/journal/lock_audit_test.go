package journal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAuditSentinelReplacementAfterAcquireRefusesBeforeWrite(t *testing.T) {
	j := enabledFixture(t)
	before := contents(t, j.segmentPath())
	ops := j.fs()
	block := ops.blockLock
	replaced := false
	ops.blockLock = func(f *os.File) error {
		err := block(f)
		if err == nil && !replaced {
			replaced = true
			path := filepath.Join(j.Dir, "journal.lck")
			if err = os.Rename(path, path+".retired"); err != nil {
				return err
			}
			if err = os.WriteFile(path, nil, 0600); err != nil {
				return err
			}
		}
		return err
	}
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !replaced {
		t.Fatal("replacement mechanism not delivered")
	}
	if !errors.Is(err, ErrLockUnavailable) {
		t.Errorf("removed sentinel inode admitted a write: %v", err)
	}
	if !bytes.Equal(before, contents(t, j.segmentPath())) {
		t.Fatal("replacement sentinel admitted journal bytes")
	}
}
func TestAuditTinyPositiveBudgetIsClampedRatherThanDisablingWrites(t *testing.T) {
	j := enabledFixture(t)
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "1ns")
	ops := j.fs()
	block := ops.blockLock
	calls := 0
	ops.blockLock = func(f *os.File) error { calls++; time.Sleep(20 * time.Millisecond); return block(f) }
	j.ops = &ops
	start := time.Now()
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Errorf("tiny positive override disabled append instead of minimum-budget wait: %v", err)
	}
	blockingTestCleanup(t, filepath.Join(j.Dir, "journal.lck"), func() {})
	if calls != 1 || time.Since(start) < 20*time.Millisecond {
		t.Errorf("controlled blocking wait not delivered: calls=%d elapsed=%s", calls, time.Since(start))
	}
}
