package checks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// capturingLog returns a LogFn that appends every formatted line to a
// slice, safe for concurrent use by the scheduler's parallel runOne calls.
func capturingLog(t *testing.T) (func(format string, args ...any), func() []string) {
	t.Helper()
	var mu sync.Mutex
	var lines []string
	logFn := func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		lines = append(lines, fmt.Sprintf(format, args...))
	}
	snapshot := func() []string {
		mu.Lock()
		defer mu.Unlock()
		out := make([]string, len(lines))
		copy(out, lines)
		return out
	}
	return logFn, snapshot
}

func containsSubstr(lines []string, sub string) bool {
	for _, l := range lines {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func TestOkGlyph(t *testing.T) {
	if got := okGlyph(true); got != "ok" {
		t.Errorf("okGlyph(true) = %q, want %q", got, "ok")
	}
	if got := okGlyph(false); got != "FAIL" {
		t.Errorf("okGlyph(false) = %q, want %q", got, "FAIL")
	}
}

// --- Scheduler.tick ---

func TestSchedulerTick_RegistryLoadError(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}

	wantErr := fmt.Errorf("boom")
	s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
		return nil, wantErr
	})

	if !containsSubstr(logs(), "registry load failed") {
		t.Errorf("expected a 'registry load failed' log line, got %v", logs())
	}
}

func TestSchedulerTick_NoProjectsDue(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}

	// Neither project is periodic (no CheckCommand), so nothing is due.
	configs := []registry.ProjectConfig{{Name: "A"}, {Name: "B"}}
	s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
		return configs, nil
	})

	if containsSubstr(logs(), "project(s) due") {
		t.Errorf("expected no 'due' log line when nothing is periodic, got %v", logs())
	}
	if store.Get("A") != nil || store.Get("B") != nil {
		t.Error("expected no project to have been checked")
	}
}

func TestSchedulerTick_SkipsRecentlyChecked(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	counter := filepath.Join(t.TempDir(), "ran.txt")
	cfg := registry.ProjectConfig{
		Name:                 "Recent",
		WorkingDir:           t.TempDir(),
		CheckCommand:         "echo ran >> " + counter,
		CheckIntervalMinutes: 60,
	}
	// Seed a recent prior run so the project is well inside its interval.
	if err := store.Set(cfg.Name, &Report{
		ProjectName: cfg.Name,
		Results:     []Result{{OK: true}},
		StartedAt:   time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}

	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}
	s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
		return []registry.ProjectConfig{cfg}, nil
	})

	if containsSubstr(logs(), "project(s) due") {
		t.Errorf("expected the recently-checked project to be skipped, got %v", logs())
	}
	if _, err := os.Stat(counter); err == nil {
		t.Error("check_command ran even though the project was not due")
	}
}

func TestSchedulerTick_RunsOverdueProjects(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		Name:                 "Overdue",
		WorkingDir:           t.TempDir(),
		CheckCommand:         "true",
		CheckIntervalMinutes: 1,
	}
	// Seed an old prior run, well past the 1-minute interval.
	if err := store.Set(cfg.Name, &Report{
		ProjectName: cfg.Name,
		Results:     []Result{{OK: true}},
		StartedAt:   time.Now().Add(-10 * time.Minute).UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	oldStarted := store.Get(cfg.Name).StartedAt

	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}
	s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
		return []registry.ProjectConfig{cfg}, nil
	})

	if !containsSubstr(logs(), "1 project(s) due") {
		t.Errorf("expected a 'due' log line, got %v", logs())
	}
	got := store.Get(cfg.Name)
	if got == nil {
		t.Fatal("expected the overdue project to have been re-checked")
	}
	if !got.StartedAt.After(oldStarted) {
		t.Errorf("StartedAt did not advance: old=%v new=%v", oldStarted, got.StartedAt)
	}
}

