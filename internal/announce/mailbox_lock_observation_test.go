package announce

// Deterministic observations use per-call dependencies rather than global hooks.

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/filelock"
)

func timingScope() mailboxLockScope {
	return mailboxLockScope{store: mailboxLockStoreNamed, operation: mailboxLockStageNamed}
}

// Time moves only in scripted TryLock/Sleep/body actions, never in observation.
func timingRuntime(t *testing.T) (string, *mailboxLockRuntime, *time.Time, *[]mailboxLockObservation) {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".mailbox.lck")
	now := time.Unix(10, 0)
	var observations []mailboxLockObservation
	var encoded bytes.Buffer
	var emitted atomic.Uint32
	rt := &mailboxLockRuntime{
		now:      func() time.Time { return now },
		sleep:    func(d time.Duration) { now = now.Add(d) },
		interval: func() time.Duration { return namedLockRetryInterval },
		tryLock:  func(*os.File) (bool, error) { return true, nil },
		unlock:   func(*os.File) error { return nil },
		close:    func(f *os.File) error { return f.Close() },
		observe: func(o mailboxLockObservation) error {
			encoded.Reset()
			if err := writeMailboxLockObservation(&encoded, &emitted, o); err != nil {
				t.Fatal(err)
			}
			line := bytes.TrimPrefix(encoded.Bytes(), []byte("commandem-mailbox-lock: "))
			var decoded mailboxLockObservation
			if err := json.Unmarshal(line, &decoded); err != nil {
				t.Fatal(err)
			}
			observations = append(observations, decoded)
			return nil
		},
	}
	return path, rt, &now, &observations
}

func TestMailboxLockObservationSeparatesWaitAndHold(t *testing.T) {
	for _, tc := range []struct {
		name       string
		wait, hold time.Duration
	}{
		{"wait120_hold4", 120 * time.Millisecond, 4 * time.Millisecond},
		{"wait0_hold120", 0, 120 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path, rt, clock, rows := timingRuntime(t)
			start := *clock
			tries, sleeps, releases := 0, 0, 0
			rt.tryLock = func(*os.File) (bool, error) {
				tries++
				return clock.Sub(start) >= tc.wait, nil
			}
			rt.sleep = func(d time.Duration) { sleeps++; *clock = clock.Add(d) }
			rt.unlock = func(*os.File) error { releases++; return nil }
			release, err := namedLockWithRuntime(path, timingScope(), rt)
			if err != nil {
				t.Fatal(err)
			}
			if len(*rows) != 0 {
				t.Fatal("observation emitted before release")
			}
			*clock = clock.Add(tc.hold) // delivered critical-section work
			release()
			if len(*rows) != 1 {
				t.Fatalf("observations=%d", len(*rows))
			}
			o := (*rows)[0]
			if o.WaitNS != int64(tc.wait) || o.HoldNS == nil || *o.HoldNS != int64(tc.hold) {
				t.Fatalf("wait_ns=%d hold_ns=%v; want wait=%d hold=%d", o.WaitNS, o.HoldNS, tc.wait, tc.hold)
			}
			wantSleeps := int(tc.wait / namedLockRetryInterval)
			if tc.wait%namedLockRetryInterval != 0 {
				t.Fatal("fixture requires interval-divisible wait")
			}
			if tries != wantSleeps+1 || sleeps != wantSleeps || o.Attempts != tries || releases != 1 {
				t.Fatalf("treatment not delivered: tries=%d sleeps=%d attempts=%d releases=%d", tries, sleeps, o.Attempts, releases)
			}
			if o.Acquire != "acquired" || o.Release != "released" || o.HoldLowerBound {
				t.Fatalf("unexpected closed outcome: %+v", o)
			}
		})
	}
}

