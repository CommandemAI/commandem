package announce

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// This is a serial test because the EXISTING production jitter seam is scoped
// and restored here. Both paths receive separate, identical scripted clocks.
// No clock advances when observed; only sleep advances elapsed time.
func TestMailboxLockTracePreservesRetryPolicy(t *testing.T) {
	oldBudget, oldInterval, oldJitter := namedLockRetryBudget, namedLockRetryInterval, namedLockRetryIntervalJitter
	namedLockRetryBudget = time.Second
	namedLockRetryInterval = 40 * time.Millisecond
	t.Cleanup(func() {
		namedLockRetryBudget, namedLockRetryInterval, namedLockRetryIntervalJitter = oldBudget, oldInterval, oldJitter
	})

	for _, tc := range []struct {
		name            string
		blockedAttempts int
		wantWait        time.Duration
		wantSleeps      []time.Duration
	}{
		{"two_busy_then_acquired", 2, 20 * time.Millisecond, []time.Duration{7 * time.Millisecond, 13 * time.Millisecond}},
		{"immediate_acquired_healthy", 0, 0, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			epoch := time.Unix(100, 0).UTC()
			type script struct {
				clock       time.Time
				tries       int
				jitterCalls int
				sleeps      []time.Duration
			}
			newScript := func() *script { return &script{clock: epoch} }
			jitter := func(s *script) func() time.Duration {
				return func() time.Duration {
					schedule := []time.Duration{7 * time.Millisecond, 13 * time.Millisecond}
					if s.jitterCalls >= len(schedule) {
						t.Fatal("POLICY_PARITY_FIXTURE_INVALID: unexpected jitter request")
					}
					value := schedule[s.jitterCalls]
					s.jitterCalls++
					return value
				}
			}
			try := func(s *script) func() (bool, error) {
				return func() (bool, error) {
					s.tries++
					return s.tries > tc.blockedAttempts, nil
				}
			}
			sleep := func(s *script) func(time.Duration) {
				return func(d time.Duration) {
					s.sleeps = append(s.sleeps, d)
					s.clock = s.clock.Add(d)
				}
			}

			plain := newScript()
			namedLockRetryIntervalJitter = jitter(plain)
			locked, stats, err := namedPollForLock(namedLockRetryBudget, namedLockRetryIntervalJitter,
				func() time.Time { return plain.clock }, sleep(plain), try(plain))
			if err != nil || !locked || stats.Attempts != tc.blockedAttempts+1 || stats.Elapsed != tc.wantWait ||
				!reflect.DeepEqual(plain.sleeps, tc.wantSleeps) || plain.jitterCalls != tc.blockedAttempts {
				t.Fatal("POLICY_PARITY_FIXTURE_INVALID: plain engine did not receive exact intended script")
			}

			traced := newScript()
			namedLockRetryIntervalJitter = jitter(traced)
			tracedTry := try(traced)
			releases, closes := 0, 0
			var rows []mailboxLockObservation
			rt := &mailboxLockRuntime{
				now:     func() time.Time { return traced.clock },
				sleep:   sleep(traced),
				tryLock: func(*os.File) (bool, error) { return tracedTry() },
				unlock:  func(*os.File) error { releases++; return nil },
				close:   func(f *os.File) error { closes++; return f.Close() },
				observe: func(o mailboxLockObservation) error { rows = append(rows, o); return nil },
			}
			path := filepath.Join(t.TempDir(), ".mailbox.lck")
			release, err := namedLockWithRuntime(path, mailboxLockScope{mailboxLockStoreNamed, mailboxLockStageNamed}, rt)
			if err != nil || release == nil {
				t.Fatal("TRACE_CHANGES_RETRY_POLICY: same success script was refused by observed lock path")
			}
			if len(rows) != 0 {
				release()
				t.Fatal("POLICY_PARITY_OBSERVATION_EARLY: observer ran before release")
			}
			release()
			if len(rows) != 1 || releases != 1 || closes != 1 {
				t.Fatal("POLICY_PARITY_RELEASE_INVALID: expected one observation, unlock and close")
			}
			observed := rows[0]
			if traced.tries != plain.tries || traced.jitterCalls != plain.jitterCalls ||
				!reflect.DeepEqual(traced.sleeps, plain.sleeps) || !traced.clock.Equal(plain.clock) ||
				observed.Attempts != stats.Attempts || observed.WaitNS != stats.Elapsed.Nanoseconds() {
				t.Errorf("TRACE_CHANGES_RETRY_POLICY: plain_attempts=%d traced_attempts=%d plain_jitter=%d traced_jitter=%d plain_sleep_ns=%v traced_sleep_ns=%v plain_wait_ns=%d traced_wait_ns=%d",
					plain.tries, traced.tries, plain.jitterCalls, traced.jitterCalls, plain.sleeps, traced.sleeps,
					stats.Elapsed.Nanoseconds(), observed.WaitNS)
			}
			if observed.Acquire != "acquired" || observed.Release != "released" || observed.HoldNS == nil ||
				*observed.HoldNS != 0 || observed.HoldLowerBound || observed.AcquiredAt == nil ||
				!observed.AcquiredAt.Equal(traced.clock) || observed.ReleasedAt == nil ||
				!observed.ReleasedAt.Equal(traced.clock) {
				t.Fatal("POLICY_PARITY_OBSERVATION_INVALID: successful zero-work scope was misreported")
			}
		})
	}
}
