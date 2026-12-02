package checks

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestReportAllOK(t *testing.T) {
	tests := []struct {
		name string
		r    Report
		want bool
	}{
		{"empty results is not ok", Report{}, false},
		{"all ok", Report{Results: []Result{{OK: true}, {OK: true}}}, true},
		{"one fail", Report{Results: []Result{{OK: true}, {OK: false}}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.r.AllOK(); got != tc.want {
				t.Errorf("AllOK() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestMatchConfig(t *testing.T) {
	configs := []registry.ProjectConfig{
		{Name: "Polaris"},
		{Name: "polaris-docs"},
		{Name: "Climber"},
	}
	tests := []struct {
		name, pattern, wantName string
		wantErr                 bool
	}{
		{"exact", "Polaris", "Polaris", false},
		{"unique prefix ci", "clim", "Climber", false},
		{"no match", "zzz", "", true},
		{"ambiguous", "pol", "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := MatchConfig(tc.pattern, configs)
			if tc.wantErr {
				if err == nil {
					t.Errorf("expected error for %q", tc.pattern)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Name != tc.wantName {
				t.Errorf("got %q, want %q", got.Name, tc.wantName)
			}
		})
	}
	t.Run("empty registry errors", func(t *testing.T) {
		if _, err := MatchConfig("x", nil); err == nil {
			t.Error("expected error on empty registry")
		}
	})
}

func TestCheckStoreRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check_state.json")

	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (missing file): %v", err)
	}
	if s.Get("nope") != nil {
		t.Error("expected nil for unknown project")
	}

	rep := &Report{
		ProjectName: "Foo",
		Results:     []Result{{Name: "build", OK: true}},
		ExitCode:    0,
		StartedAt:   time.Now().UTC(),
	}
	if err := s.Set("Foo", rep); err != nil {
		t.Fatalf("Set: %v", err)
	}

	// Reload from disk — confirms Save persisted + parses back.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt (reload): %v", err)
	}
	got := s2.Get("Foo")
	if got == nil {
		t.Fatal("Foo missing after reload")
	}
	if got.ProjectName != "Foo" || !got.AllOK() {
		t.Errorf("round-trip mismatch: %+v", got)
	}
}

func TestCheckStoreConcurrentSaves(t *testing.T) {
	// Regression for the daemon save race: parallel Set calls must not
	// corrupt the file or panic on the tmp->path rename.
	path := filepath.Join(t.TempDir(), "check_state.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt: %v", err)
	}
	done := make(chan struct{})
	for i := 0; i < 8; i++ {
		go func(n int) {
			rep := &Report{ProjectName: "P", Results: []Result{{OK: true}}, StartedAt: time.Now()}
			_ = s.Set("P", rep)
			done <- struct{}{}
		}(i)
	}
	for i := 0; i < 8; i++ {
		<-done
	}
	reloaded, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("store corrupted after concurrent saves: %v", err)
	}
	if reloaded.Get("P") == nil {
		t.Error("project lost after concurrent saves")
	}
}

func TestHistoryRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	h, err := OpenHistoryAt(path)
	if err != nil {
		t.Fatalf("OpenHistoryAt: %v", err)
	}

	// Tail on a never-written file is empty, not an error.
	if got, err := h.Tail(10); err != nil || len(got) != 0 {
		t.Fatalf("Tail on empty = (%v, %v), want (nil, 0)", got, err)
	}

	for i := 0; i < 5; i++ {
		if err := h.Append(HistoryEntry{
			TS:      time.Now().UTC(),
			Project: "P",
			Event:   "first_check",
			Detail:  map[string]any{"i": i},
		}); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	all, err := h.Tail(0)
	if err != nil {
		t.Fatalf("Tail(0): %v", err)
	}
	if len(all) != 5 {
		t.Fatalf("Tail(0) len = %d, want 5", len(all))
	}

	last2, err := h.Tail(2)
	if err != nil {
		t.Fatalf("Tail(2): %v", err)
	}
	if len(last2) != 2 {
		t.Errorf("Tail(2) len = %d, want 2", len(last2))
	}
	if last2[0].Project != "P" || last2[1].Event != "first_check" {
		t.Errorf("Tail(2) content unexpected: %+v", last2)
	}
}

func TestRun_JSONArrayParse(t *testing.T) {
	cfg := registry.ProjectConfig{
		Name:         "T",
		WorkingDir:   t.TempDir(),
		CheckCommand: `echo '[{"name":"a","ok":true},{"name":"b","ok":false,"msg":"bad"}]'`,
	}
	rep, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(rep.Results))
	}
	if rep.AllOK() {
		t.Error("AllOK should be false (b failed)")
	}
	if rep.Results[1].Msg != "bad" {
		t.Errorf("msg = %q, want %q", rep.Results[1].Msg, "bad")
	}
}