func TestMailboxLockObservationTimeoutHasNoHoldOrBody(t *testing.T) {
	path, rt, clock, rows := timingRuntime(t)
	tries, sleeps, releases, body := 0, 0, 0, 0
	rt.tryLock = func(*os.File) (bool, error) {
		tries++
		*clock = clock.Add(namedLockRetryBudget)
		return false, nil
	}
	rt.sleep = func(time.Duration) { sleeps++ }
	rt.unlock = func(*os.File) error { releases++; return nil }
	release, err := namedLockWithRuntime(path, timingScope(), rt)
	if err == nil {
		body++
		release()
	}
	if !errors.Is(err, errNamedLockBusy) || release != nil {
		t.Fatalf("want existing busy error and no release: %v", err)
	}
	if len(*rows) != 1 {
		t.Fatalf("observations=%d", len(*rows))
	}
	o := (*rows)[0]
	if o.Acquire != "timed_out" || o.Release != "not_acquired" || o.HoldNS != nil || o.AcquiredAt != nil || o.ReleasedAt != nil || o.WaitNS != int64(namedLockRetryBudget) {
		t.Fatalf("timeout observation: %+v", o)
	}
	if tries != 1 || sleeps != 0 || releases != 0 || body != 0 || o.Attempts != 1 {
		t.Fatal("timeout entered body/release or changed retry actions")
	}
	data, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var encoded map[string]json.RawMessage
	if err := json.Unmarshal(data, &encoded); err != nil {
		t.Fatal(err)
	}
	if _, ok := encoded["hold_ns"]; ok {
		t.Fatal("non-acquisition encoded a hold value")
	}
}

func TestMailboxLockObservationUnlockFailureUsesLowerBound(t *testing.T) {
	path, rt, clock, rows := timingRuntime(t)
	releases, closes := 0, 0
	rt.unlock = func(*os.File) error {
		releases++
		*clock = clock.Add(100 * time.Millisecond) // failed syscall cannot prove this interval stayed held
		return errors.New("synthetic unlock private error")
	}
	rt.close = func(f *os.File) error {
		closes++
		*clock = clock.Add(300 * time.Millisecond) // must not inflate known-held lower bound
		return f.Close()
	}
	release, err := namedLockWithRuntime(path, timingScope(), rt)
	if err != nil {
		t.Fatal(err)
	}
	*clock = clock.Add(40 * time.Millisecond)
	release()
	if len(*rows) != 1 {
		t.Fatalf("observations=%d", len(*rows))
	}
	o := (*rows)[0]
	if o.Acquire != "acquired" || o.Release != "unlock_error" || !o.HoldLowerBound || o.HoldNS == nil || *o.HoldNS != int64(40*time.Millisecond) || o.ReleasedAt != nil || releases != 1 || closes != 1 {
		t.Fatalf("release lower-bound observation: %+v; releases=%d closes=%d", o, releases, closes)
	}
}

