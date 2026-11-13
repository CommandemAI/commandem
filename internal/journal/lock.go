package journal

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"time"
)

func (j *Journal) lock(ctx context.Context) (func(), error) {
	budget := defaultLockBudget
	if raw := os.Getenv("COMMANDEM_JOURNAL_LOCK_BUDGET"); raw != "" {
		v, err := time.ParseDuration(raw)
		if err != nil || v <= 0 || v > time.Minute {
			return nil, fmt.Errorf("%w: invalid lock budget (must be positive and at most 1m)", ErrLockUnavailable)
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
	f, err := j.fs().openLock(path, os.O_CREATE|os.O_RDWR, 0600)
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
	deadline := time.NewTimer(budget)
	defer deadline.Stop()
	attempts := 0
	for {
		if err = ctx.Err(); err != nil {
			_ = f.Close()
			return nil, err
		}
		attempts++
		ok, err := j.fs().tryLock(f)
		if err != nil {
			_ = f.Close()
			return nil, fmt.Errorf("%w: flock: %v", ErrLockUnavailable, err)
		}
		if ok {
			if err := ctx.Err(); err != nil {
				_ = j.fs().unlock(f)
				_ = f.Close()
				return nil, err
			}
			if time.Since(start) >= budget {
				_ = j.fs().unlock(f)
				_ = f.Close()
				return nil, fmt.Errorf("%w: late acquisition after %d attempts in %s", ErrLockBusy, attempts, time.Since(start).Round(time.Millisecond))
			}
			return func() {
				_ = j.fs().unlock(f)
				_ = f.Close()
				// Eight real writers exposed hot re-acquisition: five peers
				// exhausted the unchanged five-second budget while one writer kept winning.
				// Leave one maximum polling interval for a waiting peer before
				// this caller can submit another append. This is cooperative
				// handoff, not FIFO or a new on-disk queue.
				handoff := time.NewTimer(25 * time.Millisecond)
				defer handoff.Stop()
				select {
				case <-handoff.C:
				case <-ctx.Done():
				}
			}, nil
		}
		delay := time.NewTimer(time.Duration(5+rand.IntN(21)) * time.Millisecond)
		select {
		case <-ctx.Done():
			delay.Stop()
			_ = f.Close()
			return nil, ctx.Err()
		case <-deadline.C:
			delay.Stop()
			_ = f.Close()
			return nil, fmt.Errorf("%w: %d attempts in %s", ErrLockBusy, attempts, time.Since(start).Round(time.Millisecond))
		case <-delay.C:
		}
	}
}