func TestSchedulerTick_DefaultIntervalWhenZero(t *testing.T) {
	// CheckIntervalMinutes == 0 falls back to a 15-minute default.
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("within default interval is not due", func(t *testing.T) {
		cfg := registry.ProjectConfig{Name: "Within", WorkingDir: t.TempDir(), CheckCommand: "true"}
		if err := store.Set(cfg.Name, &Report{
			ProjectName: cfg.Name,
			Results:     []Result{{OK: true}},
			StartedAt:   time.Now().Add(-10 * time.Minute).UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		logFn, logs := capturingLog(t)
		s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}
		s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
			return []registry.ProjectConfig{cfg}, nil
		})
		if containsSubstr(logs(), "project(s) due") {
			t.Errorf("expected project within the 15m default interval to be skipped, got %v", logs())
		}
	})

	t.Run("past default interval is due", func(t *testing.T) {
		cfg := registry.ProjectConfig{Name: "Past", WorkingDir: t.TempDir(), CheckCommand: "true"}
		if err := store.Set(cfg.Name, &Report{
			ProjectName: cfg.Name,
			Results:     []Result{{OK: true}},
			StartedAt:   time.Now().Add(-20 * time.Minute).UTC(),
		}); err != nil {
			t.Fatal(err)
		}
		logFn, logs := capturingLog(t)
		s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}
		s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
			return []registry.ProjectConfig{cfg}, nil
		})
		if !containsSubstr(logs(), "project(s) due") {
			t.Errorf("expected project past the 15m default interval to be due, got %v", logs())
		}
	})
}

func TestSchedulerTick_RunsAllDueProjectsWithBoundedConcurrency(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"A", "B", "C", "D", "E"}
	configs := make([]registry.ProjectConfig, len(names))
	for i, n := range names {
		configs[i] = registry.ProjectConfig{Name: n, WorkingDir: t.TempDir(), CheckCommand: "true"}
	}

	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, Concurrency: 2, LogFn: logFn}
	s.tick(context.Background(), func() ([]registry.ProjectConfig, error) {
		return configs, nil
	})

	for _, n := range names {
		if store.Get(n) == nil {
			t.Errorf("project %s was never checked", n)
		}
	}
	if !containsSubstr(logs(), "5 project(s) due") {
		t.Errorf("expected a 'due' log naming 5 projects, got %v", logs())
	}
}

// TestSchedulerTick_ContextCancelDuringWait exercises the bail-out branch
// inside tick's per-project select: with Concurrency=1 and a slow first
// check holding the only semaphore slot, a second due project blocks on
// that select until ctx is cancelled, at which point it must bail via
// wg.Wait()+return rather than ever acquiring the slot (and thus never
// running its check_command).
func TestSchedulerTick_ContextCancelDuringWait(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	configs := []registry.ProjectConfig{
		{Name: "slow", WorkingDir: t.TempDir(), CheckCommand: "touch started && exec sleep 30"},
		{Name: "blocked", WorkingDir: t.TempDir(), CheckCommand: "true"},
	}

	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, Concurrency: 1, LogFn: logFn}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		s.tick(ctx, func() ([]registry.ProjectConfig, error) { return configs, nil })
		close(done)
	}()

	// Wait until the first check holds the only slot before canceling.
	started := filepath.Join(configs[0].WorkingDir, "started")
	startDeadline := time.After(5 * time.Second)
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		select {
		case <-poll.C:
		case <-startDeadline:
			t.Fatal("the first check never started")
		}
	}
	cancel()

	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("tick did not return after ctx cancellation")
	}

	if store.Get("slow") != nil || !containsSubstr(logs(), "slow: check interrupted") {
		t.Errorf("first check should log an interruption without storing a report, got %v", logs())
	}
	if store.Get("blocked") != nil {
		t.Error("expected the second project to never run once ctx was cancelled while waiting")
	}
}

// --- Scheduler.runOne ---

func TestRunOne_RunErrorIsLoggedAndStoreUntouched(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, LogFn: logFn}

	// No CheckCommand => Run returns an error before producing a report.
	cfg := registry.ProjectConfig{Name: "NoCmd"}
	s.runOne(context.Background(), cfg)

	if !containsSubstr(logs(), "run failed") {
		t.Errorf("expected a 'run failed' log line, got %v", logs())
	}
	if store.Get("NoCmd") != nil {
		t.Error("expected no report to be stored when Run errors")
	}
}

