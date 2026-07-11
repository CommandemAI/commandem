package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestHasRemoteTrackingBranch verifies that a repo with no remote
// returns false, and a repo with an upstream returns true.
func TestHasRemoteTrackingBranch(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	// Repo with no remote.
	dir := initTestRepo(t)
	if hasRemoteTrackingBranch(context.Background(), dir) {
		t.Error("repo with no remote should have no tracking branch")
	}

	// Set up a bare remote and push so the local has a tracking branch.
	bare := t.TempDir()
	gitRun(t, bare, "init", "--bare", "-q")
	gitRun(t, dir, "remote", "add", "origin", bare)
	// Determine the current branch name (may be "main" or "master").
	branchCmd := exec.Command("git", "-C", dir, "branch", "--show-current")
	branchOut, err := branchCmd.Output()
	if err != nil {
		t.Fatalf("get branch name: %v", err)
	}
	branch := string(branchOut)
	if len(branch) > 0 && branch[len(branch)-1] == '\n' {
		branch = branch[:len(branch)-1]
	}
	gitRun(t, dir, "push", "-u", "origin", branch)

	if !hasRemoteTrackingBranch(context.Background(), dir) {
		t.Error("repo with upstream should have a tracking branch")
	}
}

// TestExecutePullDryRun verifies that dry-run mode fetches and reports
// incoming commits without modifying the working tree.
func TestExecutePullDryRun(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}

	// Create a "remote" bare repo.
	bare := t.TempDir()
	gitRun(t, bare, "init", "--bare", "-q")

	// Clone it to get a repo with upstream tracking.
	clone := filepath.Join(t.TempDir(), "clone")
	gitRun(t, "", "clone", "-q", bare, clone)
	gitRun(t, clone, "config", "user.email", "t@example.com")
	gitRun(t, clone, "config", "user.name", "t")

	// Add an initial commit so the clone has a HEAD.
	if err := os.WriteFile(filepath.Join(clone, "init.txt"),
		[]byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone, "add", "-A")
	gitRun(t, clone, "commit", "-q", "-m", "initial")
	branchCmd := exec.Command("git", "-C", clone, "branch", "--show-current")
	branchOut, err := branchCmd.Output()
	if err != nil {
		t.Fatalf("get branch name: %v", err)
	}
	branch := string(branchOut)
	if len(branch) > 0 && branch[len(branch)-1] == '\n' {
		branch = branch[:len(branch)-1]
	}
	gitRun(t, clone, "push", "-u", "origin", branch)

	// Create a second clone, add a commit, push to bare.
	clone2 := filepath.Join(t.TempDir(), "clone2")
	gitRun(t, "", "clone", "-q", bare, clone2)
	gitRun(t, clone2, "config", "user.email", "t@example.com")
	gitRun(t, clone2, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(clone2, "new.txt"),
		[]byte("new file\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone2, "add", "-A")
	gitRun(t, clone2, "commit", "-q", "-m", "add new file")
	gitRun(t, clone2, "push")

	// Dry-run on the first clone should see the incoming commit.
	r := executePull(context.Background(), "test", clone, false, true)
	if r.Error != "" {
		t.Fatalf("dry-run error: %s", r.Error)
	}
	if r.Output == "" || r.Output == "already up to date" {
		t.Errorf("dry-run should show incoming commit, got: %q", r.Output)
	}

	// The first clone should NOT have the new file yet (dry-run).
	if _, err := os.Stat(filepath.Join(clone, "new.txt")); err == nil {
		t.Error("dry-run should not have pulled the file")
	}
}

// TestExecutePullActualPull verifies that a real pull fetches new
// commits into the working tree.
func TestExecutePullActualPull(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}

	bare := t.TempDir()
	gitRun(t, bare, "init", "--bare", "-q")

	clone := filepath.Join(t.TempDir(), "clone")
	gitRun(t, "", "clone", "-q", bare, clone)
	gitRun(t, clone, "config", "user.email", "t@example.com")
	gitRun(t, clone, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(clone, "init.txt"),
		[]byte("init\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone, "add", "-A")
	gitRun(t, clone, "commit", "-q", "-m", "initial")
	branchCmd := exec.Command("git", "-C", clone, "branch", "--show-current")
	branchOut, err := branchCmd.Output()
	if err != nil {
		t.Fatalf("get branch name: %v", err)
	}
	branch := string(branchOut)
	if len(branch) > 0 && branch[len(branch)-1] == '\n' {
		branch = branch[:len(branch)-1]
	}
	gitRun(t, clone, "push", "-u", "origin", branch)

	clone2 := filepath.Join(t.TempDir(), "clone2")
	gitRun(t, "", "clone", "-q", bare, clone2)
	gitRun(t, clone2, "config", "user.email", "t@example.com")
	gitRun(t, clone2, "config", "user.name", "t")
	if err := os.WriteFile(filepath.Join(clone2, "pulled.txt"),
		[]byte("pulled\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitRun(t, clone2, "add", "-A")
	gitRun(t, clone2, "commit", "-q", "-m", "add pulled file")
	gitRun(t, clone2, "push")

	r := executePull(context.Background(), "test", clone, false, false)
	if r.Error != "" {
		t.Fatalf("pull error: %s", r.Error)
	}

	// The file should now exist in the first clone.
	if _, err := os.Stat(filepath.Join(clone, "pulled.txt")); err != nil {
		t.Errorf("pull should have brought the new file: %v", err)
	}
}

// TestExecutePullNoRemote verifies that pulling from a repo with no
// remote tracking branch returns an error.
func TestExecutePullNoRemote(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := initTestRepo(t)

	r := executePull(context.Background(), "test", dir, false, false)
	// git pull with no remote should produce an error.
	if r.Error == "" {
		t.Error("expected error pulling from repo with no remote")
	}
}
