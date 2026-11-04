package swarmmerge

import (
	"context"
	"strconv"
	"time"
)

// Retry policy for a post-wait group observation that was indeterminate.
//
// Measured (Mission m-ac98476b follow-up, probe of 3000 reaped git children x3
// per load level): kill(-pgid,0) on Darwin returns EPERM for a reaped child's
// group, then ESRCH once the kernel finishes tearing the group down. That
// window is sub-millisecond when idle, but under CPU saturation it was seen to
// last 124ms (40 burners) and 520ms (80 burners) in about 0.5% of probes. In
// none of ~18000 observations did the probe report a live ("present") group.
// A fixed 100ms wall budget therefore turned a late-but-certain answer into a
// refusal. The probe is a single cheap syscall, so the right bound is a
// generous deadline plus an attempt cap with backoff, not a short wall clock.
const (
	guardGroupRetryMaxAttempts = 128
	guardGroupRetryMaxSleep    = 25 * time.Millisecond
)

// guardGroupRetryDeadline is a variable only so tests can model the old 100ms
// budget and bound persistent-unknown controls; production never changes it.
var guardGroupRetryDeadline = 5 * time.Second

// groupObservation explains an owned-group observation so a refusal names
// itself: whether the group was seen live or never resolved, how many probes
// ran, for how long, and an OS error sampled once after the final probe (errno_after).
type groupObservation struct {
	initial, final string
	attempts       int
	elapsed        time.Duration
	errno          string
}

func (o groupObservation) describe() string {
	kind := "unresolved"
	if o.final == "present" {
		kind = "present"
	}
	d := kind + " initial=" + o.initial + " retries=" + strconv.Itoa(o.attempts) + " elapsed_ms=" + strconv.FormatInt(o.elapsed.Milliseconds(), 10)
	if o.errno != "" {
		d += " errno_after=" + o.errno
	}
	return d
}

// guardGroupAfterWait retries only an unknown initial group observation. On
// Darwin a waited child can briefly yield EPERM and then ESRCH. Neither an
// unknown result nor expiration is absence. A present result preserves the
// caller's existing cleanup/refusal; no retry follows known presence.
//
// The caller's command context bounds believability: no probe result observed
// after that context is canceled or past its deadline can admit the group as
// absent. The retry deadline and attempt cap bound only how long retrying
// continues, not OS scheduling or a probe syscall; each retry wake-up (even one
// delayed past the deadline by a scheduler stall) gets one probe before the
// budget is consulted, so a stall cannot turn an unprobed group into a refusal.
func guardGroupAfterWait(ctx context.Context, pid int, initial string, bound time.Duration, probe func(int) string) string {
	state, _ := guardGroupObserveAfterWait(ctx, pid, initial, bound, probe)
	return state
}

func guardGroupObserveAfterWait(ctx context.Context, pid int, initial string, bound time.Duration, probe func(int) string) (string, groupObservation) {
	obs := groupObservation{initial: initial, final: "unknown"}
	if ctx == nil || pid <= 0 || probe == nil {
		return "unknown", obs
	}
	switch initial {
	case "absent", "present":
		obs.final = initial
		return initial, obs
	case "unknown":
	default:
		return "unknown", obs
	}
	if bound <= 0 || ctx.Err() != nil {
		return "unknown", obs
	}
	if bound > guardGroupRetryDeadline {
		bound = guardGroupRetryDeadline
	}
	start := time.Now()
	bounded, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	sleep := time.Millisecond
	finish := func(state string) (string, groupObservation) {
		obs.final = state
		obs.elapsed = time.Since(start)
		if state != "absent" {
			obs.errno = guardGroupErrno(pid)
		}
		return state, obs
	}
	for {
		// The command context (not the retry budget) gates whether a probe
		// result is believable: after cancellation the caller reports
		// command_canceled and no absence may be admitted.
		if !guardPostWaitBudgetLive(ctx) {
			return finish("unknown")
		}
		state := probe(pid)
		obs.attempts++
		if !guardPostWaitBudgetLive(ctx) {
			return finish("unknown")
		}
		switch state {
		case "absent", "present":
			// A completed ESRCH/present observation is a fact about the group
			// at probe time; the budget limits RETRYING, so it never discards
			// what a probe already saw.
			return finish(state)
		case "unknown":
		default:
			return finish("unknown")
		}
		// Budget consulted only after a probe in this iteration returned
		// unknown: every wake-up (including a stall-delayed one) probes first.
		if obs.attempts >= guardGroupRetryMaxAttempts || !guardPostWaitBudgetLive(bounded) {
			return finish("unknown")
		}
		timer := time.NewTimer(sleep)
		select {
		case <-bounded.Done():
			timer.Stop()
		case <-timer.C:
		}
		if sleep < guardGroupRetryMaxSleep {
			sleep *= 2
			if sleep > guardGroupRetryMaxSleep {
				sleep = guardGroupRetryMaxSleep
			}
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
