package journal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

func (j *Journal) lock(ctx context.Context) (func(), error)         { return j.lockMode(ctx, true) }
func (j *Journal) lockExisting(ctx context.Context) (func(), error) { return j.lockMode(ctx, false) }
func (j *Journal) lockMode(ctx context.Context, create bool) (func(), error) {
	budget := defaultLockBudget
	if raw := os.Getenv("COMMANDEM_JOURNAL_LOCK_BUDGET"); raw != "" {
		v, err := time.ParseDuration(raw)
		if err != nil || v <= 0 || v > time.Minute {
			return nil, fmt.Errorf("%w: invalid lock budget (must be positive and at most 1m)", ErrLockUnavailable)
		}
		if v < 100*time.Millisecond {
			v = 100 * time.Millisecond
		}
		budget = v
	}
	path := filepath.Join(j.Dir, "journal.lck")
	if fi, err := os.Lstat(path); err == nil && !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: unsafe sentinel", ErrLockUnavailable)
	} else if err == nil && fi.Mode().Perm() != 0600 {
		return nil, fmt.Errorf("%w: sentinel mode is %04o; require private mode 0600 (left unchanged)", ErrLockUnavailable, fi.Mode().Perm())
	} else if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("%w: sentinel stat: %v", ErrLockUnavailable, err)
	}
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE
	} else if _, err := os.Lstat(path); err != nil {
		return nil, fmt.Errorf("%w: existing sentinel unavailable", ErrLockUnavailable)
	}
	f, err := j.fs().openLock(path, flags, 0600)
	if err != nil {
		return nil, fmt.Errorf("%w: sentinel open: %v", ErrLockUnavailable, err)
	}
	info, statErr := f.Stat()
	if statErr != nil {
		_ = f.Close()
		return nil, fmt.Errorf("%w: sentinel stat: %v", ErrLockUnavailable, statErr)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		_ = f.Close()
		return nil, fmt.Errorf("%w: sentinel mode is %04o; require a regular file with private mode 0600 (left unchanged)", ErrLockUnavailable, info.Mode().Perm())
	}
	start := time.Now()
	// Blocking flock queues in the kernel instead of repeatedly losing a
	// nonblocking race. Its cancellation semantics must be calibrated on the
	// supported kernel before this path is adopted.
	if err := j.acquireBlocking(ctx, path, f, budget, start); err != nil {
		// acquireBlocking owns f on every error, including unresolved timeouts.
		return nil, err
	}
	// A lock on a removed/replaced inode is not this namespace's lock.
	nowInfo, pathErr := os.Lstat(path)
	if pathErr != nil || !nowInfo.Mode().IsRegular() || nowInfo.Mode().Perm() != 0600 || !os.SameFile(info, nowInfo) {
		_ = j.fs().unlock(f)
		_ = f.Close()
		return nil, fmt.Errorf("%w: sentinel identity changed while acquiring (no journal write)", ErrLockUnavailable)
	}
	if err := ctx.Err(); err != nil {
		_ = j.fs().unlock(f)
		_ = f.Close()
		return nil, err
	}
	if time.Since(start) >= budget {
		_ = j.fs().unlock(f)
		_ = f.Close()
		return nil, fmt.Errorf("%w: late acquisition in %s", ErrLockBusy, time.Since(start).Round(time.Millisecond))
	}
	return func() { _ = j.fs().unlock(f); _ = f.Close() }, nil
}
