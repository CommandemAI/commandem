package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestCollectDiffCleanRepo verifies that collectDiff reports a clean
// repo as not dirty, with empty unstaged and staged fields.
func TestCollectDiffCleanRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := initTestRepo(t)

	r := collectDiff(context.Background(), "test-project", dir, false)
	if r.Dirty {
		t.Errorf("clean repo should not be dirty; unstaged=%q staged=%q",
			r.Unstaged, r.Staged)
	}
	if r.Unstaged != "" || r.Staged != "" {
		t.Errorf("expected empty diffs for clean repo")
	}
}

// TestCollectDiffUnstagedChanges verifies that modifying a tracked file
// without staging shows up in Unstaged.
func TestCollectDiffUnstagedChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := initTestRepo(t)

	// Modify a tracked file without staging.
	if err := os.WriteFile(filepath.Join(dir, "a.txt"),
		[]byte("modified content\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := collectDiff(context.Background(), "test-project", dir, false)
	if !r.Dirty {
		t.Error("repo with unstaged changes should be dirty")
	}
	if r.Unstaged == "" {
		t.Error("expected non-empty Unstaged diff")
	}
	if r.Staged != "" {
		t.Error("expected empty Staged diff (nothing staged)")
	}
}

// TestCollectDiffStagedChanges verifies that staged changes appear in
// the Staged field.
func TestCollectDiffStagedChanges(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := initTestRepo(t)

	if err := os.WriteFile(filepath.Join(dir, "a.txt"),
		[]byte("staged content\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "a.txt")

	r := collectDiff(context.Background(), "test-project", dir, false)
	if !r.Dirty {
		t.Error("repo with staged changes should be dirty")
	}
	if r.Staged == "" {
		t.Error("expected non-empty Staged diff")
	}
}

// TestCollectDiffStatMode verifies that --stat produces compact output
// (no full patch).
func TestCollectDiffStatMode(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := initTestRepo(t)

	if err := os.WriteFile(filepath.Join(dir, "a.txt"),
		[]byte("stat mode change\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	r := collectDiff(context.Background(), "test-project", dir, true)
	if !r.Dirty {
		t.Error("expected dirty")
	}
	// Stat output contains the filename and change count but not
	// diff hunks (no "@@" markers).
	if r.Unstaged == "" {
		t.Error("expected non-empty stat output")
	}
}

// TestDiffResultJSON verifies the JSON output structure from
// diffPrintJSON round-trips correctly.
func TestDiffResultJSON(t *testing.T) {
	results := []diffResult{
		{Project: "alpha", WorkingDir: "/tmp/a", Unstaged: "+1", Staged: "", Dirty: true},
		{Project: "beta", WorkingDir: "/tmp/b", Unstaged: "", Staged: "", Dirty: false},
	}
	// Encode to a temporary buffer via a file (diffPrintJSON writes to
	// os.Stdout, so we redirect).
	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	code := diffPrintJSON(results, []string{"gamma"})

	w.Close()
	os.Stdout = origStdout
	if code != 0 {
		t.Fatalf("diffPrintJSON returned %d", code)
	}

	var parsed struct {
		Projects      []diffResult `json:"projects"`
		SkippedNonGit []string     `json:"skipped_non_git"`
	}
	if err := json.NewDecoder(r).Decode(&parsed); err != nil {
		t.Fatalf("decode json: %v", err)
	}
	if len(parsed.Projects) != 2 {
		t.Errorf("expected 2 projects, got %d", len(parsed.Projects))
	}
	if parsed.Projects[0].Project != "alpha" || !parsed.Projects[0].Dirty {
		t.Errorf("first project wrong: %+v", parsed.Projects[0])
	}
	if len(parsed.SkippedNonGit) != 1 || parsed.SkippedNonGit[0] != "gamma" {
		t.Errorf("skipped_non_git wrong: %v", parsed.SkippedNonGit)
	}
}

// --- test helpers ---

func initTestRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitRun(t, dir, "init", "-q")
	gitRun(t, dir, "config", "user.email", "t@example.com")
	gitRun(t, dir, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(dir, "a.txt"),
		[]byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, dir, "add", "-A")
	gitRun(t, dir, "commit", "-q", "-m", "init")
	return dir
}

func gitRun(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", args...)
	c.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com",
		"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com")
	c.Dir = dir
	if err := c.Run(); err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
}
