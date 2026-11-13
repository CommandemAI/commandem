package journal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditSentinelReplacementAfterAcquireRefusesBeforeWrite(t *testing.T) {
	j := fixture(t)
	ops := j.fs()
	try := ops.tryLock
	replaced := false
	ops.tryLock = func(f *os.File) (bool, error) {
		ok, err := try(f)
		if ok && err == nil && !replaced {
			replaced = true
			path := filepath.Join(j.Dir, "journal.lck")
			if err = os.Rename(path, path+".retired"); err != nil {
				return false, err
			}
			if err = os.WriteFile(path, nil, 0600); err != nil {
				return false, err
			}
		}
		return ok, err
	}
	j.ops = &ops
	_, err := j.Append(context.Background(), event(t))
	if !replaced {
		t.Fatal("replacement mechanism not delivered")
	}
	if !errors.Is(err, ErrLockUnavailable) {
		t.Errorf("removed sentinel inode admitted a write: %v", err)
	}
	if len(contents(t, j.segmentPath())) != 0 {
		t.Fatal("replacement sentinel admitted journal bytes")
	}
}
func TestAuditTinyPositiveBudgetIsClampedRatherThanDisablingWrites(t *testing.T) {
	j := fixture(t)
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "1ns")
	ops := j.fs()
	try := ops.tryLock
	calls := 0
	ops.tryLock = func(f *os.File) (bool, error) {
		calls++
		if calls == 1 {
			return false, nil
		}
		return try(f)
	}
	j.ops = &ops
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Errorf("tiny positive override disabled append instead of minimum-budget retry: %v", err)
	}
	if calls < 2 {
		t.Errorf("retry not delivered: attempts=%d", calls)
	}
}