func TestMailboxLockObservationActualCallbackRunsAfterUnlockAndClose(t *testing.T) {
	path, rt, _, _ := timingRuntime(t)
	rt.now, rt.sleep, rt.tryLock, rt.unlock = time.Now, time.Sleep, filelock.TryLock, filelock.Unlock
	closed, callbacks := false, 0
	rt.close = func(f *os.File) error { err := f.Close(); closed = true; return err }
	rt.observe = func(o mailboxLockObservation) error {
		callbacks++
		if !closed {
			t.Error("callback preceded close")
		}
		other, err := os.OpenFile(path, os.O_RDWR, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		acquired, err := filelock.TryLock(other)
		if err != nil || !acquired {
			t.Fatalf("callback still observes held lock: acquired=%t err=%v", acquired, err)
		}
		if err := filelock.Unlock(other); err != nil {
			t.Fatal(err)
		}
		if o.Acquire != "acquired" || o.Release != "released" {
			t.Fatalf("callback record: %+v", o)
		}
		return nil
	}
	release, err := namedLockWithRuntime(path, timingScope(), rt)
	if err != nil {
		t.Fatal(err)
	}
	other, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	acquired, err := filelock.TryLock(other)
	if err != nil || acquired {
		other.Close()
		release()
		t.Fatalf("body did not hold actual lock: acquired=%t err=%v", acquired, err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
	release()
	if callbacks != 1 {
		t.Fatalf("callbacks=%d", callbacks)
	}
}

func TestMailboxLockObservationSinkErrorPreservesOperation(t *testing.T) {
	operationFailure := errors.New("synthetic operation failure")
	for _, wanted := range []error{nil, operationFailure} {
		path, rt, _, _ := timingRuntime(t)
		callbacks, bodies, releases := 0, 0, 0
		rt.observe = func(mailboxLockObservation) error { callbacks++; return io.ErrClosedPipe }
		rt.unlock = func(*os.File) error { releases++; return nil }
		output := filepath.Join(filepath.Dir(path), "body-output")
		operation := func() error {
			release, err := namedLockWithRuntime(path, timingScope(), rt)
			if err != nil {
				return err
			}
			defer release()
			bodies++
			if err := os.WriteFile(output, []byte("synthetic exact operation bytes"), 0o600); err != nil {
				return err
			}
			return wanted
		}
		got := operation()
		data, err := os.ReadFile(output)
		if err != nil {
			t.Fatal(err)
		}
		if got != wanted || callbacks != 1 || bodies != 1 || releases != 1 || string(data) != "synthetic exact operation bytes" {
			t.Fatalf("observer changed operation: result=%v callbacks=%d bodies=%d releases=%d", got, callbacks, bodies, releases)
		}
	}
}

func TestMailboxLockObservationClosedFieldsAndNoPrivateInput(t *testing.T) {
	path, rt, _, rows := timingRuntime(t)
	// The only source path remains outside the observation schema.
	path = filepath.Join(filepath.Dir(path), "synthetic-private-path-and-record-id")
	release, err := namedLockWithRuntime(path, timingScope(), rt)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if len(*rows) != 1 {
		t.Fatalf("observations=%d", len(*rows))
	}
	o := (*rows)[0]
	if o.Producer != "cli" || o.PID != os.Getpid() || o.Store != "named_mailbox" || o.Operation != "stage_named" {
		t.Fatalf("self attribution: %+v", o)
	}
	if o.ObservedAt.IsZero() || o.ObservedAt.Location() != time.UTC || o.AcquiredAt == nil || o.ReleasedAt == nil {
		t.Fatal("missing UTC correlation timestamps")
	}
	data, err := json.Marshal(o)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	wantKeys := []string{"schema_version", "producer", "pid", "store", "operation", "wait_ns", "hold_ns", "attempts", "acquire", "release", "hold_lower_bound", "observed_at", "acquired_at", "released_at"}
	if len(fields) != len(wantKeys) {
		t.Fatalf("unexpected field count: %s", data)
	}
	for _, key := range wantKeys {
		if _, ok := fields[key]; !ok {
			t.Fatalf("missing field %q", key)
		}
	}
	if strings.Contains(string(data), path) || strings.Contains(string(data), "synthetic-private") {
		t.Fatal("private source escaped schema")
	}
	for _, field := range []string{"Producer", "Store", "Operation", "Acquire", "Release"} {
		bad := o
		reflect.ValueOf(&bad).Elem().FieldByName(field).SetString("synthetic-private-message-or-error")
		var output bytes.Buffer
		var emitted atomic.Uint32
		if err := writeMailboxLockObservation(&output, &emitted, bad); err == nil || output.Len() != 0 {
			t.Fatalf("unknown %s category reached sink: err=%v bytes=%d", field, err, output.Len())
		}
	}
}

func TestMailboxLockObservationOptInAndEmissionCap(t *testing.T) {
	for _, value := range []string{"", "0", "true", " 1", "1 ", "yes"} {
		t.Setenv("COMMANDEM_TRACE_MAILBOX_LOCKS", value)
		if mailboxLockRuntimeForTrace() != nil {
			t.Fatalf("nonexact opt-in %q enabled production trace", value)
		}
	}
	t.Setenv("COMMANDEM_TRACE_MAILBOX_LOCKS", "1")
	if mailboxLockRuntimeForTrace() == nil {
		t.Fatal("exact opt-in did not enable trace")
	}
	path, rt, _, rows := timingRuntime(t)
	release, err := namedLockWithRuntime(path, timingScope(), rt)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if len(*rows) != 1 {
		t.Fatalf("observations=%d", len(*rows))
	}
	o := (*rows)[0]
	var emitted atomic.Uint32
	var output bytes.Buffer
	for i := 0; i < 260; i++ {
		if err := writeMailboxLockObservation(&output, &emitted, o); err != nil {
			t.Fatal(err)
		}
	}
	if lines := bytes.Count(output.Bytes(), []byte("\n")); lines != 256 {
		t.Fatalf("persisted rows=%d; want cap256", lines)
	}
	var failed atomic.Uint32
	writer := &timingFailingWriter{}
	for i := 0; i < 260; i++ {
		_ = writeMailboxLockObservation(writer, &failed, o)
	}
	if writer.calls != 256 {
		t.Fatalf("failing sink attempts=%d; want cap256", writer.calls)
	}
}

type timingFailingWriter struct{ calls int }

func (w *timingFailingWriter) Write([]byte) (int, error) {
	w.calls++
	return 0, io.ErrClosedPipe
}
