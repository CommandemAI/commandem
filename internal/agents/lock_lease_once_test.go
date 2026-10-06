package agents

import (
	"reflect"
	"sync"
	"testing"
)

// Every caller reaches the barrier before it opens. Completion is joined,
// without sleeps, before inspecting the same fixture's serialized ledger.
func lockLeaseReleaseConcurrently(release func()) {
	const callers = 8
	start := make(chan struct{})
	var ready, done sync.WaitGroup
	ready.Add(callers)
	done.Add(callers)
	for range callers {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			release()
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
}

func TestLockLeaseConcurrentReleaseRetainsExactSiblingAndReplacement(t *testing.T) {
	f := newLockLeaseFixture(t)
	const label, task = "once-only-lease-fixture", "chat:codex:FixturePrimary"
	releaseA, a := f.acquire(f.project, label, task)
	releaseB, b := f.acquire(f.project, label, task)
	before := f.live()
	if len(before) != 2 || !lockLeaseContains(before, a) || !lockLeaseContains(before, b) || reflect.DeepEqual(a, b) {
		t.Fatal("instrument_invalid: original same-PID/key/task holders were not independently witnessed")
	}

	lockLeaseReleaseConcurrently(releaseA)
	afterA := f.live()
	bRetained := reflect.DeepEqual(afterA, []holder{b})
	t.Logf("concurrent_release_verdict callers=8 before=%d after_a=%d exact_b_retained=%t", len(before), len(afterA), bRetained)
	if !bRetained {
		// Preserve the unchanged-source failure without skipping replacement
		// observations or the complete owned drain.
		t.Errorf("concurrent_lease_retirement_violation: A's release callers changed still-owned B: got=%+v want=%+v", afterA, b)
	}

	releaseC, c := f.acquire(f.project, label, task)
	beforeOldA := f.live()
	lockLeaseReleaseConcurrently(releaseA)
	afterOldA := f.live()
	cRetained := lockLeaseContains(afterOldA, c)
	unchanged := reflect.DeepEqual(beforeOldA, afterOldA)
	t.Logf("concurrent_old_release_verdict replacement_retained=%t full_ledger_unchanged=%t", cRetained, unchanged)
	if !cRetained || !unchanged {
		t.Errorf("concurrent_lease_retirement_violation: old A callers changed the newer replacement ledger: before=%+v after=%+v", beforeOldA, afterOldA)
	}

	releaseC()
	releaseB()
	releaseA()
	if got := f.live(); len(got) != 0 {
		t.Errorf("instrument_invalid: concurrent-release owned acquisitions did not drain: %+v", got)
	}
}
