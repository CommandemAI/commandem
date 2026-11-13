package journal

import (
	"context"
	"errors"
	"github.com/CommandemAI/commandem/internal/filelock"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func blockingTestPendingDone(t *testing.T, path string) <-chan struct{} {
	t.Helper()
	blockingLockWorkers.Lock()
	defer blockingLockWorkers.Unlock()
	slot := blockingLockWorkers.paths[filepath.Clean(path)]
	if slot == nil {
		t.Fatal("unresolved worker slot not retained")
	}
	return slot.done
}
func blockingTestReceive(t *testing.T, ch <-chan struct{}, label string) {
	t.Helper()
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-ch:
	case <-timer.C:
		t.Fatal(label + " did not resolve inside lifecycle fence")
	}
}
func TestBlockingTimeoutRetainsExactlyOneWorkerAndReleasesLateLock(t *testing.T) {
	j := enabledFixture(t)
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "100ms")
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseWorker := func() { releaseOnce.Do(func() { close(release) }) }
	defer blockingTestCleanup(t, filepath.Join(j.Dir, "journal.lck"), releaseWorker)
	independent := time.AfterFunc(1500*time.Millisecond, releaseWorker)
	defer independent.Stop()
	var held *os.File
	ops := j.fs()
	block := ops.blockLock
	var calls atomic.Int32
	var enterOnce sync.Once
	ops.blockLock = func(f *os.File) error {
		calls.Add(1)
		enterOnce.Do(func() { held = f; close(entered) })
		<-release
		return block(f)
	}
	j.ops = &ops
	start := time.Now()
	done, err := j.lockExisting(context.Background())
	if done != nil {
		done()
		t.Fatal("blocked acquisition returned ownership")
	}
	if !errors.Is(err, ErrLockBusy) || time.Since(start) > time.Second+100*time.Millisecond {
		t.Fatalf("deadline did not return bounded lock_busy: %v %s", err, time.Since(start))
	}
	blockingTestReceive(t, entered, "actual blocking seam")
	path := filepath.Join(j.Dir, "journal.lck")
	settled := blockingTestPendingDone(t, path)
	// The worker must retain the descriptor; Close is not asserted to interrupt flock.
	if _, err := held.Stat(); err != nil {
		t.Fatal("watchdog closed unresolved descriptor")
	}
	again, err := j.lockExisting(context.Background())
	if again != nil {
		again()
	}
	if !errors.Is(err, ErrLockBusy) || calls.Load() != 1 {
		t.Fatalf("unresolved path admitted another worker: calls%d err%v", calls.Load(), err)
	}
	releaseWorker()
	blockingTestReceive(t, settled, "timed-out worker unlock/close")
	if _, err := held.Stat(); err == nil {
		t.Fatal("resolved unadopted descriptor remains open")
	}
	j.ops = nil
	next, err := j.lockExisting(context.Background())
	if err != nil {
		t.Fatalf("settled worker poisoned later acquisition: %v", err)
	}
	next()
}
func TestBlockingCancellationReturnsBeforeWorkerAndLateLockIsReleased(t *testing.T) {
	j := enabledFixture(t)
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseWorker := func() { releaseOnce.Do(func() { close(release) }) }
	defer blockingTestCleanup(t, filepath.Join(j.Dir, "journal.lck"), releaseWorker)
	ops := j.fs()
	block := ops.blockLock
	ops.blockLock = func(f *os.File) error { close(entered); <-release; return block(f) }
	j.ops = &ops
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	finished := make(chan error, 1)
	go func() {
		u, err := j.lockExisting(ctx)
		if u != nil {
			u()
		}
		finished <- err
	}()
	blockingTestReceive(t, entered, "blocking seam before cancellation")
	cancel()
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	select {
	case err := <-finished:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("lost context cancellation: %v", err)
		}
	case <-timer.C:
		t.Fatal("cancellation waited on unresolved flock")
	}
	settled := blockingTestPendingDone(t, filepath.Join(j.Dir, "journal.lck"))
	releaseWorker()
	blockingTestReceive(t, settled, "cancelled worker cleanup")
	probe, err := os.OpenFile(filepath.Join(j.Dir, "journal.lck"), os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	ok, err := filelock.TryLock(probe)
	if err != nil || !ok {
		t.Fatalf("late acquired lock leaked: acquired%v err%v", ok, err)
	}
	_ = filelock.Unlock(probe)
}
func TestBlockingAlreadyCancelledStartsNoWorker(t *testing.T) {
	j := enabledFixture(t)
	ops := j.fs()
	calls := 0
	ops.blockLock = func(*os.File) error { calls++; return nil }
	j.ops = &ops
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	u, err := j.lockExisting(ctx)
	if u != nil {
		u()
	}
	if !errors.Is(err, context.Canceled) || calls != 0 {
		t.Fatalf("pre-cancelled call started worker: calls%d err%v", calls, err)
	}
}
func TestBlockingGlobalPendingBoundRefusesNewWorker(t *testing.T) {
	j := enabledFixture(t)
	slots := make(map[string]*blockingLockWorker)
	defer func() {
		for path, slot := range slots {
			releaseBlockingLockWorker(path, slot)
		}
	}()
	for i := 0; i < maxBlockingLockWorkers; i++ {
		path := filepath.Join(t.TempDir(), "journal.lck")
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		slot, err := reserveBlockingLockWorker(path, info)
		if err != nil {
			t.Fatal(err)
		}
		slots[path] = slot
	}
	ops := j.fs()
	calls := 0
	ops.blockLock = func(*os.File) error { calls++; return nil }
	j.ops = &ops
	u, err := j.lockExisting(context.Background())
	if u != nil {
		u()
	}
	if !errors.Is(err, ErrLockUnavailable) || calls != 0 {
		t.Fatalf("global worker cap failed: calls%d err%v", calls, err)
	}
}

