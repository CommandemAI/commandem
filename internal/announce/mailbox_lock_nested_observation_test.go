package announce

// Exercise nested lock lifetimes through the actual deferred-release body.

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func nestedLockAvailable(t *testing.T, path string) bool {
	t.Helper()
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal("NESTED_PROBE_OPEN_FAILED")
	}
	defer file.Close()
	acquired, err := filelock.TryLock(file)
	if err != nil {
		t.Fatal("NESTED_PROBE_FLOCK_FAILED")
	}
	if acquired {
		if err := filelock.Unlock(file); err != nil {
			t.Fatal("NESTED_PROBE_UNLOCK_FAILED")
		}
	}
	return acquired
}

func nestedTrace(rt *mailboxLockRuntime, observe func(mailboxLockObservation) error) *mailboxLockTrace {
	trace := &mailboxLockTrace{runtime: rt, observe: observe, records: make([]mailboxLockObservation, 0, maxMailboxLockObservations)}
	rt.observe = trace.append
	return trace
}

func TestMailboxLockObservationDeferredReleaseFlushesAfterAllLocks(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_TRACE_MAILBOX_LOCKS", "0")
	now := time.Now().UTC()
	binding := NameBinding{Name: "nested", Project: "Fixture", PreferenceKey: "Fixture", CreatedAt: now}
	if _, err := SetName(binding); err != nil {
		t.Fatal("NESTED_SETUP_BINDING_FAILED")
	}
	request := Record{ID: "nested-note", Project: "Fixture", Message: "synthetic exact nested payload", Options: []string{"continue"}}
	staged, err := StageDeferred(binding.Name, request, "codex", "", DefaultGateThreshold, now)
	if err != nil {
		t.Fatal("NESTED_SETUP_STAGE_FAILED")
	}
	outerPath := filepath.Join(DeferredDir(), ".mailbox.lck")
	innerPath := filepath.Join(NamedDir(), ".mailbox.lck")
	var rows []mailboxLockObservation
	rt := &mailboxLockRuntime{now: time.Now, sleep: time.Sleep, tryLock: filelock.TryLock, unlock: filelock.Unlock, close: (*os.File).Close}
	trace := nestedTrace(rt, func(o mailboxLockObservation) error {
		// This is the actual collector flush callback, not a later replay.
		if !nestedLockAvailable(t, outerPath) || !nestedLockAvailable(t, innerPath) {
			t.Fatal("NESTED_SINK_RAN_UNDER_HELD_LOCK")
		}
		rows = append(rows, o)
		return nil
	})
	gateCalls := 0
	reader := func(_ context.Context, agent, account string) (GateObservation, error) {
		gateCalls++
		if agent != "codex" || account != "" {
			t.Fatal("NESTED_GATE_INPUT_INVALID")
		}
		if nestedLockAvailable(t, outerPath) {
			t.Fatal("NESTED_OUTER_HELD_CONTROL_NOT_DELIVERED")
		}
		if len(rows) != 0 {
			t.Fatal("NESTED_SINK_EMITTED_BEFORE_GATE")
		}
		return GateObservation{Agent: agent, Account: account, ObservedAt: now, Windows: []GateWindow{{Name: "weekly", UsedPercent: 10}}}, nil
	}
	report, err := releaseDeferredWithTrace(context.Background(), reader, now, trace)
	if err != nil {
		t.Fatal("NESTED_RELEASE_PIPELINE_FAILED")
	}
	if gateCalls != 1 || report.Checked != 1 || report.Released != 1 || report.StillPending != 0 || report.Failed != 0 {
		t.Fatal("NESTED_RELEASE_TREATMENT_NOT_DELIVERED")
	}
	if len(rows) != 2 {
		t.Fatalf("NESTED_OBSERVATION_COUNT: got=%d want=2", len(rows))
	}
	if rows[0].Store != "deferred_mailbox" || rows[0].Operation != "release_deferred" || rows[1].Store != "named_mailbox" || rows[1].Operation != "stage_named" {
		t.Fatal("NESTED_OBSERVATION_ORDER_INVALID")
	}
	for _, o := range rows {
		if o.Acquire != "acquired" || o.Release != "released" || o.HoldNS == nil || o.HoldLowerBound {
			t.Fatal("NESTED_OBSERVATION_OUTCOME_INVALID")
		}
	}
	named, err := ListNamed()
	if err != nil || len(named) != 1 || named[0].ID != staged.ID || named[0].Message != staged.Message || named[0].Outcome != OutcomeStored || len(named[0].Options) != 1 || named[0].Options[0] != "continue" {
		t.Fatal("NESTED_NAMED_EXACT_PAYLOAD_NOT_STORED")
	}
	deferred, err := ListDeferred()
	if err != nil || len(deferred) != 1 || deferred[0].ID != staged.ID || deferred[0].Outcome != DeferredReleased || deferred[0].Message != "" || len(deferred[0].Options) != 0 {
		t.Fatal("NESTED_DEFERRED_TERMINAL_NOT_CONTENT_FREE")
	}
}

