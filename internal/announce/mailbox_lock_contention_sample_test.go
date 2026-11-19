package announce

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// These are per-operation dependencies, never package-global replacements.
type contentionReleaseResult struct {
	report      DeferredReleaseReport
	err         error
	rows        []mailboxLockObservation
	falseProbes int
}

func contentionRelease(ctx context.Context, reader GateReader, now time.Time, falseWitness chan<- struct{}) contentionReleaseResult {
	result := contentionReleaseResult{}
	rt := &mailboxLockRuntime{
		now: time.Now, sleep: time.Sleep, unlock: filelock.Unlock,
		close: (*os.File).Close,
	}
	rt.tryLock = func(f *os.File) (bool, error) {
		locked, err := filelock.TryLock(f)
		if !locked && err == nil {
			result.falseProbes++
			if falseWitness != nil {
				select {
				case falseWitness <- struct{}{}:
				default:
				}
			}
		}
		return locked, err
	}
	trace := &mailboxLockTrace{
		runtime: rt,
		records: make([]mailboxLockObservation, 0, maxMailboxLockObservations),
		observe: func(o mailboxLockObservation) error {
			result.rows = append(result.rows, o)
			return nil
		},
	}
	rt.observe = trace.append
	result.report, result.err = releaseDeferredWithTrace(ctx, reader, now, trace)
	return result
}

func contentionDeferredRow(t *testing.T, result contentionReleaseResult) (mailboxLockObservation, bool) {
	t.Helper()
	var row mailboxLockObservation
	found := 0
	for _, candidate := range result.rows {
		if candidate.Store == "deferred_mailbox" && candidate.Operation == "release_deferred" {
			row = candidate
			found++
		}
		if !validMailboxLockObservation(candidate) || candidate.Acquire != "acquired" || candidate.Release != "released" || candidate.HoldNS == nil || candidate.HoldLowerBound {
			t.Error("CONTENTION_OBSERVATION_INVALID")
			return row, false
		}
	}
	if found != 1 {
		t.Errorf("CONTENTION_DEFERRED_OBSERVATION_COUNT got=%d want=1", found)
		return row, false
	}
	return row, true
}

