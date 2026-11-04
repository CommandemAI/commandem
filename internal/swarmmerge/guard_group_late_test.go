//go:build darwin || linux

package swarmmerge

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// lateProbe models the measured Darwin behaviour: kill(-pgid,0) answers EPERM
// (unknown) for a while after Wait, then ESRCH. It never reports present.
func lateProbe(late time.Duration) func(int) string {
	start := time.Now()
	return func(int) string {
		if time.Since(start) < late {
			return "unknown"
		}
		return "absent"
	}
}

// The exact measured shape: indeterminate for longer than the old 100ms budget,
// then a real ESRCH. It must be admitted only because absence was observed.
func TestGuardGroupAfterWaitLateAbsenceBeyondOldBudget(t *testing.T) {
	got, obs := guardGroupObserveAfterWait(context.Background(), 4242, "unknown", guardGroupRetryDeadline, lateProbe(350*time.Millisecond))
	if got != "absent" {
		t.Fatalf("late but real absence refused: %s %s", got, obs.describe())
	}
	if obs.attempts < 2 || obs.attempts > guardGroupRetryMaxAttempts {
		t.Fatalf("attempts out of expected bounds: %d", obs.attempts)
	}
}

// Safety: a group that never resolves is still refused, retrying stays bounded
// by deadline and by attempt count, and the refusal describes itself.
func TestGuardGroupAfterWaitPersistentUnknownBoundedAndDescribed(t *testing.T) {
	calls := 0
	start := time.Now()
	got, obs := guardGroupObserveAfterWait(context.Background(), 4242, "unknown", 300*time.Millisecond, func(int) string { calls++; return "unknown" })
	if got != "unknown" || time.Since(start) > 3*time.Second || calls > guardGroupRetryMaxAttempts {
		t.Fatalf("persistent unknown not refused/bounded: got=%s calls=%d elapsed=%v", got, calls, time.Since(start))
	}
	if d := obs.describe(); !strings.HasPrefix(d, "unresolved ") || !strings.Contains(d, "retries=") || !strings.Contains(d, "elapsed_ms=") {
		t.Fatalf("unresolved refusal not self-describing: %q", d)
	}
	// With the deadline out of the picture the attempt cap alone bounds retrying.
	calls = 0
	oldDeadline := guardGroupRetryDeadline
	guardGroupRetryDeadline = time.Minute
	defer func() { guardGroupRetryDeadline = oldDeadline }()
	guardGroupObserveAfterWait(context.Background(), 4242, "unknown", time.Hour, func(int) string {
		calls++
		if calls > guardGroupRetryMaxAttempts+5 {
			return "absent"
		}
		return "unknown"
	})
	if calls != guardGroupRetryMaxAttempts {
		t.Fatalf("attempt cap not honored: %d", calls)
	}
}

func TestGuardGroupObservationDescribesPresent(t *testing.T) {
	got, obs := guardGroupObserveAfterWait(context.Background(), 4242, "present", guardGroupRetryDeadline, func(int) string { return "absent" })
	if got != "present" || !strings.HasPrefix(obs.describe(), "present ") {
		t.Fatalf("present not described: %s %q", got, obs.describe())
	}
}

// Engine level, the coordinator's sequence: two workers, the second's later
// commands see a group indeterminate for 350ms after Wait. Both must land.
// Not parallel-safe (swaps package probes).
func TestExecuteLateGroupAbsenceStillLandsBothWorkers(t *testing.T) {
	f := newEngineFixture(t)
	one := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"new_test.go": guardWeakTest}, f.gate("one", "test -f new_test.go || exit 8"))
	f.addWorker("two", one.command("rev-parse", "HEAD"), map[string]string{"implementation.txt": "healthy"}, f.gate("two", "test -f new_test.go || exit 8"))
	var mu sync.Mutex
	pids := map[int]time.Time{}
	order := 0
	old := executeGroupProbe
	executeGroupProbe = func(pid int) string {
		mu.Lock()
		first, ok := pids[pid]
		if !ok {
			order++
			first = time.Now()
			if order%5 == 0 {
				pids[pid] = first
			} else {
				pids[pid] = time.Time{}
			}
		}
		mu.Unlock()
		if !first.IsZero() && time.Since(first) < 350*time.Millisecond {
			return "unknown"
		}
		return guardGroupState(pid)
	}
	defer func() { executeGroupProbe = old }()
	result, err := Execute(context.Background(), f.request)
	requireEngineCompleted(t, result, err, 2)
}

// The same sequence with the OLD 100ms budget must refuse, proving the
// instrument discriminates (and that the refusal names the command and cause).
func TestExecuteLateGroupAbsenceRefusesUnderOldBudgetAndSaysWhy(t *testing.T) {
	oldDeadline := guardGroupRetryDeadline
	guardGroupRetryDeadline = 100 * time.Millisecond
	defer func() { guardGroupRetryDeadline = oldDeadline }()
	f := newEngineFixture(t)
	f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"a.txt": "a"}, f.gate("one", "true"))
	var mu sync.Mutex
	pids := map[int]time.Time{}
	oldProbe := executeGroupProbe
	executeGroupProbe = func(pid int) string {
		mu.Lock()
		first, ok := pids[pid]
		if !ok {
			first = time.Now()
			pids[pid] = first
		}
		mu.Unlock()
		if time.Since(first) < 350*time.Millisecond {
			return "unknown"
		}
		return guardGroupState(pid)
	}
	defer func() { executeGroupProbe = oldProbe }()
	result, err := Execute(context.Background(), f.request)
	if err == nil {
		t.Fatalf("old budget should have refused: %+v", result)
	}
	d := result.ReasonDetail
	for _, o := range result.Outcomes {
		if o.ReasonDetail != "" {
			d = o.ReasonDetail
		}
	}
	if d == "" || !strings.Contains(d, "command=") || !strings.Contains(d, "group=unresolved") || !strings.Contains(d, "errno_after=") {
		t.Fatalf("refusal not self-describing: reason=%q detail=%q", result.Reason, d)
	}
}
