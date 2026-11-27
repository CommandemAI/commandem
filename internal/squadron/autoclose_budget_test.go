package squadron

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Under load the shared time budget can run out between git calls (or before
// the first). The blocker must say so, not read as a plain unverified head: the
// caller can then tell a slow host from a genuinely unverifiable workbench.
func TestAutoCloseReasonNamesAnExpiredBudget(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	probe := NewAutoCloseProbe(ctx, t.TempDir(), nil, nil)
	reason := probe.Reason(Member{ID: "builder", Status: StatusDone, WorkbenchDir: t.TempDir()})
	if reason == "" {
		t.Fatal("an unverifiable member must stay a blocker")
	}
	if !strings.Contains(reason, "ran out of its time budget") {
		t.Fatalf("reason %q does not say the check ran out of time", reason)
	}
}

func TestAutoCloseReasonUnchangedWithinBudget(t *testing.T) {
	probe := NewAutoCloseProbe(context.Background(), "", nil, nil)
	reason := probe.Reason(Member{ID: "builder", Status: StatusDone, WorkbenchDir: t.TempDir()})
	if reason == "" || strings.Contains(reason, "time budget") {
		t.Fatalf("reason %q must be the plain blocker when no budget expired", reason)
	}
}