func TestMailboxLockObservationPrivateDeferredContentionSample(t *testing.T) {
	for _, contended := range []bool{false, true} {
		name := "sequential"
		if contended {
			name = "blocked_usage_reader"
		}
		t.Run(name, func(t *testing.T) {
			// Startup budget must be the landed default; this sample does not
			// change policy or assume an empty env overrides a parsed budget.
			if _, present := os.LookupEnv("COMMANDEM_ANNOUNCE_LOCK_BUDGET"); present {
				t.Fatal("CONTENTION_INSTRUMENT_INVALID_STARTUP_BUDGET_ENV_PRESENT")
			}
			if namedLockRetryBudget != 5*time.Second || namedLockRetryInterval != 40*time.Millisecond {
				t.Fatal("CONTENTION_INSTRUMENT_INVALID_POLICY_NOT_CURRENT_DEFAULT")
			}
			namedFixture(t)
			t.Setenv("COMMANDEM_TRACE_MAILBOX_LOCKS", "0")
			now := time.Now().UTC()
			binding := NameBinding{Name: "sample", Project: "Fixture", PreferenceKey: "Fixture", CreatedAt: now}
			if _, err := SetName(binding); err != nil {
				t.Fatal("CONTENTION_SETUP_BINDING_FAILED")
			}
			request := Record{ID: "contention-sample", Project: binding.Project, Message: "synthetic exact contention payload", Options: []string{"continue", "stop"}}
			staged, err := StageDeferred(binding.Name, request, "codex", "", DefaultGateThreshold, now)
			if err != nil {
				t.Fatal("CONTENTION_SETUP_STAGE_FAILED")
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var gateCalls atomic.Int32
			ready := func(_ context.Context, agent, account string) (GateObservation, error) {
				gateCalls.Add(1)
				if agent != "codex" || account != "" {
					return GateObservation{}, errors.New("synthetic gate input mismatch")
				}
				return GateObservation{Agent: agent, Account: account, ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 10}}}, nil
			}
			var holder, contender contentionReleaseResult
			if !contended {
				holder = contentionRelease(ctx, ready, now, nil)
				contender = contentionRelease(ctx, ready, now, nil)
			} else {
				entered := make(chan struct{}, 1)
				falseWitness := make(chan struct{}, 1)
				releaseGate := make(chan struct{})
				var releaseOnce sync.Once
				release := func() { releaseOnce.Do(func() { close(releaseGate) }) }
				holderDone := make(chan contentionReleaseResult, 1)
				contenderDone := make(chan contentionReleaseResult, 1)
				holderJoined, contenderJoined, contenderStarted := false, false, false
				// This cleanup is registered before starting either worker.
				// It unblocks first, then joins; assertions below never Fatal.
				defer func() {
					release()
					cancel()
					if !holderJoined {
						select {
						case <-holderDone:
							holderJoined = true
						case <-time.After(5 * time.Second):
							t.Error("CONTENTION_INSTRUMENT_INVALID_HOLDER_JOIN_TIMEOUT")
							// Do not let fixture RemoveAll/environment cleanup
							// race a writer. The Go test's process-level 30 s
							// timeout is the final bound if this join never ends.
							<-holderDone
							holderJoined = true
						}
					}
					if contenderStarted && !contenderJoined {
						select {
						case <-contenderDone:
							contenderJoined = true
						case <-time.After(5 * time.Second):
							t.Error("CONTENTION_INSTRUMENT_INVALID_CONTENDER_JOIN_TIMEOUT")
							<-contenderDone
							contenderJoined = true
						}
					}
				}()
				blockingReader := func(ctx context.Context, agent, account string) (GateObservation, error) {
					select {
					case entered <- struct{}{}:
					default:
					}
					select {
					case <-releaseGate:
						return ready(ctx, agent, account)
					case <-ctx.Done():
						return GateObservation{}, ctx.Err()
					}
				}
				go func() { holderDone <- contentionRelease(ctx, blockingReader, now, nil) }()
				select {
				case <-entered:
				case <-time.After(5 * time.Second):
					t.Error("CONTENTION_INSTRUMENT_INVALID_GATE_NOT_ENTERED")
					return
				}
				contenderStarted = true
				go func() { contenderDone <- contentionRelease(ctx, ready, now, falseWitness) }()
				select {
				case <-falseWitness:
				case <-time.After(5 * time.Second):
					t.Error("CONTENTION_INSTRUMENT_INVALID_ACTUAL_FALSE_FLOCK_NOT_DELIVERED")
					return
				}
				// The delay starts only AFTER the actual false flock witness.
				timer := time.NewTimer(150 * time.Millisecond)
				<-timer.C
				release()
				select {
				case holder = <-holderDone:
					holderJoined = true
				case <-time.After(5 * time.Second):
					t.Error("CONTENTION_INSTRUMENT_INVALID_HOLDER_NOT_JOINED")
					return
				}
				select {
				case contender = <-contenderDone:
					contenderJoined = true
				case <-time.After(5 * time.Second):
					t.Error("CONTENTION_INSTRUMENT_INVALID_CONTENDER_NOT_JOINED")
					return
				}
			}
			// All workers are joined before any fatal assertions are possible.
			if holder.err != nil || contender.err != nil {
				t.Error("CONTENTION_ACTUAL_RELEASE_FAILED")
				return
			}
			if holder.report.Checked != 1 || holder.report.Released != 1 || holder.report.Failed != 0 || holder.report.StillPending != 0 || contender.report.Checked != 0 || contender.report.Released != 0 || contender.report.Failed != 0 || gateCalls.Load() != 1 {
				t.Error("CONTENTION_SINGLE_RELEASE_OR_GATE_COUNT_WRONG")
				return
			}
			outer, ok := contentionDeferredRow(t, holder)
			if !ok {
				return
			}
			waiting, ok := contentionDeferredRow(t, contender)
			if !ok {
				return
			}
			if len(holder.rows) != 2 || len(contender.rows) != 1 {
				t.Error("CONTENTION_NESTED_OBSERVATION_COUNT_WRONG")
				return
			}
			if contended {
				if contender.falseProbes < 1 || waiting.Attempts <= 1 || *outer.HoldNS < int64(150*time.Millisecond) || waiting.WaitNS < int64(150*time.Millisecond) {
					t.Errorf("CONTENTION_TIMED_WITNESS_NOT_MEASURED false_probes=%d attempts=%d hold_ns=%d wait_ns=%d", contender.falseProbes, waiting.Attempts, *outer.HoldNS, waiting.WaitNS)
					return
				}
			} else if holder.falseProbes != 0 || contender.falseProbes != 0 || outer.Attempts != 1 || waiting.Attempts != 1 {
				t.Error("CONTENTION_SEQUENTIAL_OPPOSITE_NOT_UNCONTENDED")
				return
			}
			// Unlock-return timestamp and the following acquisition can race by a
			// few instructions. Do not require cross-thread timestamp ordering
			// between those two post-syscall observations.
			if outer.AcquiredAt == nil || outer.ReleasedAt == nil || waiting.AcquiredAt == nil || outer.ReleasedAt.Before(*outer.AcquiredAt) || waiting.AcquiredAt.Before(*outer.AcquiredAt) {
				t.Error("CONTENTION_OBSERVATION_INTERVAL_INVALID")
				return
			}
			named, err := ListNamed()
			if err != nil || len(named) != 1 {
				t.Error("CONTENTION_EXACT_ONE_NAMED_MISSING")
				return
			}
			n := named[0]
			if n.ID != staged.ID || n.Name != staged.Name || n.Project != staged.Project || n.PreferenceKey != staged.PreferenceKey || n.Message != staged.Message || n.From != staged.From || n.FromProject != staged.FromProject || !reflect.DeepEqual(n.Options, staged.Options) || n.Outcome != OutcomeStored || !n.ExpiresAt.Equal(now.Add(NamedTTL)) {
				t.Error("CONTENTION_EXACT_NAMED_PAYLOAD_CHANGED")
				return
			}
			deferred, err := ListDeferred()
			if err != nil || len(deferred) != 1 || deferred[0].ID != staged.ID || deferred[0].Outcome != DeferredReleased || deferred[0].Message != "" || len(deferred[0].Options) != 0 {
				t.Error("CONTENTION_DEFERRED_TERMINAL_NOT_BODY_FREE")
				return
			}
			namedPath := filepath.Join(NamedDir(), staged.ID+".json")
			deferredPath := filepath.Join(DeferredDir(), staged.ID+".json")
			namedBefore, nerr := os.ReadFile(namedPath)
			deferredBefore, derr := os.ReadFile(deferredPath)
			if nerr != nil || derr != nil {
				t.Error("CONTENTION_DURABLE_PREIMAGE_READ_FAILED")
				return
			}
			rerun := contentionRelease(ctx, ready, now.Add(time.Second), nil)
			namedAfter, nerr := os.ReadFile(namedPath)
			deferredAfter, derr := os.ReadFile(deferredPath)
			if rerun.err != nil || rerun.report.Checked != 0 || gateCalls.Load() != 1 || nerr != nil || derr != nil || !bytes.Equal(namedBefore, namedAfter) || !bytes.Equal(deferredBefore, deferredAfter) {
				t.Error("CONTENTION_DURABLE_RERUN_NOT_IDEMPOTENT")
				return
			}
			t.Logf("MAILBOX_PRIVATE_CONTENTION arm=%s holder_hold_ns=%d contender_wait_ns=%d contender_attempts=%d false_probes=%d named_count=1 gate_calls=1 rerun_checked=0", name, *outer.HoldNS, waiting.WaitNS, waiting.Attempts, contender.falseProbes)
		})
	}
}
