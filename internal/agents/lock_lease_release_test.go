package agents

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/CommandemAI/commandem/internal/filelock"
)

// Direct retirement controls complement the sibling actual held-child probe.
// No provider, web server, account resolver or HOME override is involved.
type lockLeaseFixture struct {
	t         *testing.T
	path      string
	project   string
	other     string
	procStart string
	sentinel  os.FileInfo
	home      string
}

func newLockLeaseFixture(t *testing.T) *lockLeaseFixture {
	t.Helper()
	root := t.TempDir()
	support := filepath.Join(root, "support")
	f := &lockLeaseFixture{t: t, path: filepath.Join(support, "agents.lock"),
		project: filepath.Join(root, "project"), other: filepath.Join(root, "other-project"), home: os.Getenv("HOME")}
	for _, dir := range []string{support, f.project, f.other} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("COMMANDEM_MAX_AGENTS", "")
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "")
	f.procStart = ProcLstart(os.Getpid())
	if f.procStart == "" {
		t.Fatal("instrument_invalid: actual process start identity unavailable")
	}
	// Establish a real regular sentinel and prove the lock works on this exact
	// fixture inode before AcquireAt. A missing-parent fallback is not evidence.
	// internal/filelock (not a raw syscall.Flock) so this preflight compiles and
	// runs on Windows too -- it already has a real LockFileEx-backed
	// implementation (filelock_windows.go), unlike the process-group /
	// named-pipe primitives this task's sibling fixes had to isolate instead.
	file, err := os.OpenFile(f.path+".lck", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	f.sentinel, err = file.Stat()
	if err != nil || !f.sentinel.Mode().IsRegular() {
		t.Fatal("instrument_invalid: lock sentinel is not a regular owned fixture")
	}
	if ok, err := filelock.TryLock(file); err != nil || !ok {
		t.Fatalf("instrument_invalid: fixture lock preflight failed: ok=%v err=%v", ok, err)
	}
	if err := filelock.Unlock(file); err != nil {
		t.Fatalf("instrument_invalid: fixture lock preflight unlock failed: %v", err)
	}
	t.Cleanup(func() {
		// Per-acquisition cleanups are registered later, so they drain first.
		if live := f.live(); len(live) != 0 {
			t.Errorf("instrument_invalid: owned acquisitions did not drain: %+v", live)
		}
		if os.Getenv("HOME") != f.home {
			t.Error("instrument_invalid: fixture changed HOME")
		}
	})
	return f
}

func (f *lockLeaseFixture) live() []holder {
	f.t.Helper()
	var result []holder
	if err := withFileLock(f.path, func() {
		result = append([]holder(nil), readLiveHolders(f.path)...)
	}); err != nil {
		f.t.Fatalf("instrument_invalid: fixture ledger read failed: %v", err)
	}
	info, err := os.Stat(f.path + ".lck")
	if err != nil || !os.SameFile(f.sentinel, info) {
		f.t.Fatal("instrument_invalid: permanent lock sentinel disappeared or changed inode")
	}
	return result
}

func lockLeaseContains(hs []holder, wanted holder) bool {
	for _, entry := range hs {
		if reflect.DeepEqual(entry, wanted) {
			return true
		}
	}
	return false
}

func (f *lockLeaseFixture) acquire(key, label, task string) (func(), holder) {
	f.t.Helper()
	before := f.live()
	release, err := AcquireAt(f.path, key, label, task)
	if err != nil || release == nil {
		f.t.Fatalf("instrument_invalid: required healthy acquisition failed: %v", err)
	}
	f.t.Cleanup(release)
	after := f.live()
	if len(after) != len(before)+1 {
		f.t.Fatalf("instrument_invalid: actual acquisition did not append exactly one holder: before=%+v after=%+v", before, after)
	}
	for _, entry := range before {
		if !lockLeaseContains(after, entry) {
			f.t.Fatal("instrument_invalid: admission changed a previously captured holder")
		}
	}
	var added []holder
	for _, entry := range after {
		if !lockLeaseContains(before, entry) {
			added = append(added, entry)
		}
	}
	if len(added) != 1 {
		f.t.Fatal("instrument_invalid: full original holder tuples cannot distinguish the acquisitions")
	}
	h := added[0]
	if h.PID != os.Getpid() || h.Key != key || h.Project != label || h.Task != task ||
		h.ProcStarted != f.procStart || h.StartedAt.IsZero() {
		f.t.Fatalf("instrument_invalid: actual saved holder tuple was not delivered: %+v", h)
	}
	f.t.Logf("acquired_fixture_holder pid_is_test=%t key=%q project=%q task=%q started_at=%s proc_started=%q",
		h.PID == os.Getpid(), h.Key, h.Project, h.Task, h.StartedAt, h.ProcStarted)
	return release, h
}

