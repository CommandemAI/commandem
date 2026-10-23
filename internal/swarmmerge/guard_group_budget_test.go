package swarmmerge

import (
	"context"
	"testing"
	"time"
)

// A deadline may have elapsed before cancellation delivery updates Err.
// This synthetic metadata context validates budget admission, not OS timing.
type guardBudgetContext struct {
	context.Context
	deadline time.Time
	has      bool
	err      error
}

func (c guardBudgetContext) Deadline() (time.Time, bool) { return c.deadline, c.has }
func (c guardBudgetContext) Err() error                  { return c.err }
func TestGuardPostWaitBudgetChecksDeadlineDespiteDelayedErr(t *testing.T) {
	for _, tc := range []struct {
		name string
		ctx  context.Context
		want bool
	}{
		{"expired_error_not_delivered", guardBudgetContext{context.Background(), time.Now().Add(-time.Hour), true, nil}, false},
		{"future_deadline", guardBudgetContext{context.Background(), time.Now().Add(time.Hour), true, nil}, true},
		{"no_deadline", context.Background(), true},
		{"canceled", guardBudgetContext{context.Background(), time.Now().Add(time.Hour), true, context.Canceled}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := guardPostWaitBudgetLive(tc.ctx); got != tc.want {
				t.Fatalf("budget admission=%v want=%v; deadline and error are separate observations", got, tc.want)
			}
		})
	}
}
