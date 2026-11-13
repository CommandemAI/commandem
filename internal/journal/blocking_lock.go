package journal

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// A blocking kernel flock cannot be assumed interruptible by closing its fd.
// On timeout the worker retains that descriptor until syscall resolution, then
// unlocks/closes it. Never close or reuse the fd underneath a blocked syscall.
// This bounds workers, not kernel stall duration. A process exit reclaims its
// descriptors; this package does not invent a supervisor for reparented callers.
const maxBlockingLockWorkers = 64

type blockingLockWorker struct {
	done chan struct{}
	info os.FileInfo
}

var blockingLockWorkers = struct {
	sync.Mutex
	paths map[string]*blockingLockWorker
}{paths: make(map[string]*blockingLockWorker)}

func reserveBlockingLockWorker(path string, info os.FileInfo) (*blockingLockWorker, error) {
	blockingLockWorkers.Lock()
	defer blockingLockWorkers.Unlock()
	if info == nil {
		return nil, fmt.Errorf("%w: blocking acquisition lacks opened sentinel identity", ErrLockUnavailable)
	}
	// At most64 retained identities; SameFile recognizes namespace aliases without IO.
	for _, pending := range blockingLockWorkers.paths {
		if os.SameFile(info, pending.info) {
			return nil, fmt.Errorf("%w: previous blocking acquisition for this sentinel remains unresolved; no new worker started", ErrLockBusy)
		}
	}
	if _, present := blockingLockWorkers.paths[path]; present {
		return nil, fmt.Errorf("%w: previous blocking acquisition for this path remains unresolved; no new worker started", ErrLockBusy)
	}
	if len(blockingLockWorkers.paths) >= maxBlockingLockWorkers {
		return nil, fmt.Errorf("%w: blocking acquisition worker bound reached; no new worker started", ErrLockUnavailable)
	}
	slot := &blockingLockWorker{done: make(chan struct{}), info: info}
	blockingLockWorkers.paths[path] = slot
	return slot, nil
}
func releaseBlockingLockWorker(path string, slot *blockingLockWorker) {
	blockingLockWorkers.Lock()
	defer blockingLockWorkers.Unlock()
	if blockingLockWorkers.paths[path] == slot {
		delete(blockingLockWorkers.paths, path)
		close(slot.done)
	}
}
func pendingBlockingLockWorkers() int {
	blockingLockWorkers.Lock()
	defer blockingLockWorkers.Unlock()
	return len(blockingLockWorkers.paths)
}

// acquireBlocking takes ownership of f and returns ownership only on success.
// On timeout/cancellation it returns promptly while a single bounded worker
// remains responsible for eventual unlock/close. A same-path request refuses
// until that worker has finished, so repeated calls cannot multiply waiters.
func (j *Journal) acquireBlocking(ctx context.Context, path string, f *os.File, budget time.Duration, start time.Time) error {
	if err := ctx.Err(); err != nil {
		_ = f.Close()
		return err
	}
	path = filepath.Clean(path)
	info, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return fmt.Errorf("%w: opened sentinel stat: %v", ErrLockUnavailable, err)
	}
	slot, err := reserveBlockingLockWorker(path, info)
	if err != nil {
		_ = f.Close()
		return err
	}
	ops := j.fs()
	if ops.blockLock == nil {
		releaseBlockingLockWorker(path, slot)
		_ = f.Close()
		return fmt.Errorf("%w: blocking flock implementation unavailable", ErrLockUnavailable)
	}
	outcome := make(chan error, 1)
	ownership := make(chan bool, 1)
	go func() {
		err := ops.blockLock(f)
		outcome <- err
		if <-ownership {
			// Caller has adopted f and owns every following unlock/close.
			return
		}
		if err == nil {
			_ = ops.unlock(f)
		}
		_ = f.Close()
		releaseBlockingLockWorker(path, slot)
	}()
	remaining := budget - time.Since(start)
	if remaining <= 0 {
		ownership <- false
		return fmt.Errorf("%w: budget elapsed before acquisition", ErrLockBusy)
	}
	timer := time.NewTimer(remaining)
	defer timer.Stop()
	select {
	case err := <-outcome:
		if err != nil {
			ownership <- false
			return fmt.Errorf("%w: blocking flock: %v", ErrLockUnavailable, err)
		}
		if err := ctx.Err(); err != nil {
			ownership <- false
			return err
		}
		if time.Since(start) >= budget {
			ownership <- false
			return fmt.Errorf("%w: late blocking acquisition in %s", ErrLockBusy, time.Since(start).Round(time.Millisecond))
		}
		// Clear the worker slot before returning so immediate same-process callers
		// cannot mistake a completed handoff for an unresolved timeout.
		releaseBlockingLockWorker(path, slot)
		ownership <- true
		return nil
	case <-ctx.Done():
		ownership <- false
		return ctx.Err()
	case <-timer.C:
		ownership <- false
		return fmt.Errorf("%w: blocking flock did not resolve within %s; one worker retains descriptor until resolution", ErrLockBusy, budget)
	}
}