func TestLockLeaseReleaseSameProcessSameKeyRetainsExactSibling(t *testing.T) {
	f := newLockLeaseFixture(t)
	const label, task = "lease-fixture", "chat:codex:FixturePrimary"
	releaseA, a := f.acquire(f.project, label, task)
	releaseB, b := f.acquire(f.project, label, task)
	before := f.live()
	if len(before) != 2 || !lockLeaseContains(before, a) || !lockLeaseContains(before, b) || reflect.DeepEqual(a, b) {
		t.Fatal("instrument_invalid: same-PID/key/exact-task A+B were not independently witnessed")
	}

	releaseA()
	afterA := f.live()
	bRetained := reflect.DeepEqual(afterA, []holder{b})
	t.Logf("lease_retirement_verdict same_pid_same_key_same_task=true before=%d after_a=%d exact_b_retained=%t", len(before), len(afterA), bRetained)
	if !bRetained {
		// Expected original-source RED must not bypass the other observations
		// or explicit owned drain by terminating this test immediately.
		t.Errorf("lease_retirement_violation: releasing only A did not retain exact still-owned B: got=%+v want=%+v", afterA, b)
	}
	releaseA()
	if afterRepeat := f.live(); !reflect.DeepEqual(afterA, afterRepeat) {
		t.Errorf("lease_retirement_violation: repeated A release changed the remaining ledger: before=%+v after=%+v", afterA, afterRepeat)
	}

	// A new acquisition must survive an OLD already-released closure, even
	// when every provider/account/task/key/PID label is identical.
	releaseC, c := f.acquire(f.project, label, task)
	beforeOldA := f.live()
	releaseA()
	afterOldA := f.live()
	if !lockLeaseContains(afterOldA, c) || !reflect.DeepEqual(beforeOldA, afterOldA) {
		t.Errorf("lease_retirement_violation: old A release retired or changed the newer replacement: before=%+v after=%+v", beforeOldA, afterOldA)
	}
	t.Logf("old_release_verdict replacement_retained=%t ledger_unchanged=%t", lockLeaseContains(afterOldA, c), reflect.DeepEqual(beforeOldA, afterOldA))

	releaseC()
	releaseB()
	releaseA()
	if got := f.live(); len(got) != 0 {
		t.Errorf("instrument_invalid: explicit A/B/replacement drain left holders: %+v", got)
	}
}

func TestLockLeaseReleaseDistinctDirectoryRetainsExactSibling(t *testing.T) {
	f := newLockLeaseFixture(t)
	releaseA, _ := f.acquire(f.project, "lease-fixture", "chat:codex:FixturePrimary")
	releaseB, b := f.acquire(f.other, "other-lease-fixture", "chat:codex:FixturePrimary")
	releaseA()
	if got := f.live(); !reflect.DeepEqual(got, []holder{b}) {
		t.Errorf("positive_control_failure: releasing a different directory changed B: got=%+v want=%+v", got, b)
	}
	releaseA()
	if got := f.live(); !reflect.DeepEqual(got, []holder{b}) {
		t.Errorf("positive_control_failure: repeated distinct-directory release changed B: %+v", got)
	}
	releaseB()
	if got := f.live(); len(got) != 0 {
		t.Errorf("instrument_invalid: distinct-directory owned drain left holders: %+v", got)
	}
}

func lockLeaseCapRefusal(t *testing.T, f *lockLeaseFixture, key string, wanted holder, global bool) {
	t.Helper()
	before := f.live()
	release, err := AcquireAt(f.path, key, "refused-lease-fixture", "chat:codex:FixturePrimary")
	if release != nil {
		t.Cleanup(release)
		release()
	}
	var busy *ErrBusy
	if !errors.As(err, &busy) {
		t.Errorf("positive_control_failure: authoritative cap did not refuse with typed ErrBusy: %v", err)
	} else {
		if busy.Global != global || busy.Limit != 1 || busy.Project != wanted.Project || busy.Task != wanted.Task ||
			busy.PID != wanted.PID || !busy.Since.Equal(wanted.StartedAt) || len(busy.Active) != 1 ||
			busy.Active[0].Task != wanted.Task || busy.Active[0].PID != wanted.PID || !busy.Active[0].Since.Equal(wanted.StartedAt) {
			t.Errorf("positive_control_failure: cap refusal changed exact oldest/live-holder metadata: %+v", busy)
		}
		var quota *QuotaExhaustedError
		if errors.As(ClassifyQuotaError("codex", "FixturePrimary", err), &quota) {
			t.Error("positive_control_failure: local capacity refusal became provider quota")
		}
	}
	if got := f.live(); !reflect.DeepEqual(before, got) {
		t.Errorf("positive_control_failure: refused admission changed the held ledger: before=%+v after=%+v", before, got)
	}
}

func TestLockLeaseReleaseExplicitProjectCapStillAuthoritative(t *testing.T) {
	f := newLockLeaseFixture(t)
	t.Setenv("COMMANDEM_MAX_AGENTS_PER_PROJECT", "1")
	releaseA, a := f.acquire(f.project, "lease-fixture", "chat:codex:FixturePrimary")
	lockLeaseCapRefusal(t, f, f.project, a, false)
	releaseA()
	releaseB, _ := f.acquire(f.project, "replacement-lease-fixture", "chat:codex:FixturePrimary")
	releaseB()
	if got := f.live(); len(got) != 0 {
		t.Errorf("instrument_invalid: explicit project-cap drain left holders: %+v", got)
	}
}

func TestLockLeaseReleaseExplicitGlobalCapStillAuthoritative(t *testing.T) {
	f := newLockLeaseFixture(t)
	t.Setenv("COMMANDEM_MAX_AGENTS", "1")
	releaseA, a := f.acquire(f.project, "lease-fixture", "chat:codex:FixturePrimary")
	lockLeaseCapRefusal(t, f, f.other, a, true)
	releaseA()
	releaseB, _ := f.acquire(f.other, "replacement-lease-fixture", "chat:codex:FixturePrimary")
	releaseB()
	if got := f.live(); len(got) != 0 {
		t.Errorf("instrument_invalid: explicit global-cap drain left holders: %+v", got)
	}
}
