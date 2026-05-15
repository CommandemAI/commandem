package checks

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/registry"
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
		{Name: "Claimer"},
	}
	tests := []struct {
		name, pattern, wantName string
		wantErr                 bool
	}{
		{"exact", "Polaris", "Polaris", false},
		{"unique prefix ci", "clai", "Claimer", false},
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
	if len(rep.Results) != 1 || rep.Results[0].Name != "(stdout)" {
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
