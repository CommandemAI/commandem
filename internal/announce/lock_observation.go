package announce

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync/atomic"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// All labels are closed enums: a diagnostic cannot accidentally copy a path,
// note, tab, account, or foreign holder identity into its output.
type mailboxLockStore uint8

const (
	mailboxLockStoreUnknown mailboxLockStore = iota
	mailboxLockStoreNames
	mailboxLockStoreNamed
	mailboxLockStoreDeferred
)

type mailboxLockOperation uint8

const (
	mailboxLockOperationUnknown mailboxLockOperation = iota
	mailboxLockSetName
	mailboxLockStageNamed
	mailboxLockStageDeferred
	mailboxLockReleaseDeferred
	mailboxLockStageAutoResume
	mailboxLockReleaseAutoResume
	mailboxLockCancelAutoResume
)

type mailboxLockScope struct {
	store     mailboxLockStore
	operation mailboxLockOperation
}

func (s mailboxLockStore) label() string {
	switch s {
	case mailboxLockStoreNames:
		return "names"
	case mailboxLockStoreNamed:
		return "named_mailbox"
	case mailboxLockStoreDeferred:
		return "deferred_mailbox"
	default:
		return "unknown"
	}
}

func (o mailboxLockOperation) label() string {
	switch o {
	case mailboxLockSetName:
		return "set_name"
	case mailboxLockStageNamed:
		return "stage_named"
	case mailboxLockStageDeferred:
		return "stage_deferred"
	case mailboxLockReleaseDeferred:
		return "release_deferred"
	case mailboxLockStageAutoResume:
		return "stage_auto_resume"
	case mailboxLockReleaseAutoResume:
		return "release_auto_resume"
	case mailboxLockCancelAutoResume:
		return "cancel_auto_resume"
	default:
		return "unknown"
	}
}

// HoldNS is absent when acquisition never succeeded. A failed unlock reports
// only a lower bound before that attempt; close still runs before emission.
// These observations describe this process only, never another lock owner.
type mailboxLockObservation struct {
	SchemaVersion  int        `json:"schema_version"`
	ObservedAt     time.Time  `json:"observed_at"`
	AcquiredAt     *time.Time `json:"acquired_at,omitempty"`
	ReleasedAt     *time.Time `json:"released_at,omitempty"`
	Producer       string     `json:"producer"`
	PID            int        `json:"pid"`
	Store          string     `json:"store"`
	Operation      string     `json:"operation"`
	WaitNS         int64      `json:"wait_ns"`
	HoldNS         *int64     `json:"hold_ns,omitempty"`
	Attempts       int        `json:"attempts"`
	Acquire        string     `json:"acquire"`
	Release        string     `json:"release"`
	HoldLowerBound bool       `json:"hold_lower_bound"`
}

// Dependencies belong to one call, never mutable package test hooks. A nil
// runtime preserves the unobserved path: no diagnostic clocks, JSON, or I/O.
type mailboxLockRuntime struct {
	now      func() time.Time
	sleep    func(time.Duration)
	interval func() time.Duration
	tryLock  func(*os.File) (bool, error)
	unlock   func(*os.File) error
	close    func(*os.File) error
	observe  func(mailboxLockObservation) error
}

const maxMailboxLockObservations = 256

var mailboxLockObservationsEmitted atomic.Uint32

func mailboxLockRuntimeForTrace() *mailboxLockRuntime {
	if os.Getenv("COMMANDEM_TRACE_MAILBOX_LOCKS") != "1" {
		return nil
	}
	return &mailboxLockRuntime{
		now: time.Now, sleep: time.Sleep, tryLock: filelock.TryLock,
		unlock: filelock.Unlock, close: (*os.File).Close,
		observe: func(o mailboxLockObservation) error {
			return writeMailboxLockObservation(mailboxLockStderrWriter{}, &mailboxLockObservationsEmitted, o)
		},
	}
}

// Reserve a bounded per-process diagnostic slot even when the writer fails.
// One synchronous stderr write happens after unlock AND close. Opting in can
// delay the caller after its operation releases all locks. Production operations
// collect bounded snapshots and flush only after all their release defers finish.
func writeMailboxLockObservation(w io.Writer, emitted *atomic.Uint32, o mailboxLockObservation) error {
	if !validMailboxLockObservation(o) {
		return errors.New("announce: invalid mailbox lock observation")
	}
	for {
		count := emitted.Load()
		if count >= maxMailboxLockObservations {
			return nil
		}
		if emitted.CompareAndSwap(count, count+1) {
			break
		}
	}
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	line := append([]byte("commandem-mailbox-lock: "), data...)
	line = append(line, '\n')
	_, err = w.Write(line)
	return err
}

type mailboxLockAttempt struct {
	runtime    *mailboxLockRuntime
	record     mailboxLockObservation
	acquiredAt time.Time
}

func newMailboxLockAttempt(scope mailboxLockScope, rt *mailboxLockRuntime) *mailboxLockAttempt {
	if rt == nil {
		return nil
	}
	return &mailboxLockAttempt{runtime: rt, record: mailboxLockObservation{
		SchemaVersion: 1, Producer: "cli", PID: os.Getpid(),
		Store: scope.store.label(), Operation: scope.operation.label(),
		Release: "not_acquired",
	}}
}

