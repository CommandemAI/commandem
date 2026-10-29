package announce

import (
	"testing"
	"time"
)

// TestNamedLockFixedIntervalPollingStarvesAgainstAResonantHolder reproduces
// the SECOND mechanism behind Mission m-9ed06925 (the coordinator still
// needing 2 and 5 manual retries of `commandem announce --to @name ...`
// even after b1eaf4b2's bounded-wait fix): a FIXED poll interval is not
// merely "sometimes unlucky" against a holder whose own hold/release
// cadence happens to share that period -- it is a DETERMINISTIC miss, every
// single poll, for as long as the budget lasts, even though the holder is
// free MORE than it is busy overall.
//
// This drives namedPollForLock against a SIMULATED clock (no real
// time.Sleep, no real flock, no real goroutine) so the reproduction is
// immune to real scheduling noise on a loaded machine -- exactly the class
// of evidence lane-rules.md asks for ("counts/samples", not live timing).
// The holder model is busy during the first half of every
// namedLockRetryInterval-long period and free during the second half: a
// fixed-interval poller that starts at phase 0 samples phase 0 on every
// single attempt, by construction, so it must starve for the ENTIRE budget
// despite the holder being available half the time.
func TestNamedLockFixedIntervalPollingStarvesAgainstAResonantHolder(t *testing.T) {
	const interval = 20 * time.Millisecond
	const budget = 300 * time.Millisecond // 15 periods at this interval

	_, now, sleep := sharedSimulatedClock()
	locked, stats, err := namedPollForLock(budget,
		func() time.Duration { return interval }, // fixed, unjittered cadence
		now, sleep,
		resonantHolder(interval, interval/2, now))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if locked {
		t.Fatalf("NAMED_LOCK_FIXED_INTERVAL_UNEXPECTEDLY_ACQUIRED: a fixed-interval "+
			"poller phase-locked to a resonant holder's own period should never "+
			"land in its free window (stats=%+v)", stats)
	}
	// Every single attempt in the whole budget must have collided -- not
	// merely "most" -- because the simulated holder's free window is never
	// sampled at phase 0 by a poller using exactly its period as the
	// interval. That is the deterministic-starvation claim this test exists
	// to pin.
	wantAttempts := int(budget/interval) + 1
	if stats.Attempts != wantAttempts {
		t.Fatalf("expected exactly %d attempts (one per period plus the final "+
			"deadline check), got %d: the resonance assumption the test is "+
			"built on did not hold", wantAttempts, stats.Attempts)
	}
}

// TestNamedLockJitteredPollingEscapesTheSameResonantHolder is the GREEN half:
// the identical holder model and budget, but the retry interval is
// randomized each poll (as namedLockRetryIntervalJitter now does in
// production) instead of fixed. Desynchronizing from the holder's own
// period lets the poller's sampled phase drift, so it lands in the free
// window well within the same budget that starved the fixed-interval
// poller above.
func TestNamedLockJitteredPollingEscapesTheSameResonantHolder(t *testing.T) {
	const interval = 20 * time.Millisecond
	const budget = 300 * time.Millisecond

	// A fixed, deterministic (not math/rand) sequence of "jittered" sleeps
	// that walks the sampled phase away from 0: 20, 13, 27, 13, 27, ... --
	// never exactly `interval` after the first poll, so the cumulative
	// elapsed time is never an exact multiple of the holder's period.
	offsets := []time.Duration{interval, 13 * time.Millisecond, 27 * time.Millisecond}
	call := 0
	nextInterval := func() time.Duration {
		d := offsets[call%len(offsets)]
		call++
		return d
	}

	_, now, sleep := sharedSimulatedClock()
	locked, stats, err := namedPollForLock(budget, nextInterval, now, sleep, resonantHolder(interval, interval/2, now))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !locked {
		t.Fatalf("NAMED_LOCK_JITTER_STILL_STARVED: jittered polling against the "+
			"same resonant holder and the same budget should desynchronize and "+
			"succeed (stats=%+v)", stats)
	}
	if stats.Attempts < 2 {
		t.Fatalf("expected the jittered poller to need more than one attempt "+
			"(the holder IS busy at phase 0), got %d", stats.Attempts)
	}
}

// TestNamedLockRetryIntervalJitterVariesAndStaysBounded pins the actual
// production jitter function (not a test double): over many samples it
// must not always return exactly the base interval (otherwise it has not
// fixed anything) and must stay within the documented [interval/2,
// interval*1.5) range (otherwise a sleep could regress toward the old
// unbounded-busy-poll behavior or toward never sleeping at all).
func TestNamedLockRetryIntervalJitterVariesAndStaysBounded(t *testing.T) {
	original := namedLockRetryInterval
	namedLockRetryInterval = 40 * time.Millisecond
	t.Cleanup(func() { namedLockRetryInterval = original })

	seen := map[time.Duration]bool{}
	for i := 0; i < 200; i++ {
		d := namedLockRetryIntervalJitter()
		if d < namedLockRetryInterval/2 || d >= namedLockRetryInterval+namedLockRetryInterval/2 {
			t.Fatalf("jittered interval %v outside [%v, %v)", d, namedLockRetryInterval/2, namedLockRetryInterval+namedLockRetryInterval/2)
		}
		seen[d] = true
	}
	if len(seen) < 2 {
		t.Fatalf("NAMED_LOCK_JITTER_NOT_RANDOMIZED: 200 samples produced %d distinct value(s); the retry cadence is still effectively fixed", len(seen))
	}
}

// sharedSimulatedClock returns a now()/sleep() pair over ONE shared elapsed
// counter, so a test can hand both to namedPollForLock (and to
// resonantHolder's own `now`) and know they advance in lockstep -- no real
// wall-clock wait occurs anywhere in these tests.
func sharedSimulatedClock() (elapsed *time.Duration, now func() time.Time, sleep func(time.Duration)) {
	epoch := time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC)
	elapsed = new(time.Duration)
	now = func() time.Time { return epoch.Add(*elapsed) }
	sleep = func(d time.Duration) { *elapsed += d }
	return elapsed, now, sleep
}

// resonantHolder models a holder busy during [0, busyFor) of every
// `period`-length window and free for the remainder, evaluated against the
// SAME simulated clock the poll loop advances via sleep().
func resonantHolder(period, busyFor time.Duration, now func() time.Time) func() (bool, error) {
	start := now()
	return func() (bool, error) {
		phase := now().Sub(start) % period
		if phase < busyFor {
			return false, nil // busy: TryLock-equivalent "not acquired, no error"
		}
		return true, nil // free: acquired
	}
}