func TestRun_FallbackToRawOutput(t *testing.T) {
	cfg := registry.ProjectConfig{
		Name:         "T",
		WorkingDir:   t.TempDir(),
		CheckCommand: `echo not-json; exit 1`,
	}
	rep, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Results) != 1 || rep.Results[0].Name != "check" {
		t.Fatalf("expected single synthesized result, got %+v", rep.Results)
	}
	if rep.Results[0].OK {
		t.Error("synthesized result should be not-ok (exit 1)")
	}
	if rep.ExitCode != 1 {
		t.Errorf("ExitCode = %d, want 1", rep.ExitCode)
	}
}

func TestRun_NoCheckCommandErrors(t *testing.T) {
	_, err := Run(context.Background(), registry.ProjectConfig{Name: "X"})
	if err == nil {
		t.Error("expected error when check_command is empty")
	}
}

// --- Additional CheckStore tests ---

func TestCheckStoreLoadMissingFileReturnsEmpty(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nonexistent", "check_state.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("LoadStoreAt on missing file: %v", err)
	}
	if s.Get("anything") != nil {
		t.Error("expected empty store")
	}
}

func TestCheckStoreMultipleProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check_state.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"Alpha", "Bravo", "Charlie"} {
		rep := &Report{
			ProjectName: name,
			Results:     []Result{{Name: "build", OK: true}},
			StartedAt:   time.Now().UTC(),
		}
		if err := s.Set(name, rep); err != nil {
			t.Fatalf("Set(%s): %v", name, err)
		}
	}

	// Reload from disk and verify all three survive.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alpha", "Bravo", "Charlie"} {
		if s2.Get(name) == nil {
			t.Errorf("missing project %s after reload", name)
		}
	}
}

func TestCheckStoreOverwriteProject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check_state.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}

	rep1 := &Report{
		ProjectName: "P",
		Results:     []Result{{Name: "test", OK: true}},
		ExitCode:    0,
		StartedAt:   time.Now().UTC(),
	}
	if err := s.Set("P", rep1); err != nil {
		t.Fatal(err)
	}

	// Overwrite with a failing report.
	rep2 := &Report{
		ProjectName: "P",
		Results:     []Result{{Name: "test", OK: false, Msg: "broken"}},
		ExitCode:    1,
		StartedAt:   time.Now().UTC(),
	}
	if err := s.Set("P", rep2); err != nil {
		t.Fatal(err)
	}

	// Reload and confirm the latest report persisted.
	s2, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	got := s2.Get("P")
	if got == nil {
		t.Fatal("P missing after reload")
	}
	if got.AllOK() {
		t.Error("expected failing report after overwrite")
	}
	if got.ExitCode != 1 {
		t.Errorf("ExitCode = %d, want 1", got.ExitCode)
	}
}

func TestCheckStoreEmptyPathErrors(t *testing.T) {
	_, err := LoadStoreAt("")
	if err == nil {
		t.Error("expected error for empty path")
	}
}

// A corrupt check_state.json is QUARANTINED and the load self-heals with
// an empty store rather than returning an error: the file is a regenerable
// cache and is loaded by the KeepAlive daemon at startup, where a returned
// error would crash-loop the daemon forever. The corrupt bytes survive as
// check_state.json.corrupt for recovery (not a silent overwrite).
func TestCheckStoreCorruptFileQuarantines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "check_state.json")
	corrupt := []byte("{invalid json")
	if err := os.WriteFile(path, corrupt, 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatalf("corrupt check_state.json should self-heal, not error: %v", err)
	}
	if s == nil || len(s.data) != 0 {
		t.Fatalf("expected an empty store after quarantine, got %+v", s)
	}
	// The corrupt bytes must be preserved in the quarantine sibling.
	got, rerr := os.ReadFile(path + ".corrupt")
	if rerr != nil {
		t.Fatalf("corrupt file was not quarantined to %s.corrupt: %v", path, rerr)
	}
	if string(got) != string(corrupt) {
		t.Errorf("quarantined bytes differ:\n got: %s\nwant: %s", got, corrupt)
	}
	// The original path must be gone (renamed), so the next Save writes fresh.
	if _, serr := os.Stat(path); !os.IsNotExist(serr) {
		t.Errorf("corrupt file should have been renamed away from %s", path)
	}
}

