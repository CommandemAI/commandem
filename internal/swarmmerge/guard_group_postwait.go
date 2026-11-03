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
// The caller's command context bounds believability: no probe result observed
// after that context is canceled or past its deadline can admit the group as
// absent. A maximum 100ms budget bounds only how long retrying continues, not
// OS scheduling or a probe syscall; each retry wake-up (even one delayed past
// the budget by a scheduler stall) gets one probe before the budget is
// consulted, so a stall cannot turn an unprobed group into a refusal.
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
		// The command context (not the retry budget) gates whether a probe
		// result is believable: after cancellation the caller reports
		// command_canceled and no absence may be admitted.
		if !guardPostWaitBudgetLive(ctx) {
			return "unknown"
		}
		state := probe(pid)
		if !guardPostWaitBudgetLive(ctx) {
			return "unknown"
		}
		switch state {
		case "absent", "present":
			// A completed ESRCH/present observation is a fact about the group
			// at probe time. The 100ms budget limits how long we keep
			// RETRYING, so a scheduler stall that expires it mid-probe or
			// mid-wait must not discard what the probe already saw.
			return state
		case "unknown":
		default:
			return "unknown"
		}
		// Budget spent only after a probe in this iteration returned unknown:
		// every wake-up (including one delayed by a stall) gets a probe first.
		if !guardPostWaitBudgetLive(bounded) {
			return "unknown"
		}
		timer := time.NewTimer(time.Millisecond)
		select {
		case <-bounded.Done():
			timer.Stop()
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
