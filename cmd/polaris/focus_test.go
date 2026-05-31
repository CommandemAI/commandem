package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFocusStateRemaining(t *testing.T) {
	// Session started 10 minutes ago, duration 25 minutes: ~15m remaining.
	f := &FocusState{
		Project:         "test",
		Started:         time.Now().Add(-10 * time.Minute),
		DurationMinutes: 25,
	}
	rem := f.Remaining()
	if rem < 14*time.Minute || rem > 16*time.Minute {
		t.Errorf("remaining = %v, want ~15m", rem)
	}
}

func TestFocusStateRemainingExpired(t *testing.T) {
	// Session started 30 minutes ago, duration 25 minutes: should be 0.
	f := &FocusState{
		Project:         "test",
		Started:         time.Now().Add(-30 * time.Minute),
		DurationMinutes: 25,
	}
	rem := f.Remaining()
	if rem != 0 {
		t.Errorf("remaining = %v, want 0", rem)
	}
}

func TestFocusStateJSON(t *testing.T) {
	now := time.Now().Truncate(time.Second)
	f := &FocusState{
		Project:         "API Server",
		Started:         now,
		DurationMinutes: 25,
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		t.Fatal(err)
	}

	var parsed FocusState
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Project != "API Server" {
		t.Errorf("project = %q, want %q", parsed.Project, "API Server")
	}
	if parsed.DurationMinutes != 25 {
		t.Errorf("duration_minutes = %d, want 25", parsed.DurationMinutes)
	}
	if !parsed.Started.Equal(now) {
		t.Errorf("started = %v, want %v", parsed.Started, now)
	}
}

func TestSaveFocusAndLoad(t *testing.T) {
	// Temporarily override HOME so focus.json writes to a temp dir.
	tmpDir := t.TempDir()
	supportDir := filepath.Join(tmpDir, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(supportDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", tmpDir)

	now := time.Now().Truncate(time.Second)
	state := &FocusState{
		Project:         "polaris",
		Started:         now,
		DurationMinutes: 45,
	}
	if err := saveFocus(state); err != nil {
		t.Fatalf("saveFocus: %v", err)
	}

	loaded, err := loadFocus()
	if err != nil {
		t.Fatalf("loadFocus: %v", err)
	}
	if loaded == nil {
		t.Fatal("loadFocus returned nil")
	}
	if loaded.Project != "polaris" {
		t.Errorf("project = %q, want %q", loaded.Project, "polaris")
	}
	if loaded.DurationMinutes != 45 {
		t.Errorf("duration = %d, want 45", loaded.DurationMinutes)
	}
	if !loaded.Started.Truncate(time.Second).Equal(now) {
		t.Errorf("started = %v, want %v", loaded.Started, now)
	}
}

func TestLoadFocusNonExistent(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	loaded, err := loadFocus()
	if err != nil {
		t.Fatalf("loadFocus: %v", err)
	}
	if loaded != nil {
		t.Errorf("expected nil for non-existent focus, got %+v", loaded)
	}
}

func TestParseFocusDuration(t *testing.T) {
	tests := []struct {
		input string
		want  time.Duration
		err   bool
	}{
		{"25m", 25 * time.Minute, false},
		{"1h", 1 * time.Hour, false},
		{"45m", 45 * time.Minute, false},
		{"1h30m", 90 * time.Minute, false},
		{"garbage", 0, true},
	}
	for _, tc := range tests {
		got, err := parseFocusDuration(tc.input)
		if tc.err {
			if err == nil {
				t.Errorf("parseFocusDuration(%q): expected error", tc.input)
			}
			continue
		}
		if err != nil {
			t.Errorf("parseFocusDuration(%q): %v", tc.input, err)
			continue
		}
		if got != tc.want {
			t.Errorf("parseFocusDuration(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestRenderProgressBar(t *testing.T) {
	tests := []struct {
		progress float64
		width    int
		want     string
	}{
		{0.0, 10, "----------"},
		{0.5, 10, "=====-----"},
		{1.0, 10, "=========="},
		{0.25, 20, "=====---------------"},
	}
	for _, tc := range tests {
		got := renderProgressBar(tc.progress, tc.width)
		if got != tc.want {
			t.Errorf("renderProgressBar(%v, %d) = %q, want %q", tc.progress, tc.width, got, tc.want)
		}
	}
}

func TestActiveFocus_NoFile(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("HOME", tmpDir)

	got := ActiveFocus()
	if got != "" {
		t.Errorf("ActiveFocus() = %q, want empty (no focus file)", got)
	}
}

func TestActiveFocus_ActiveSession(t *testing.T) {
	tmpDir := t.TempDir()
	supportDir := filepath.Join(tmpDir, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(supportDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmpDir)

	state := &FocusState{
		Project:         "my-project",
		Started:         time.Now().Add(-5 * time.Minute),
		DurationMinutes: 25,
	}
	if err := saveFocus(state); err != nil {
		t.Fatalf("saveFocus: %v", err)
	}

	got := ActiveFocus()
	if got != "my-project" {
		t.Errorf("ActiveFocus() = %q, want %q", got, "my-project")
	}
}

func TestActiveFocus_ExpiredSession(t *testing.T) {
	tmpDir := t.TempDir()
	supportDir := filepath.Join(tmpDir, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(supportDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", tmpDir)

	// Session started 30 minutes ago, duration 25 minutes: expired.
	state := &FocusState{
		Project:         "expired-project",
		Started:         time.Now().Add(-30 * time.Minute),
		DurationMinutes: 25,
	}
	if err := saveFocus(state); err != nil {
		t.Fatalf("saveFocus: %v", err)
	}

	got := ActiveFocus()
	if got != "" {
		t.Errorf("ActiveFocus() = %q, want empty (session expired)", got)
	}
}

func TestFocusSummaryNoDir(t *testing.T) {
	state := &FocusState{
		Project:         "test",
		Started:         time.Now().Add(-25 * time.Minute),
		DurationMinutes: 25,
	}
	// Empty working dir should return empty summary.
	summary := focusSummary(state, "")
	if summary != "" {
		t.Errorf("expected empty summary for empty workingDir, got %q", summary)
	}
}

func TestFocusSummaryWithGitRepo(t *testing.T) {
	// Create a temporary git repo with a commit.
	tmpDir := t.TempDir()
	for _, args := range [][]string{
		{"git", "-C", tmpDir, "init"},
		{"git", "-C", tmpDir, "config", "user.email", "test@test.com"},
		{"git", "-C", tmpDir, "config", "user.name", "Test"},
	} {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("cmd %v: %v\n%s", args, err, out)
		}
	}

	// Write a file and commit it.
	if err := os.WriteFile(filepath.Join(tmpDir, "hello.go"), []byte("package main"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"git", "-C", tmpDir, "add", "."},
		{"git", "-C", tmpDir, "commit", "-m", "initial"},
	} {
		cmd := exec.Command(args[0], args[1:]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("cmd %v: %v\n%s", args, err, out)
		}
	}

	// Focus "started" 5 minutes ago. The commit was just made (within the
	// last 5 minutes), so it should appear in the summary.
	state := &FocusState{
		Project:         "test",
		Started:         time.Now().Add(-5 * time.Minute),
		DurationMinutes: 25,
	}

	summary := focusSummary(state, tmpDir)
	if !strings.Contains(summary, "commit") {
		t.Errorf("summary = %q, expected it to mention commits", summary)
	}
}