func TestMailboxLockObservationCollectorExcludesSinkTimeFromNestedHolds(t *testing.T) {
	root := t.TempDir()
	outerPath, innerPath := filepath.Join(root, "outer.lck"), filepath.Join(root, "inner.lck")
	clock := time.Unix(10, 0)
	var rows []mailboxLockObservation
	rt := &mailboxLockRuntime{
		now:     func() time.Time { return clock },
		sleep:   func(time.Duration) { t.Fatal("NESTED_SYNTHETIC_UNEXPECTED_SLEEP") },
		tryLock: filelock.TryLock, unlock: filelock.Unlock, close: (*os.File).Close,
	}
	trace := nestedTrace(rt, func(o mailboxLockObservation) error {
		if !nestedLockAvailable(t, outerPath) || !nestedLockAvailable(t, innerPath) {
			t.Fatal("NESTED_SYNTHETIC_FLUSH_BEFORE_UNWIND")
		}
		rows = append(rows, o)
		clock = clock.Add(time.Second) // delivered post-release sink work
		return nil
	})
	outerRelease, err := namedLockWithRuntime(outerPath, mailboxLockScope{store: mailboxLockStoreDeferred, operation: mailboxLockReleaseDeferred}, rt)
	if err != nil {
		t.Fatal("NESTED_SYNTHETIC_OUTER_ACQUIRE_FAILED")
	}
	outerReleased := false
	t.Cleanup(func() {
		if !outerReleased {
			outerRelease()
		}
	})
	innerRelease, err := namedLockWithRuntime(innerPath, mailboxLockScope{store: mailboxLockStoreNamed, operation: mailboxLockStageNamed}, rt)
	if err != nil {
		t.Fatal("NESTED_SYNTHETIC_INNER_ACQUIRE_FAILED")
	}
	innerReleased := false
	t.Cleanup(func() {
		if !innerReleased {
			innerRelease()
		}
	})
	if nestedLockAvailable(t, outerPath) || nestedLockAvailable(t, innerPath) {
		t.Fatal("NESTED_SYNTHETIC_BOTH_HELD_CONTROL_FAILED")
	}
	clock = clock.Add(4 * time.Millisecond)
	innerRelease()
	innerReleased = true
	if len(rows) != 0 || nestedLockAvailable(t, outerPath) || !nestedLockAvailable(t, innerPath) {
		t.Fatal("NESTED_SYNTHETIC_INNER_UNWIND_BOUNDARY_INVALID")
	}
	clock = clock.Add(6 * time.Millisecond)
	outerRelease()
	outerReleased = true
	if len(rows) != 0 || !nestedLockAvailable(t, outerPath) || !nestedLockAvailable(t, innerPath) {
		t.Fatal("NESTED_SYNTHETIC_OUTER_UNWIND_BOUNDARY_INVALID")
	}
	trace.flush()
	if len(rows) != 2 {
		t.Fatalf("NESTED_SYNTHETIC_OBSERVATIONS: got=%d want=2", len(rows))
	}
	if rows[0].Operation != "release_deferred" || rows[0].HoldNS == nil || *rows[0].HoldNS != int64(10*time.Millisecond) || rows[1].Operation != "stage_named" || rows[1].HoldNS == nil || *rows[1].HoldNS != int64(4*time.Millisecond) {
		t.Fatal("NESTED_SYNTHETIC_HOLD_INCLUDES_SINK_OR_WRONG_SCOPE")
	}
	if !clock.Equal(time.Unix(10, 0).Add(2010 * time.Millisecond)) {
		t.Fatal("NESTED_SYNTHETIC_SINK_WORK_NOT_DELIVERED")
	}
}