func blockingTestCleanup(t *testing.T, path string, release func()) {
	t.Helper()
	release()
	blockingLockWorkers.Lock()
	slot := blockingLockWorkers.paths[filepath.Clean(path)]
	blockingLockWorkers.Unlock()
	if slot == nil {
		return
	}
	timer := time.NewTimer(time.Second)
	defer timer.Stop()
	select {
	case <-slot.done:
	case <-timer.C:
		t.Error("test cleanup left unresolved blocking worker after release")
	}
}
func TestBlockingAliasCannotMultiplyUnresolvedWorker(t *testing.T) {
	j := enabledFixture(t)
	t.Setenv("COMMANDEM_JOURNAL_LOCK_BUDGET", "100ms")
	alias := filepath.Join(filepath.Dir(j.Dir), "journal-alias")
	if err := os.Symlink(j.Dir, alias); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	var once sync.Once
	releaseWorker := func() { once.Do(func() { close(release) }) }
	defer blockingTestCleanup(t, filepath.Join(j.Dir, "journal.lck"), releaseWorker)
	entered := make(chan struct{})
	var enteredOnce sync.Once
	var calls atomic.Int32
	ops := j.fs()
	block := ops.blockLock
	ops.blockLock = func(f *os.File) error {
		calls.Add(1)
		enteredOnce.Do(func() { close(entered) })
		<-release
		return block(f)
	}
	j.ops = &ops
	u, err := j.lockExisting(context.Background())
	if u != nil {
		u()
	}
	if !errors.Is(err, ErrLockBusy) {
		t.Fatalf("first pending acquisition missing: %v", err)
	}
	blockingTestReceive(t, entered, "first alias fixture worker")
	defer blockingTestCleanup(t, filepath.Join(alias, "journal.lck"), releaseWorker)
	other := &Journal{Dir: alias, ops: &ops}
	u, err = other.lockExisting(context.Background())
	if u != nil {
		u()
	}
	if !errors.Is(err, ErrLockBusy) || calls.Load() != 1 {
		t.Fatalf("same sentinel alias multiplied workers: calls%d err%v", calls.Load(), err)
	}
	settled := blockingTestPendingDone(t, filepath.Join(j.Dir, "journal.lck"))
	releaseWorker()
	blockingTestReceive(t, settled, "aliased worker cleanup")
}
