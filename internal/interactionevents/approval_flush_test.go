package interactionevents

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// startBusyCore burns a core and returns only after the goroutine has run at
// least once, so the assertions below cannot race its first scheduling (under
// load the flush could finish before the goroutine was ever scheduled). The
// wait is on the goroutine's own signal, not a sleep.
func startBusyCore(t *testing.T) (*atomic.Uint64, chan struct{}) {
	t.Helper()
	stop := make(chan struct{})
	started := make(chan struct{})
	burned := new(atomic.Uint64)
	go busyCoreLoop(burned, stop, started)
	select {
	case <-started:
	case <-time.After(30 * time.Second):
		t.Fatal("the busy core never started; the fixture cannot starve a CPU")
	}
	return burned, stop
}

func busyCoreLoop(burned *atomic.Uint64, stop <-chan struct{}, started chan<- struct{}) {
	burned.Add(1)
	close(started)
	for {
		select {
		case <-stop:
			return
		default:
			burned.Add(1)
		}
	}
}

// The Dec 4 batch killed Antigravity gate subtests at 17 to 19s with no
// assertion. Cleanup called FlushApprovalJournal, which blocks forever when
// the writer is behind, so the only deadline was the outer runner. This
// fixture burns a core and requires the flush itself to name its deadline.
func TestApprovalJournalFlushDeadlineIsExplicitWhenTheQueueDoesNotAccept(t *testing.T) {
	burned, stop := startBusyCore(t)
	defer close(stop)

	queue := make(chan approvalAppend)
	err := flushApprovalQueue(queue, Journal{}, 80*time.Millisecond)
	if burned.Load() == 0 {
		t.Fatal("the busy core stopped running; the fixture did not starve a CPU")
	}
	if err == nil {
		t.Fatal("a flush that cannot enter the queue must report the deadline")
	}
	if !strings.Contains(err.Error(), "80ms") || !strings.Contains(err.Error(), "did not accept") {
		t.Fatalf("timeout error = %q", err)
	}
}

func TestApprovalJournalFlushSucceedsWhileACoreIsBusy(t *testing.T) {
	burned, stop := startBusyCore(t)
	defer close(stop)

	queue := make(chan approvalAppend, 1)
	go func() {
		req := <-queue
		if req.flush != nil {
			close(req.flush)
		}
	}()
	if err := flushApprovalQueue(queue, Journal{}, 2*time.Second); err != nil {
		t.Fatal(err)
	}
	if burned.Load() == 0 {
		t.Fatal("the busy core stopped running; the fixture did not starve a CPU")
	}
}
