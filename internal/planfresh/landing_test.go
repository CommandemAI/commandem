package planfresh

import (
	"context"
	"strings"
	"testing"
)

// branchWork builds main with a base file, then a "work" branch with two commits.
func branchWork(t *testing.T) (repo string) {
	t.Helper()
	repo, _ = initRepo(t)
	commitFile(t, repo, "base.txt", "base\n")
	git(t, repo, "checkout", "-b", "work")
	commitFile(t, repo, "a.go", "package a\n")
	commitFile(t, repo, "b.go", "package b\n")
	git(t, repo, "checkout", "main")
	return repo
}

func landing(t *testing.T, repo string) Landing {
	t.Helper()
	got, err := BranchLanding(context.Background(), repo, "main", "work")
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestBranchLandingOrdinaryAncestry(t *testing.T) {
	repo := branchWork(t)
	git(t, repo, "merge", "--no-ff", "-m", "merge work", "work")
	got := landing(t, repo)
	if !got.Landed || got.ByContent || got.Ahead != 0 {
		t.Errorf("merged branch = %+v, want ordinary landed", got)
	}
}

// (a) rewritten branch: same content on main under new commit ids.
func TestBranchLandingRewrittenIsLandedByContent(t *testing.T) {
	repo := branchWork(t)
	git(t, repo, "cherry-pick", "-x", "work~1", "work")
	git(t, repo, "commit", "--amend", "-m", "rewritten trailer fix")
	head := git(t, repo, "rev-parse", "--short", "HEAD")
	got := landing(t, repo)
	if !got.Landed || !got.ByContent || got.Ahead == 0 || !strings.HasPrefix(head, got.MatchingCommit) && !strings.HasPrefix(got.MatchingCommit, head) {
		t.Errorf("rewritten branch = %+v (main head %s), want landed by content", got, head)
	}
}

// (b) RED CONTROL: landed, then reverted on main, is not landed.
func TestBranchLandingRevertedIsNotLanded(t *testing.T) {
	repo := branchWork(t)
	git(t, repo, "cherry-pick", "-x", "work~1", "work")
	git(t, repo, "revert", "--no-edit", "HEAD", "HEAD~1")
	if got := landing(t, repo); got.Landed {
		t.Errorf("reverted branch = %+v, want not landed", got)
	}
}

// (c) genuinely new work stays unlanded, even when part of it landed.
func TestBranchLandingNewWorkStaysUnlanded(t *testing.T) {
	repo := branchWork(t)
	git(t, repo, "cherry-pick", "-x", "work~1")
	if got := landing(t, repo); got.Landed || got.ByContent {
		t.Errorf("partly landed branch = %+v, want not landed", got)
	}
}

// (d) squash merge: several commits land as one combined commit.
func TestBranchLandingSquashIsLandedByContent(t *testing.T) {
	repo := branchWork(t)
	git(t, repo, "merge", "--squash", "work")
	git(t, repo, "commit", "-m", "squash work")
	got := landing(t, repo)
	if !got.Landed || !got.ByContent || got.MatchingCommit == "" {
		t.Errorf("squashed branch = %+v, want landed by content", got)
	}
}

// Conflict-resolved: landed content differs slightly, so stay conservative.
func TestBranchLandingChangedContentIsNotLanded(t *testing.T) {
	repo := branchWork(t)
	git(t, repo, "cherry-pick", "-x", "work~1", "work")
	commitFile(t, repo, "a.go", "package a // tweaked\n")
	if got := landing(t, repo); got.Landed {
		t.Errorf("tweaked branch = %+v, want not landed", got)
	}
}
