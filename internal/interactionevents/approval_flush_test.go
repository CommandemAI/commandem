package interactionevents

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The Dec 4 batch killed Antigravity gate subtests at 17 to 19s with no
// assertion. Cleanup called FlushApprovalJournal, which blocks forever when
// the writer is behind, so the only deadline was the outer runner. This
// fixture burns a core and requires the flush itself to name its deadline.
func TestApprovalJournalFlushDeadlineIsExplicitWhenTheQueueDoesNotAccept(t *testing.T) {
	stop := make(chan struct{})
	var burned atomic.Uint64
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				burned.Add(1)
			}
		}
	}()
	defer close(stop)

	queue := make(chan approvalAppend)
	err := flushApprovalQueue(queue, Journal{}, 80*time.Millisecond)
	if burned.Load() == 0 {
		t.Fatal("the busy core never ran; the fixture did not starve a CPU")
	}
	if err == nil {
		t.Fatal("a flush that cannot enter the queue must report the deadline")
	}
	if !strings.Contains(err.Error(), "80ms") || !strings.Contains(err.Error(), "did not accept") {
		t.Fatalf("timeout error = %q", err)
	}
}

func TestApprovalJournalFlushSucceedsWhileACoreIsBusy(t *testing.T) {
	stop := make(chan struct{})
	var burned atomic.Uint64
	go func() {
		for {
			select {
			case <-stop:
				return
			default:
				burned.Add(1)
			}
		}
	}()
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
		t.Fatal("the busy core never ran; the fixture did not starve a CPU")
	}
}
