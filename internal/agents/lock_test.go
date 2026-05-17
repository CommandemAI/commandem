package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A holder whose pid is still ALIVE but older than maxHolderAge must
// be pruned anyway (the absolute backstop): after a crash + pid reuse
// by an unrelated live process, pidAlive stays true forever, so age
// is the only thing that frees the project. Distinct from
// TestAcquireReclaimsStaleLock, which exercises the dead-pid path.
func TestAcquireReclaimsAgedLiveLock(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")
	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")

	old := time.Now().UTC().Add(-(maxHolderAge + time.Hour)).Format(time.RFC3339)
	aged := fmt.Sprintf(
		`{"holders":[{"pid":%d,"key":"/work/p","project":"Aged","task":"chat","started_at":%q}]}`,
		os.Getpid(), old) // our own pid: definitely alive
	if err := os.WriteFile(lp, []byte(aged), 0o644); err != nil {
		t.Fatal(err)
	}

	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("aged live holder must be pruned, still see %d", len(live))
	}
	rel, err := AcquireAt(lp, "/work/p", "Live", "chat")
	if err != nil {
		t.Fatalf("aged-out lock must be reclaimable, got %v", err)
	}
	rel()
}

// A holder just under maxHolderAge with a live pid stays held (the
// backstop must not be over-eager and free a legitimately long run).
func TestFreshLiveLockNotReclaimed(t *testing.T) {
	lp := filepath.Join(t.TempDir(), "agents.lock")
	young := time.Now().UTC().Add(-(maxHolderAge - time.Hour)).Format(time.RFC3339)
	raw := fmt.Sprintf(
		`{"holders":[{"pid":%d,"key":"/work/p","project":"Busy","task":"chat","started_at":%q}]}`,
		os.Getpid(), young)
	if err := os.WriteFile(lp, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	if live := readLiveHolders(lp); len(live) != 1 {
		t.Fatalf("fresh live holder must survive, got %d", len(live))
	}
}

// Many goroutines hammering Acquire/release on DISTINCT keys (no cap)
// must never lose or resurrect a holder: the flock-serialized RMW is
// the only thing preventing a lost append or a stale-write overwrite.
// Distinct keys avoid the single-process (pid,key) release-drops-all
// artifact, so this isolates exactly the flock invariant. Run with
// -race to also catch shared-state data races.
func TestLockConcurrentFanoutNoLeak(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")
	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "")
	lp := filepath.Join(t.TempDir(), "agents.lock")

	const workers, iters = 16, 40
	var wg sync.WaitGroup
	var fails atomic.Int64
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			key := fmt.Sprintf("/w/%d", id) // distinct per goroutine
			for i := 0; i < iters; i++ {
				rel, err := AcquireAt(lp, key, "Fan", "worker")
				if err != nil {
					// Distinct keys + no cap: acquire must always
					// succeed; anything else is a flock/RMW defect.
					fails.Add(1)
					t.Errorf("worker %d iter %d: unexpected %v", id, i, err)
					return
				}
				rel()
			}
		}(w)
	}
	wg.Wait()
	if fails.Load() != 0 {
		t.Fatalf("%d acquire failures under concurrency", fails.Load())
	}
	// Every holder released exactly once -> nothing leaked, nothing
	// resurrected. (Last release removes the file entirely.)
	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("after all release, %d holders leaked: %+v", len(live), live)
	}
}

// Under the default per-project cap of 1, many goroutines contending
// the SAME key serialize: at most one holder for that key at any
// instant, callers see only nil or *ErrBusy (never a torn read), and
// nothing leaks once contention ends.
func TestLockSameKeySerializes(t *testing.T) {
	t.Setenv("POLARIS_MAX_AGENTS", "")
	t.Setenv("POLARIS_MAX_AGENTS_PER_PROJECT", "") // default 1
	lp := filepath.Join(t.TempDir(), "agents.lock")
	const key = "/w/contended"

	const workers, iters = 12, 30
	var wg sync.WaitGroup
	var held atomic.Int32
	var maxHeld atomic.Int32
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				rel, err := AcquireAt(lp, key, "C", "chat")
				if err != nil {
					var busy *ErrBusy
					if !errors.As(err, &busy) {
						t.Errorf("want nil or *ErrBusy, got %v", err)
					}
					continue
				}
				n := held.Add(1)
				for {
					m := maxHeld.Load()
					if n <= m || maxHeld.CompareAndSwap(m, n) {
						break
					}
				}
				held.Add(-1)
				rel()
			}
		}()
	}
	wg.Wait()
	if got := maxHeld.Load(); got > 1 {
		t.Fatalf("per-project cap 1 violated: %d concurrent holders", got)
	}
	if live := readLiveHolders(lp); len(live) != 0 {
		t.Fatalf("after contention, %d holders leaked: %+v", len(live), live)
	}
}
