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

// A failed git probe names its command, how long it ran and the host load, so
// a load flake is told apart from a workbench that cannot be verified.
func TestAutoCloseReasonNamesTheFailedGitCallAndLoad(t *testing.T) {
	old := ProbeLoad
	ProbeLoad = func() float64 { return 7.5 }
	defer func() { ProbeLoad = old }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	probe := NewAutoCloseProbe(ctx, t.TempDir(), nil, nil)
	reason := probe.Reason(Member{ID: "builder", Status: StatusDone, WorkbenchDir: t.TempDir()})
	for _, want := range []string{"last failed call: git rev-parse --show-prefix", "context deadline exceeded", "host load 7.5"} {
		if !strings.Contains(reason, want) {
			t.Errorf("reason %q lacks %q", reason, want)
		}
	}
}

func TestAutoCloseReasonOmitsFailureNoteWhenNothingFailed(t *testing.T) {
	probe := NewAutoCloseProbe(context.Background(), "", nil, nil)
	if reason := probe.Reason(Member{ID: "builder", Status: StatusDone, WorkbenchDir: t.TempDir()}); strings.Contains(reason, "last failed call") {
		t.Fatalf("reason %q names a failure that did not happen", reason)
	}
}
