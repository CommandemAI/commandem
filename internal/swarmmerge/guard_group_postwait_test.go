//go:build darwin || linux

package swarmmerge

import (
	"context"
	"testing"
	"time"
)

// Pure callbacks model classifications, not actual kernel EPERM or a physical
// process cause. The source-bound first-probe evidence supplies that observation.
func TestGuardGroupAfterWaitTransientUnknown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	calls := 0
	got := guardGroupAfterWait(ctx, 12345, "unknown", 100*time.Millisecond, func(pid int) string {
		if pid != 12345 {
			t.Errorf("probe identifier changed: %d", pid)
		}
		calls++
		if calls == 1 {
			return "unknown"
		}
		return "absent"
	})
	if got != "absent" {
		t.Fatalf("later explicit absence must resolve transient unknown: got=%s calls=%d", got, calls)
	}
	if calls != 2 {
		t.Fatalf("transient callback path not delivered exactly through absence: calls=%d", calls)
	}
}

func TestGuardGroupAfterWaitPersistentUnknown(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	got := guardGroupAfterWait(ctx, 12345, "unknown", 5*time.Millisecond, func(int) string { return "unknown" })
	if got != "unknown" {
		t.Fatalf("unknown through the observation bound must stay refused: %s", got)
	}
}

func TestGuardGroupAfterWaitImmediateStatesDoNotProbe(t *testing.T) {
	for _, initial := range []string{"present", "absent"} {
		t.Run(initial, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			calls := 0
			got := guardGroupAfterWait(ctx, 12345, initial, 100*time.Millisecond, func(int) string { calls++; return "absent" })
			if got != initial || calls != 0 {
				t.Fatalf("initial %s must be preserved without probing: got=%s calls=%d", initial, got, calls)
			}
		})
	}
}

func TestGuardGroupAfterWaitUnknownThenPresentRefuses(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	calls := 0
	got := guardGroupAfterWait(ctx, 12345, "unknown", 100*time.Millisecond, func(int) string {
		calls++
		if calls == 1 {
			return "present"
		}
		return "absent"
	})
	if got != "present" && got != "unknown" {
		t.Fatalf("a present observation must stay refused: got=%s calls=%d", got, calls)
	}
	if calls != 1 {
		t.Fatalf("must stop on observed presence before later absence: calls=%d", calls)
	}
}

func TestGuardGroupAfterWaitCancellationCannotAdmit(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	calls := 0
	got := guardGroupAfterWait(ctx, 12345, "unknown", 100*time.Millisecond, func(int) string {
		calls++
		cancel()
		return "absent"
	})
	if got != "unknown" || calls != 1 {
		t.Fatalf("cancellation before the absent return cannot admit: got=%s calls=%d", got, calls)
	}
}

func TestGuardGroupAfterWaitInvalidInputsRefuse(t *testing.T) {
	for _, name := range []string{"zero_pid", "negative_pid", "nil_context", "nil_probe", "zero_bound"} {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var parent context.Context = ctx
			pid := 12345
			bound := 100 * time.Millisecond
			calls := 0
			var probe func(int) string = func(int) string { calls++; return "absent" }
			switch name {
			case "zero_pid":
				pid = 0
			case "negative_pid":
				pid = -1
			case "nil_context":
				parent = nil
			case "nil_probe":
				probe = nil
			case "zero_bound":
				bound = 0
			}
			got := guardGroupAfterWait(parent, pid, "unknown", bound, probe)
			if got != "unknown" || calls != 0 {
				t.Fatalf("invalid input must refuse without probing: got=%s calls=%d", got, calls)
			}
		})
	}
}