func TestRunOne_StoreSaveFailureIsLogged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check_state.json")
	// A schema_version newer than this binary writes makes every Save
	// (and thus Set) refuse to persist.
	if err := os.WriteFile(path, []byte(`{"schema_version":99,"reports":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	store, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}

	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, LogFn: logFn}
	cfg := registry.ProjectConfig{Name: "P", WorkingDir: t.TempDir(), CheckCommand: "true"}
	s.runOne(context.Background(), cfg)

	if !containsSubstr(logs(), "store save failed") {
		t.Errorf("expected a 'store save failed' log line, got %v", logs())
	}
}

func TestRunOne_PanicIsRecovered(t *testing.T) {
	logFn, logs := capturingLog(t)
	// A nil Store makes s.Store.Get panic inside runOne; the deferred
	// recover must catch it without crashing the caller.
	s := &Scheduler{Store: nil, LogFn: logFn}
	cfg := registry.ProjectConfig{Name: "Panicky", WorkingDir: t.TempDir(), CheckCommand: "true"}

	s.runOne(context.Background(), cfg)

	if !containsSubstr(logs(), "check panicked, recovered") {
		t.Errorf("expected a panic-recovery log line, got %v", logs())
	}
}

func TestRunOne_NilHistorySkipsAppend(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, logs := capturingLog(t)
	s := &Scheduler{Store: store, LogFn: logFn} // History is nil
	cfg := registry.ProjectConfig{Name: "P", WorkingDir: t.TempDir(), CheckCommand: "true"}

	s.runOne(context.Background(), cfg)

	if store.Get("P") == nil {
		t.Error("expected the report to be stored")
	}
	if !containsSubstr(logs(), ": ok in") {
		t.Errorf("expected an 'ok in <ms>' log line, got %v", logs())
	}
}

func TestRunOne_FirstCheckAppendsHistory(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	hist, err := OpenHistoryAt(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, _ := capturingLog(t)
	s := &Scheduler{Store: store, History: hist, LogFn: logFn}
	cfg := registry.ProjectConfig{Name: "Fresh", WorkingDir: t.TempDir(), CheckCommand: "true"}

	s.runOne(context.Background(), cfg)

	entries, err := hist.Tail(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Event != "first_check" {
		t.Fatalf("expected a single first_check entry, got %+v", entries)
	}
	if entries[0].Project != "Fresh" {
		t.Errorf("Project = %q, want %q", entries[0].Project, "Fresh")
	}
	if ok, _ := entries[0].Detail["ok"].(bool); !ok {
		t.Errorf("Detail[ok] = %v, want true", entries[0].Detail["ok"])
	}
}

func TestRunOne_CheckFailedTransition(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("Flaky", &Report{
		ProjectName: "Flaky",
		Results:     []Result{{OK: true}},
		StartedAt:   time.Now().Add(-time.Hour).UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	hist, err := OpenHistoryAt(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, _ := capturingLog(t)
	s := &Scheduler{Store: store, History: hist, LogFn: logFn}
	cfg := registry.ProjectConfig{Name: "Flaky", WorkingDir: t.TempDir(), CheckCommand: "exit 1"}

	s.runOne(context.Background(), cfg)

	entries, err := hist.Tail(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Event != "check_failed" {
		t.Fatalf("expected a single check_failed entry, got %+v", entries)
	}
}

func TestRunOne_CheckRecoveredTransition(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("Healing", &Report{
		ProjectName: "Healing",
		Results:     []Result{{OK: false}},
		StartedAt:   time.Now().Add(-time.Hour).UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	hist, err := OpenHistoryAt(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, _ := capturingLog(t)
	s := &Scheduler{Store: store, History: hist, LogFn: logFn}
	cfg := registry.ProjectConfig{Name: "Healing", WorkingDir: t.TempDir(), CheckCommand: "true"}

	s.runOne(context.Background(), cfg)

	entries, err := hist.Tail(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Event != "check_recovered" {
		t.Fatalf("expected a single check_recovered entry, got %+v", entries)
	}
}

func TestRunOne_NoTransitionWhenStateUnchanged(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Set("Steady", &Report{
		ProjectName: "Steady",
		Results:     []Result{{OK: true}},
		StartedAt:   time.Now().Add(-time.Hour).UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	hist, err := OpenHistoryAt(filepath.Join(t.TempDir(), "history.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, _ := capturingLog(t)
	s := &Scheduler{Store: store, History: hist, LogFn: logFn}
	cfg := registry.ProjectConfig{Name: "Steady", WorkingDir: t.TempDir(), CheckCommand: "true"}

	s.runOne(context.Background(), cfg)

	entries, err := hist.Tail(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("expected no history entries for an unchanged ok->ok transition, got %+v", entries)
	}
}

// --- Scheduler.Run ---

func TestSchedulerRun_AppliesDefaultsAndTicksOnce(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{Store: store} // TickEvery, Concurrency, LogFn all zero-value

	cfg := registry.ProjectConfig{Name: "P", WorkingDir: t.TempDir(), CheckCommand: "true"}
	lister := func() ([]registry.ProjectConfig, error) {
		return []registry.ProjectConfig{cfg}, nil
	}

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- s.Run(ctx, lister) }()

	// The immediate pre-ticker tick (before the 30s-default ticker would
	// ever fire) is enough time to run the check once.
	time.Sleep(200 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after ctx cancel")
	}

	if s.TickEvery != 30*time.Second {
		t.Errorf("TickEvery default = %v, want 30s", s.TickEvery)
	}
	if s.Concurrency != 4 {
		t.Errorf("Concurrency default = %d, want 4", s.Concurrency)
	}
	if s.LogFn == nil {
		t.Error("expected LogFn to default to a non-nil function")
	}
	if store.Get("P") == nil {
		t.Error("expected the initial tick to have run the check")
	}
}

func TestSchedulerRun_TicksRepeatedlyUntilCancelled(t *testing.T) {
	store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
	if err != nil {
		t.Fatal(err)
	}
	logFn, logs := capturingLog(t)
	s := &Scheduler{
		Store:       store,
		TickEvery:   20 * time.Millisecond,
		Concurrency: 2,
		LogFn:       logFn,
	}

	cfg := registry.ProjectConfig{Name: "P", WorkingDir: t.TempDir(), CheckCommand: "true"}
	var callCount int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	lister := func() ([]registry.ProjectConfig, error) {
		// The ticker starts after the initial check completes. Cancel on
		// observed repeat progress, not an estimate of initial-check latency.
		if atomic.AddInt32(&callCount, 1) == 2 {
			cancel()
		}
		return []registry.ProjectConfig{cfg}, nil
	}

	done := make(chan error, 1)
	joined := make(chan struct{})
	t.Cleanup(func() {
		cancel()
		// Teardown still joins when the repeat watchdog fails; this does
		// not give a missing repeat more time to satisfy the assertion.
		select {
		case <-joined:
		case <-time.After(3 * time.Second):
			t.Error("scheduler did not join during cancellation cleanup")
		}
	})
	go func() {
		defer close(joined)
		done <- s.Run(ctx, lister)
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run returned error: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not repeat and return after observed cancellation")
	}

	if err := ctx.Err(); err != context.Canceled {
		t.Errorf("expected cancellation after repeated lister progress, got %v", err)
	}
	if atomic.LoadInt32(&callCount) < 2 {
		t.Errorf("expected lister to be called at least twice (initial + ticker), got %d", callCount)
	}
	if !containsSubstr(logs(), "started,") {
		t.Errorf("expected a 'started' log line, got %v", logs())
	}
	if !containsSubstr(logs(), "shutdown") {
		t.Errorf("expected a 'shutdown' log line, got %v", logs())
	}
}

func TestRunOneInterruptedPreservesLastResult(t *testing.T) {
	for _, name := range []string{"signal", "parent deadline"} {
		t.Run(name, func(t *testing.T) {
			store, err := LoadStoreAt(filepath.Join(t.TempDir(), "check_state.json"))
			if err != nil {
				t.Fatal(err)
			}
			previous := &Report{ProjectName: "Project", ExitCode: 0, Results: []Result{{Name: "last", OK: true}}}
			if err := store.Set("Project", previous); err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			command := "kill -TERM $$"
			if name == "parent deadline" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithTimeout(ctx, 100*time.Millisecond)
				defer cancel()
				command = "exec sleep 30"
			}
			logFn, logs := capturingLog(t)
			s := &Scheduler{Store: store, LogFn: logFn}
			s.runOne(ctx, registry.ProjectConfig{Name: "Project", CheckCommand: command, WorkingDir: t.TempDir()})
			if got := store.Get("Project"); got == nil || got.Results[0].Name != "last" || !got.AllOK() {
				t.Errorf("last report replaced: %+v", got)
			}
			if !containsSubstr(logs(), "interrupted") {
				t.Errorf("expected interruption log, got %v", logs())
			}
		})
	}
}