// Use the same polling engine as the unobserved path. The clock wrapper
// captures that engine's endpoint without an extra clock read or changed
// try/deadline/sleep order. A per-call interval is only for deterministic tests;
// production uses the existing jitter supplier and budget.
func (a *mailboxLockAttempt) tryLockRetrying(f *os.File) (bool, error) {
	interval := a.runtime.interval
	if interval == nil {
		interval = namedLockRetryIntervalJitter
	}
	var endpoint time.Time
	now := func() time.Time {
		endpoint = a.runtime.now()
		return endpoint
	}
	locked, stats, err := namedPollForLock(namedLockRetryBudget, interval, now, a.runtime.sleep,
		func() (bool, error) { return a.runtime.tryLock(f) })
	a.record.Attempts = stats.Attempts
	a.record.WaitNS = stats.Elapsed.Nanoseconds()
	if locked {
		a.acquiredAt = endpoint
		acquired := endpoint.UTC()
		a.record.AcquiredAt = &acquired
	}
	return locked, err
}

func (a *mailboxLockAttempt) emit(acquire string) {
	if a != nil {
		a.record.Acquire = acquire
		a.record.ObservedAt = a.runtime.now().UTC()
		_ = a.runtime.observe(a.record)
	}
}

func (a *mailboxLockAttempt) closeUnacquired(f *os.File, acquire string) {
	if a == nil {
		_ = f.Close()
		return
	}
	if err := a.runtime.close(f); err != nil {
		a.record.Release = "close_error"
	}
	a.emit(acquire)
}

func (a *mailboxLockAttempt) release(f *os.File, acquire string) {
	if a == nil {
		_ = filelock.Unlock(f)
		_ = f.Close()
		return
	}
	// If unlock fails, only the interval before the call is a proven lower
	// bound. Measuring through close would incorrectly claim time after release.
	beforeUnlock := a.runtime.now()
	unlockErr := a.runtime.unlock(f)
	hold := beforeUnlock.Sub(a.acquiredAt).Nanoseconds()
	if unlockErr == nil {
		released := a.runtime.now()
		hold = released.Sub(a.acquiredAt).Nanoseconds()
		stamp := released.UTC()
		a.record.ReleasedAt = &stamp
	}
	closeErr := a.runtime.close(f)
	a.record.HoldNS = &hold
	a.record.HoldLowerBound = unlockErr != nil
	switch {
	case unlockErr != nil && closeErr != nil:
		a.record.Release = "unlock_and_close_error"
	case unlockErr != nil:
		a.record.Release = "unlock_error"
	case closeErr != nil:
		a.record.Release = "close_error"
	default:
		a.record.Release = "released"
	}
	a.emit(acquire)
}

// Even direct sink callers cannot supply free-form categorical text. Timestamps
// are observation metadata, not provider/session data or inferred holder state.
func validMailboxLockObservation(o mailboxLockObservation) bool {
	if o.SchemaVersion != 1 || o.Producer != "cli" || o.PID != os.Getpid() || o.WaitNS < 0 ||
		(o.HoldNS != nil && *o.HoldNS < 0) || o.Attempts < 0 {
		return false
	}
	switch o.Store {
	case "unknown", "names", "named_mailbox", "deferred_mailbox":
	default:
		return false
	}
	switch o.Operation {
	case "unknown", "set_name", "stage_named", "stage_deferred", "release_deferred", "stage_auto_resume", "release_auto_resume", "cancel_auto_resume":
	default:
		return false
	}
	switch o.Acquire {
	case "acquired", "timed_out", "error", "refused":
	default:
		return false
	}
	switch o.Release {
	case "released", "not_acquired", "unlock_error", "close_error", "unlock_and_close_error":
	default:
		return false
	}
	return true
}

// A trace belongs to one public operation and is shared with nested helpers.
// Allocate its bounded snapshot buffer before acquiring any operation lock.
// No encoding or external observer runs while any operation lock remains held.
type mailboxLockTrace struct {
	runtime *mailboxLockRuntime
	observe func(mailboxLockObservation) error
	records []mailboxLockObservation
}

func newMailboxLockTrace() *mailboxLockTrace {
	rt := mailboxLockRuntimeForTrace()
	if rt == nil {
		return nil
	}
	trace := &mailboxLockTrace{runtime: rt, observe: rt.observe,
		records: make([]mailboxLockObservation, 0, maxMailboxLockObservations)}
	rt.observe = trace.append
	return trace
}

func (t *mailboxLockTrace) append(o mailboxLockObservation) error {
	if len(t.records) < maxMailboxLockObservations {
		t.records = append(t.records, o)
	} else {
		// Keep the first 255 completions and the newest completion. The last
		// release is the outermost lock whose hold includes the whole pass.
		t.records[len(t.records)-1] = o
	}
	return nil
}

func (t *mailboxLockTrace) lockRuntime() *mailboxLockRuntime {
	if t == nil {
		return nil
	}
	return t.runtime
}

func (t *mailboxLockTrace) flush() {
	if t == nil {
		return
	}
	// Reverse completion order prioritizes the outermost holder before inner
	// observations consume any remaining process budget. If that budget was
	// already exhausted by earlier operations, this operation emits nothing.
	for i := len(t.records) - 1; i >= 0; i-- {
		o := t.records[i]
		// The sink observation time is after every operation lock is released;
		// acquired_at/released_at retain their separate holder window times.
		o.ObservedAt = t.runtime.now().UTC()
		_ = t.observe(o)
	}
	t.records = t.records[:0]
}
