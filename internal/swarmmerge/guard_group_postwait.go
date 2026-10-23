package swarmmerge

import (
	"context"
	"time"
)

// guardGroupAfterWait retries only an unknown initial group observation. On
// Darwin a waited child can briefly yield EPERM and then ESRCH. Neither an
// unknown result nor expiration is absence. A present result preserves the
// caller's existing cleanup/refusal; no retry follows known presence.
//
// The caller's command context and a maximum 100ms budget bound checkpoints,
// not OS scheduling or the duration of a probe syscall. No probe result observed
// after cancellation/expiration can admit the group as absent.
func guardGroupAfterWait(ctx context.Context, pid int, initial string, bound time.Duration, probe func(int) string) string {
	if ctx == nil || pid <= 0 || probe == nil {
		return "unknown"
	}
	switch initial {
	case "absent", "present":
		return initial
	case "unknown":
	default:
		return "unknown"
	}
	if bound <= 0 || ctx.Err() != nil {
		return "unknown"
	}
	if bound > 100*time.Millisecond {
		bound = 100 * time.Millisecond
	}
	bounded, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	for {
		if !guardPostWaitBudgetLive(bounded) {
			return "unknown"
		}
		state := probe(pid)
		if !guardPostWaitBudgetLive(bounded) {
			return "unknown"
		}
		switch state {
		case "absent", "present":
			return state
		case "unknown":
		default:
			return "unknown"
		}
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-bounded.Done():
			timer.Stop()
			return "unknown"
		case <-timer.C:
		}
	}
}

// Deadline and cancellation delivery are distinct observations. Err can lag
// timer expiry under scheduler contention; neither check replaces the other.
func guardPostWaitBudgetLive(ctx context.Context) bool {
	if ctx == nil || ctx.Err() != nil {
		return false
	}
	deadline, ok := ctx.Deadline()
	return !ok || time.Now().Before(deadline)
}