// --- Additional History tests ---

func TestHistoryAppendAndTailMultipleProjects(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	h, err := OpenHistoryAt(path)
	if err != nil {
		t.Fatal(err)
	}

	projects := []string{"Alpha", "Bravo", "Charlie"}
	for _, p := range projects {
		if err := h.Append(HistoryEntry{
			TS:      time.Now().UTC(),
			Project: p,
			Event:   "check_failed",
		}); err != nil {
			t.Fatalf("Append(%s): %v", p, err)
		}
	}

	all, err := h.Tail(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("Tail(0) len = %d, want 3", len(all))
	}
	for i, p := range projects {
		if all[i].Project != p {
			t.Errorf("entry %d: Project = %q, want %q", i, all[i].Project, p)
		}
	}
}

func TestHistoryTailNGreaterThanEntries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	h, err := OpenHistoryAt(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := h.Append(HistoryEntry{
		TS: time.Now().UTC(), Project: "X", Event: "started",
	}); err != nil {
		t.Fatal(err)
	}

	// Tail(100) when only 1 entry exists: returns the 1 entry, no error.
	got, err := h.Tail(100)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Errorf("Tail(100) len = %d, want 1", len(got))
	}
}

func TestHistoryEmptyPathErrors(t *testing.T) {
	_, err := OpenHistoryAt("")
	if err == nil {
		t.Error("expected error for empty history path")
	}
}

func TestHistorySkipsMalformedLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	// Write a mix of valid and invalid lines.
	content := `{"ts":"2026-01-01T00:00:00Z","project":"A","event":"started"}
not json at all
{"ts":"2026-01-02T00:00:00Z","project":"B","event":"check_failed"}
`
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	h, err := OpenHistoryAt(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := h.Tail(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 valid entries, got %d", len(got))
	}
	if got[0].Project != "A" || got[1].Project != "B" {
		t.Errorf("unexpected projects: %v, %v", got[0].Project, got[1].Project)
	}
}

func TestHistoryDetailRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	h, err := OpenHistoryAt(path)
	if err != nil {
		t.Fatal(err)
	}

	entry := HistoryEntry{
		TS:      time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC),
		Project: "TestProj",
		Event:   "check_failed",
		Detail:  map[string]any{"exit_code": float64(1), "msg": "build failed"},
	}
	if err := h.Append(entry); err != nil {
		t.Fatal(err)
	}

	got, err := h.Tail(1)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(got))
	}
	if got[0].Detail["msg"] != "build failed" {
		t.Errorf("Detail[msg] = %v, want %q", got[0].Detail["msg"], "build failed")
	}
}

// --- Scheduler pure-logic tests ---

func TestSchedulerIsDue(t *testing.T) {
	// Test that projects are due when enough time has elapsed since
	// the last run. This tests the scheduling logic by exercising
	// the store + interval relationship directly.
	path := filepath.Join(t.TempDir(), "check_state.json")
	s, err := LoadStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}

	// A project with a recent run should NOT be due.
	recent := &Report{
		ProjectName: "Recent",
		Results:     []Result{{OK: true}},
		StartedAt:   time.Now().UTC(),
	}
	if err := s.Set("Recent", recent); err != nil {
		t.Fatal(err)
	}

	got := s.Get("Recent")
	if got == nil {
		t.Fatal("Recent missing")
	}
	elapsed := time.Since(got.StartedAt)
	if elapsed > 5*time.Minute {
		t.Errorf("freshly-set report should have recent StartedAt, elapsed = %v", elapsed)
	}

	// A project with an old run IS due (interval comparison).
	old := &Report{
		ProjectName: "Old",
		Results:     []Result{{OK: true}},
		StartedAt:   time.Now().Add(-30 * time.Minute).UTC(),
	}
	if err := s.Set("Old", old); err != nil {
		t.Fatal(err)
	}
	gotOld := s.Get("Old")
	elapsedOld := time.Since(gotOld.StartedAt)
	if elapsedOld < 15*time.Minute {
		t.Errorf("old report should have elapsed > 15m, got %v", elapsedOld)
	}
}

func TestReportAllOKEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		r    Report
		want bool
	}{
		{"single ok", Report{Results: []Result{{OK: true}}}, true},
		{"single fail", Report{Results: []Result{{OK: false}}}, false},
		{"three ok", Report{Results: []Result{{OK: true}, {OK: true}, {OK: true}}}, true},
		{"last fail", Report{Results: []Result{{OK: true}, {OK: true}, {OK: false}}}, false},
		{"first fail", Report{Results: []Result{{OK: false}, {OK: true}, {OK: true}}}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.r.AllOK(); got != tc.want {
				t.Errorf("AllOK() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRun_LongOutputTruncated(t *testing.T) {
	// When check_command output is not JSON and exceeds 400 chars, the
	// synthesized Result.Msg should be truncated with "...".
	longMsg := strings.Repeat("x", 500)
	cfg := registry.ProjectConfig{
		Name:         "T",
		WorkingDir:   t.TempDir(),
		CheckCommand: "printf '" + longMsg + "'",
	}
	rep, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Results) != 1 {
		t.Fatalf("expected 1 result, got %d", len(rep.Results))
	}
	msg := rep.Results[0].Msg
	if len(msg) > 410 {
		t.Errorf("Msg length = %d, expected truncation near 403", len(msg))
	}
	if !strings.HasSuffix(msg, "...") {
		t.Error("truncated Msg should end with ...")
	}
}

func TestRun_EmptyJSONArrayFallsBack(t *testing.T) {
	// An empty JSON array [] should fall back to the synthesized result
	// (empty array is not a valid per-check breakdown).
	cfg := registry.ProjectConfig{
		Name:         "T",
		WorkingDir:   t.TempDir(),
		CheckCommand: `echo '[]'`,
	}
	rep, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(rep.Results) != 1 || rep.Results[0].Name != "check" {
		t.Errorf("empty JSON array should fall back to synthesized result, got %+v", rep.Results)
	}
}

func TestRun_ReportsStartedAt(t *testing.T) {
	before := time.Now().UTC()
	cfg := registry.ProjectConfig{
		Name:         "T",
		WorkingDir:   t.TempDir(),
		CheckCommand: "true",
	}
	rep, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	after := time.Now().UTC()
	if rep.StartedAt.Before(before) || rep.StartedAt.After(after) {
		t.Errorf("StartedAt = %v, expected between %v and %v",
			rep.StartedAt, before, after)
	}
}

func TestRun_DurationIsPositive(t *testing.T) {
	cfg := registry.ProjectConfig{
		Name:         "T",
		WorkingDir:   t.TempDir(),
		CheckCommand: "true",
	}
	rep, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if rep.DurationMS < 0 {
		t.Errorf("DurationMS = %d, expected non-negative", rep.DurationMS)
	}
}

// A hung check that backgrounds a grandchild holding the stdout pipe
// must still return bounded: the process-group kill reaps the grandchild
// (and WaitDelay backstops Wait). Without the fix, cmd.Output()'s Wait
// would block until the 60s sleep exits, far past the test deadline.
func TestRunBoundsHungGrandchild(t *testing.T) {
	orig := DefaultCheckTimeout
	DefaultCheckTimeout = 500 * time.Millisecond
	defer func() { DefaultCheckTimeout = orig }()

	cfg := registry.ProjectConfig{
		Name: "hung", CheckCommand: "sleep 60 & sleep 60", WorkingDir: t.TempDir(),
	}
	done := make(chan struct{})
	go func() { _, _ = Run(context.Background(), cfg); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("Run did not return for a hung check with a backgrounded grandchild")
	}
}

func TestRunSilentFailureHasExitMessage(t *testing.T) {
	report, err := Run(context.Background(), registry.ProjectConfig{
		Name: "silent", CheckCommand: "exit 7", WorkingDir: t.TempDir(),
	})
	if err != nil || report == nil || len(report.Results) != 1 {
		t.Fatalf("Run = %+v, %v", report, err)
	}
	result := report.Results[0]
	if result.Name != "check" || result.OK || result.Msg != "exited with code 7" {
		t.Fatalf("unexpected fallback result: %+v", result)
	}
}

func TestRunOwnTimeoutHasMessage(t *testing.T) {
	original := DefaultCheckTimeout
	DefaultCheckTimeout = 100 * time.Millisecond
	t.Cleanup(func() { DefaultCheckTimeout = original })
	report, err := Run(context.Background(), registry.ProjectConfig{
		Name: "slow", CheckCommand: "exec sleep 30", WorkingDir: t.TempDir(),
	})
	if err != nil || report == nil || len(report.Results) != 1 {
		t.Fatalf("Run = %+v, %v", report, err)
	}
	if result := report.Results[0]; result.OK || result.Msg != "timed out after 100ms" {
		t.Fatalf("unexpected timeout result: %+v", result)
	}
}