func TestMailboxLockObservationCollectorSaturationPreservesOuterFirst(t *testing.T) {
	clock := time.Unix(10, 0).UTC()
	rt := &mailboxLockRuntime{now: func() time.Time { return clock }}
	var rows []mailboxLockObservation
	var budget atomic.Uint32
	budget.Store(255) // one actual process-emission slot remains
	var partialOutput bytes.Buffer
	trace := nestedTrace(rt, func(o mailboxLockObservation) error {
		rows = append(rows, o)
		return writeMailboxLockObservation(&partialOutput, &budget, o)
	})
	for i := int64(1); i <= 256; i++ {
		hold := i // synthetic duration ordinal distinguishes retention/order
		o := mailboxLockObservation{SchemaVersion: 1, Producer: "cli", PID: os.Getpid(), Store: "named_mailbox", Operation: "stage_named", WaitNS: 0, HoldNS: &hold, Attempts: 1, Acquire: "acquired", Release: "released", ObservedAt: clock, AcquiredAt: &clock, ReleasedAt: &clock}
		if err := trace.append(o); err != nil {
			t.Fatal("NESTED_SATURATION_APPEND_FAILED")
		}
	}
	outerHold := int64(1000)
	outer := mailboxLockObservation{SchemaVersion: 1, Producer: "cli", PID: os.Getpid(), Store: "deferred_mailbox", Operation: "release_deferred", WaitNS: 0, HoldNS: &outerHold, Attempts: 1, Acquire: "acquired", Release: "released", ObservedAt: clock, AcquiredAt: &clock, ReleasedAt: &clock}
	if err := trace.append(outer); err != nil {
		t.Fatal("NESTED_SATURATION_OUTER_APPEND_FAILED")
	}
	if len(trace.records) != 256 || len(rows) != 0 {
		t.Fatal("NESTED_COLLECTOR_UNBOUNDED_OR_EARLY_EMISSION")
	}
	trace.flush()
	if len(rows) != 256 || rows[0].Operation != "release_deferred" || rows[0].HoldNS == nil || *rows[0].HoldNS != 1000 {
		t.Fatal("NESTED_SATURATION_LOST_OUTER_OR_ORDER")
	}
	for i, o := range rows[1:] {
		if o.Operation != "stage_named" || o.HoldNS == nil || *o.HoldNS != int64(255-i) {
			t.Fatal("NESTED_SATURATION_INNER_RETENTION_ORDER_INVALID")
		}
	}
	if bytes.Count(partialOutput.Bytes(), []byte("\n")) != 1 || !bytes.Contains(partialOutput.Bytes(), []byte(`"operation":"release_deferred"`)) {
		t.Fatal("NESTED_LAST_PROCESS_SLOT_DID_NOT_PRESERVE_OUTER")
	}
	var exhausted atomic.Uint32
	exhausted.Store(256)
	var output bytes.Buffer
	for _, o := range rows {
		if err := writeMailboxLockObservation(&output, &exhausted, o); err != nil {
			t.Fatal("NESTED_EXHAUSTED_BUDGET_SINK_FAILED")
		}
	}
	if output.Len() != 0 {
		t.Fatal("NESTED_EXHAUSTED_PROCESS_BUDGET_EMITTED_OUTPUT")
	}
}
