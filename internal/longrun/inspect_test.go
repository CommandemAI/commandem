package longrun

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

// unmatchedProcessPattern is deliberately distinctive so pgrep -f never
// matches it against an unrelated real process on the test machine.
const unmatchedProcessPattern = "commandem-longrun-definitely-not-running-zz24681357"

func TestInspect_NotLongRunning(t *testing.T) {
	cfg := registry.ProjectConfig{WorkingDir: t.TempDir()} // no ProcessPattern
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state != nil {
		t.Errorf("state = %+v, want nil for a project with no process_pattern", state)
	}
}

func TestInspect_RunningProcessNoLogGlob(t *testing.T) {
	marker := fmt.Sprintf("commandem-longrun-inspect-marker-%d-%d", os.Getpid(), time.Now().UnixNano())
	cmd := spawnMarkedProcess(t, marker)
	waitForPgrepMatch(t, marker, cmd.Process.Pid)

	cfg := registry.ProjectConfig{WorkingDir: t.TempDir(), ProcessPattern: marker}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state == nil {
		t.Fatal("state is nil, want a populated State")
	}
	if state.RunningPID == nil || *state.RunningPID != cmd.Process.Pid {
		t.Errorf("RunningPID = %v, want %d", state.RunningPID, cmd.Process.Pid)
	}
	if state.RunningElapsed == "" {
		t.Error("RunningElapsed is empty for a known-running process")
	}
	if state.LastCompletion != "" || state.Completed || state.Error != "" {
		t.Errorf("log-related fields set with no log_glob configured: %+v", state)
	}
}

func TestInspect_NoProcessNoLogGlob(t *testing.T) {
	cfg := registry.ProjectConfig{
		WorkingDir:     t.TempDir(),
		ProcessPattern: unmatchedProcessPattern,
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state == nil {
		t.Fatal("state is nil, want a populated (empty) State")
	}
	if state.RunningPID != nil {
		t.Errorf("RunningPID = %v, want nil (no matching process)", state.RunningPID)
	}
	if state.Error != "" {
		t.Errorf("Error = %q, want empty", state.Error)
	}
}

func TestInspect_LogGlobMalformedPattern(t *testing.T) {
	cfg := registry.ProjectConfig{
		WorkingDir:     t.TempDir(),
		ProcessPattern: unmatchedProcessPattern,
		LogGlob:        "[", // filepath.Glob: ErrBadPattern
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.Error == "" {
		t.Error("Error is empty, want the glob error surfaced on State")
	}
}

func TestInspect_LogGlobNoMatch(t *testing.T) {
	cfg := registry.ProjectConfig{
		WorkingDir:     t.TempDir(),
		ProcessPattern: unmatchedProcessPattern,
		LogGlob:        "nonexistent/*.log",
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.Error != "" {
		t.Errorf("Error = %q, want empty for a glob that legitimately matches nothing", state.Error)
	}
	if state.LastCompletion != "" {
		t.Errorf("LastCompletion = %q, want empty", state.LastCompletion)
	}
}

func TestInspect_CompletionMarkerFound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run.log"), []byte("starting\nDONE\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		WorkingDir:       dir,
		ProcessPattern:   unmatchedProcessPattern,
		LogGlob:          "*.log",
		CompletionMarker: "DONE",
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if !state.Completed {
		t.Error("Completed = false, want true (marker is present in the log)")
	}
	if state.LastCompletion != "run.log" {
		t.Errorf("LastCompletion = %q, want %q", state.LastCompletion, "run.log")
	}
}

func TestInspect_CompletionMarkerNotFound(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run.log"), []byte("still running\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		WorkingDir:       dir,
		ProcessPattern:   unmatchedProcessPattern,
		LogGlob:          "*.log",
		CompletionMarker: "DONE",
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.Completed {
		t.Error("Completed = true, want false (marker is absent from the log)")
	}
}

func TestInspect_ProgressRegexAndTotal(t *testing.T) {
	dir := t.TempDir()
	content := "window 1 done\nwindow 2 done\nwindow 7 done\n"
	if err := os.WriteFile(filepath.Join(dir, "run.log"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		WorkingDir:     dir,
		ProcessPattern: unmatchedProcessPattern,
		LogGlob:        "*.log",
		ProgressRegex:  `window (\d+) done`,
		ProgressTotal:  10,
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.ProgressDone == nil || *state.ProgressDone != 7 {
		t.Errorf("ProgressDone = %v, want 7 (the last match)", state.ProgressDone)
	}
	if state.ProgressTotal == nil || *state.ProgressTotal != 10 {
		t.Errorf("ProgressTotal = %v, want 10", state.ProgressTotal)
	}
}

func TestInspect_ProgressRegexNoMatch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run.log"), []byte("no progress lines here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		WorkingDir:     dir,
		ProcessPattern: unmatchedProcessPattern,
		LogGlob:        "*.log",
		ProgressRegex:  `window (\d+) done`,
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.ProgressDone != nil {
		t.Errorf("ProgressDone = %v, want nil (regex never matched)", state.ProgressDone)
	}
}

func TestInspect_ProgressTotalWithoutRegex(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run.log"), []byte("anything\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		WorkingDir:     dir,
		ProcessPattern: unmatchedProcessPattern,
		LogGlob:        "*.log",
		ProgressTotal:  42, // no ProgressRegex configured
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.ProgressTotal == nil || *state.ProgressTotal != 42 {
		t.Errorf("ProgressTotal = %v, want 42 (set independent of progress_regex)", state.ProgressTotal)
	}
	if state.ProgressDone != nil {
		t.Errorf("ProgressDone = %v, want nil (no progress_regex configured)", state.ProgressDone)
	}
}

func TestInspect_RelativeLogGlobJoinsWorkingDir(t *testing.T) {
	dir := t.TempDir()
	logsDir := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(logsDir, "job.log"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := registry.ProjectConfig{
		WorkingDir:     dir,
		ProcessPattern: unmatchedProcessPattern,
		LogGlob:        "logs/*.log", // relative: joined to WorkingDir
	}
	state, err := Inspect(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Inspect: %v", err)
	}
	if state.LastCompletion != "job.log" {
		t.Errorf("LastCompletion = %q, want %q", state.LastCompletion, "job.log")
	}
}
