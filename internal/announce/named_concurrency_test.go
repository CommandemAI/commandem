package announce

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// TestNamedMailboxConcurrentWritersNeverSilentlyDropOrDuplicate is the
// "concurrent writers" reproduction Mission m-9ed06925 asks for, against
// the REAL flock()-backed store (not the simulated clock in
// named_lock_resonance_test.go): many real goroutines call StageNamed
// concurrently while a background holder repeatedly contends for the SAME
// .mailbox.lck, modeling the app's periodic drain overlapping real CLI
// writers. The required invariant, independent of exactly how many
// attempts win the race under real scheduling: every call either succeeds
// (and its note is on disk) or fails with the documented busy error (and
// NOTHING is on disk for it) -- never a silent loss, and never two stored
// notes for one successful call.
func TestNamedMailboxConcurrentWritersNeverSilentlyDropOrDuplicate(t *testing.T) {
	_ = namedFixture(t)
	bindFixture(t, "planner")

	// Shrink retry timing so this stays fast; the invariant under test does
	// not depend on the exact production budget/interval.
	originalBudget, originalInterval := namedLockRetryBudget, namedLockRetryInterval
	namedLockRetryBudget, namedLockRetryInterval = time.Second, 10*time.Millisecond
	t.Cleanup(func() { namedLockRetryBudget, namedLockRetryInterval = originalBudget, originalInterval })

	if err := os.MkdirAll(NamedDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(NamedDir(), ".mailbox.lck")

	// A background holder that behaves like the app's drain: acquire,
	// hold briefly, release, repeat -- real flock(), real goroutine, real
	// (short) wall-clock holds, overlapping the real writers below.
	stop := make(chan struct{})
	holderDone := make(chan struct{})
	go func() {
		defer close(holderDone)
		for {
			select {
			case <-stop:
				return
			default:
			}
			h, err := os.OpenFile(lockPath, os.O_RDWR|os.O_CREATE, 0o600)
			if err != nil {
				return
			}
			if ok, _ := filelock.TryLock(h); ok {
				time.Sleep(3 * time.Millisecond)
				_ = filelock.Unlock(h)
			}
			_ = h.Close()
			time.Sleep(3 * time.Millisecond)
		}
	}()
	t.Cleanup(func() {
		close(stop)
		<-holderDone
	})

	const writers = 10
	type outcome struct {
		id  string
		err error
	}
	results := make(chan outcome, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		id := fmt.Sprintf("writer-%02d", i)
		go func() {
			defer wg.Done()
			_, err := StageNamed("planner", Record{ID: id, Project: "Fixture", To: "@planner", Message: "synthetic concurrent note"}, namedNow())
			results <- outcome{id: id, err: err}
		}()
	}
	wg.Wait()
	close(results)

	succeeded := map[string]bool{}
	for r := range results {
		if r.err == nil {
			succeeded[r.id] = true
			continue
		}
		if !errors.Is(r.err, errNamedLockBusy) {
			t.Fatalf("NAMED_MAILBOX_WRITER_FAILED_WITH_UNEXPECTED_ERROR (%s): %v", r.id, r.err)
		}
	}
	if len(succeeded) == 0 {
		t.Fatal("every concurrent writer was refused as busy; the bounded-retry fix did not absorb a brief, cooperating holder")
	}

	records, err := ListNamed()
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != len(succeeded) {
		t.Fatalf("NAMED_MAILBOX_SILENT_DROP_OR_DUPLICATE: %d writers reported success but %d notes exist on disk", len(succeeded), len(records))
	}
	seen := map[string]bool{}
	for _, rec := range records {
		if !succeeded[rec.ID] {
			t.Fatalf("NAMED_MAILBOX_PHANTOM_RECORD: stored note %q was never reported as a successful write", rec.ID)
		}
		if seen[rec.ID] {
			t.Fatalf("NAMED_MAILBOX_DUPLICATE_RECORD: %q stored more than once", rec.ID)
		}
		seen[rec.ID] = true
	}
}
