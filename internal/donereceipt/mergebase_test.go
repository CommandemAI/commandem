package donereceipt

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Lookout #127 listed packages the branch never changed. The branch was cut
// from an older main, then main moved and the branch merged it. Coverage must
// follow the merge-base with current main, so main's later files stay off the
// list. A diff against the creation commit would name them.
func TestCheckCoverageUsesMergeBaseAfterMainMoves(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	t.Setenv("COMMANDEM_SLOT_SUPPORT_DIR", t.TempDir())
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "own"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "internal", "noise"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "internal/own/base.go")
	gitIn(t, repo, "checkout", "-q", "-b", "feature")
	own := filepath.Join(repo, "internal", "own", "a.go")
	if err := os.WriteFile(own, []byte("package own\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "internal/own/a.go")
	gitIn(t, repo, "commit", "-q", "-m", "feature")
	gitIn(t, repo, "checkout", "-q", "main")
	if err := os.WriteFile(filepath.Join(repo, "internal", "noise", "n.go"), []byte("package noise\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "noise.swift"), []byte("import Foundation\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "internal/noise/n.go", "noise.swift")
	gitIn(t, repo, "commit", "-q", "-m", "main moves")
	gitIn(t, repo, "checkout", "-q", "feature")
	gitIn(t, repo, "merge", "-q", "--no-edit", "main")

	got := Check(t.Context(), repo, "fixture", time.Now())
	if !got.Checked || !slices.Equal(got.Missing, []string{"internal/own"}) {
		t.Fatalf("check = %+v, want only internal/own (main's later files are not the branch's coverage list)", got)
	}
}

// A stored list from the branch's original base names packages the merge-base
// diff does not contain. Lookout must drop that list. The branch's own file
// can still differ; it was not on the stored list because a receipt covered it.
func TestOpenGapsDropsListFromTheOriginalBase(t *testing.T) {
	t.Setenv("COMMANDEM_SUPPORT_DIR", t.TempDir())
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(repo, "internal", "own"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "internal/own/a.go")
	gitIn(t, repo, "checkout", "-q", "-b", "feature")
	if err := os.WriteFile(filepath.Join(repo, "internal", "own", "a.go"), []byte("package own\n// branch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "internal/own/a.go")
	gitIn(t, repo, "commit", "-q", "-m", "feature")
	head := gitIn(t, repo, "rev-parse", "--short", "HEAD")
	now := time.Now()
	if err := appendRow(Row{
		Branch: "feature", Head: head, Worktree: repo, At: now,
		Missing: []string{"internal/agents", "python", "swift"},
	}); err != nil {
		t.Fatal(err)
	}
	got := OpenGaps(now)
	if len(got) != 0 {
		t.Fatalf("original-base coverage list must clear, got %+v", got)
	}
}
