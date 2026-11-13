package journal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestAuditExistingLockNeverCreatesSentinel(t *testing.T) {
	j := fixture(t)
	if err := os.MkdirAll(j.Dir, 0700); err != nil {
		t.Fatal(err)
	}
	release, err := j.lockExisting(context.Background())
	if release != nil {
		release()
	}
	if !errors.Is(err, ErrLockUnavailable) {
		t.Errorf("missing existing sentinel must refuse, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(j.Dir, "journal.lck")); !os.IsNotExist(err) {
		t.Error("read-only existing lock created a sentinel")
	}
}
func TestAuditExistingLockUsesNoCreateFlagsAndLeavesBytesAlone(t *testing.T) {
	j := enabledFixture(t)
	if _, err := j.Append(context.Background(), event(t)); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(j.Dir, "journal.lck")
	before := contents(t, path)
	ops := j.fs()
	open := ops.openLock
	calls := 0
	ops.openLock = func(p string, flags int, m os.FileMode) (*os.File, error) {
		calls++
		if flags&(os.O_CREATE|os.O_TRUNC|os.O_APPEND) != 0 {
			t.Errorf("read lock requested creating/mutating flags %d", flags)
		}
		return open(p, flags, m)
	}
	j.ops = &ops
	release, err := j.lockExisting(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	release()
	if calls != 1 || string(contents(t, path)) != string(before) {
		t.Fatal("existing lock open/bytes changed unexpectedly")
	}
}
